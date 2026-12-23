package save

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ini"
)

const (
	engineGameMaker  = "GameMaker"
	engineGenericINI = "INI genérico"
)

var errNotINI = errors.New("o conteúdo não é um INI de save: todas as linhas precisam estar em uma seção, e os textos, entre aspas, como o GameMaker os grava")

var (
	// O arquivo não diz se um valor entre aspas é número ou texto. Zeros à esquerda
	// só existem em texto, e mais de 15 algarismos não são um número exato, mas
	// podem ser o hexadecimal de ds_map_write.
	quotedNumber = regexp.MustCompile(`^-?(0|[1-9]\d{0,14})(\.\d+)?$`)
	bareNumber   = regexp.MustCompile(`^-?\d+(\.\d*)?([eE][+-]?\d+)?$`)
	typedNumber  = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	// writtenReal é como ini_write_real grava um número fora do HTML5.
	// https://yal.cc/gamemaker-extended-ini-functions/
	writtenReal = regexp.MustCompile(`^-?\d+\.\d{6}$`)
)

// iniDoc é um INI como o do GameMaker. A referência é o yyIniFile.js do runtime
// HTML5, que a YoYo Games portou do C++: o valor vai entre aspas duplas, entre
// simples se tiver duplas ou sem aspas se tiver as duas, e a barra invertida não
// é um escape.
// https://github.com/YoYoGames/GameMaker-HTML5/blob/develop/scripts/yyIniFile.js
//
// O texto do arquivo é a única cópia dos dados, e uma edição troca só o valor.
type iniDoc struct {
	TreeOnly
	box      container
	engine   string
	raw      []byte
	sections []iniSection
}

type iniSection struct {
	name   string
	values []iniValue
}

type iniValue struct {
	key, kind  string
	quote      string // vazio se o valor não tem aspas
	start, end int    // sem as aspas
}

// openINI recusa textos sem aspas: o GameMaker não os grava, e aceitá-los faria
// abrir como save o Game.ini do RPG Maker e arquivos de texto comuns.
func openINI(data []byte, box container) (Document, error) {
	d := &iniDoc{box: box, engine: engineGenericINI}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	bare, real := false, false
	for _, s := range d.sections {
		for _, v := range s.values {
			bare = bare || v.quote == "" && v.kind != "string"
			real = real || v.quote != "" && writtenReal.Match(data[v.start:v.end])
		}
	}
	if real && !bare {
		d.engine = engineGameMaker
	}
	return d, nil
}

func (d *iniDoc) Engine() string            { return d.engine }
func (d *iniDoc) Container() string         { return d.box.describe("INI") }
func (d *iniDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.raw), nil }
func (d *iniDoc) snapshot() ([]byte, error) { return d.raw, nil }

func (d *iniDoc) restore(data []byte) error {
	// Um texto gravado com buffer_string termina em um byte nulo.
	text := bytes.TrimRight(data, "\x00")
	if !utf8.Valid(text) || bytes.IndexByte(text, 0) >= 0 {
		return errNotINI
	}
	var values []iniValue
	entries, err := ini.Parse(text, ";#", func(start int) (int, error) {
		v, end, err := parseINIValue(text, start)
		values = append(values, v)
		return end, err
	})
	if err != nil {
		return err
	}
	if len(entries) == 0 || entries[0].Section == "" {
		return errNotINI
	}

	var sections []iniSection
	type id struct{ section, key string }
	index, used, repeats := map[string]int{}, map[id]bool{}, map[id]int{}
	for i, e := range entries {
		n, ok := index[e.Section]
		if !ok {
			n = len(sections)
			index[e.Section] = n
			sections = append(sections, iniSection{name: e.Section})
		}
		v, first := values[i], id{e.Section, e.Key}
		for v.key = e.Key; used[id{e.Section, v.key}]; {
			repeats[first]++
			v.key = fmt.Sprintf("%s (%d)", e.Key, repeats[first]+1)
		}
		used[id{e.Section, v.key}] = true
		sections[n].values = append(sections[n].values, v)
	}
	d.raw, d.sections = data, sections
	return nil
}

func parseINIValue(text []byte, start int) (v iniValue, end int, err error) {
	line := text[start:]
	if n := bytes.IndexByte(line, '\n'); n >= 0 {
		line = line[:n]
	}
	line = bytes.TrimRight(line, " \t\r")
	if len(line) > 0 && (line[0] == '"' || line[0] == '\'') {
		n := bytes.IndexByte(line[1:], line[0])
		if n < 0 {
			return v, start, errors.New("valor sem o fecha aspas")
		}
		v = iniValue{kind: "string", quote: string(line[:1]), start: start + 1, end: start + 1 + n}
		if quotedNumber.Match(text[v.start:v.end]) {
			v.kind = "number"
		}
		return v, v.end + 1, nil
	}
	full := start + len(line)
	bothQuotes := bytes.IndexByte(line, '"') >= 0 && bytes.IndexByte(line, '\'') >= 0
	if n := bytes.IndexAny(line, ";#"); n >= 0 {
		line = bytes.TrimRight(line[:n], " \t")
	}
	v = iniValue{start: start, end: start + len(line)}
	switch {
	case bareNumber.Match(line):
		v.kind = "number"
	case string(line) == "true" || string(line) == "false":
		v.kind = "bool"
	case bothQuotes:
		v.kind, v.end = "string", full
	default:
		return v, start, errors.New("texto sem aspas")
	}
	return v, v.end, nil
}

func (d *iniDoc) section(name string) (*iniSection, error) {
	i := slices.IndexFunc(d.sections, func(s iniSection) bool { return s.name == name })
	if i < 0 {
		return nil, fmt.Errorf("a seção %q não existe", name)
	}
	return &d.sections[i], nil
}

func (d *iniDoc) Children(path []string) ([]Node, error) {
	nodes := []Node{}
	if len(path) == 0 {
		for _, s := range d.sections {
			nodes = append(nodes, Node{Key: s.name, Kind: "object", Children: len(s.values)})
		}
		return nodes, nil
	}
	s, err := d.section(path[0])
	if err != nil {
		return nil, err
	}
	if len(path) > 1 {
		return nil, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
	}
	for _, v := range s.values {
		nodes = append(nodes, Node{Key: v.key, Kind: v.kind, Value: string(d.raw[v.start:v.end])})
	}
	return nodes, nil
}

func (d *iniDoc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *iniDoc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *iniDoc) setNode(path []string, value string, write bool) error {
	if len(path) != 2 {
		return errors.New("só os valores dentro de uma seção podem ser trocados")
	}
	s, err := d.section(path[0])
	if err != nil {
		return err
	}
	i := slices.IndexFunc(s.values, func(v iniValue) bool { return v.key == path[1] })
	if i < 0 {
		return fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
	}
	v := s.values[i]
	current := string(d.raw[v.start:v.end])
	if value == current {
		return nil
	}
	quote := v.quote
	switch v.kind {
	case "number":
		value, err = iniNumber(current, strings.TrimSpace(value))
	case "bool":
		if value != "true" && value != "false" {
			err = errors.New("o valor atual é lógico: use true ou false")
		}
	default:
		quote, err = iniQuote(quote, value)
	}
	if err != nil || !write {
		return err
	}
	from, to := v.start-len(v.quote), v.end+len(v.quote)
	return d.restore(slices.Concat(d.raw[:from], []byte(quote+value+quote), d.raw[to:]))
}

// iniNumber mantém as casas decimais do valor atual, porque é nelas que se vê que
// o GameMaker gravou um número.
func iniNumber(current, value string) (string, error) {
	if !typedNumber.MatchString(value) {
		return "", fmt.Errorf("%q não é um número decimal, como 10 ou -2.5", value)
	}
	_, old, _ := strings.Cut(current, ".")
	_, decimals, hasPoint := strings.Cut(value, ".")
	if missing := len(old) - len(decimals); missing > 0 && typedNumber.MatchString(current) {
		if !hasPoint {
			value += "."
		}
		value += strings.Repeat("0", missing)
	}
	return value, nil
}

// iniQuote escolhe as aspas de um texto e recusa o que o GameMaker leria cortado
// ou emendado com o resto da linha.
func iniQuote(quote, value string) (string, error) {
	if !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n\x00") {
		return "", errors.New("um valor de INI não pode ter quebra de linha nem caracteres inválidos")
	}
	if strings.HasSuffix(value, `\`) {
		return "", errors.New("um texto de INI não pode terminar em barra invertida: o GameMaker não acharia o fecha aspas")
	}
	for _, q := range []string{quote, `"`, `'`} {
		if q != "" && !strings.Contains(value, q) {
			return q, nil
		}
	}
	return "", errors.New("um texto de INI não pode ter aspas simples e duplas ao mesmo tempo")
}

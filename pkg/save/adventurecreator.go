package save

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ojson"
)

const (
	engineAC = "Unity (Adventure Creator)"

	acDivider     = "||"
	acRoomDivider = "|ROOMDELIMITER|"

	// acSpace é o que pode sobrar em volta de cada parte.
	acSpace = "\uFEFF\x00 \t\r\n"

	acMain       = "principal"
	acScenes     = "cenas"
	acListSuffix = " (lista)"
	// maxACEntries limita as listas mostradas item por item.
	maxACEntries = 1 << 14
)

var (
	errNotAC       = errors.New("não é um save do Adventure Creator")
	errACDivider   = fmt.Errorf("o Adventure Creator usa %q e %q para separar as partes do save, e um valor não pode conter esses textos", acDivider, acRoomDivider)
	errACSeparator = errors.New("o Adventure Creator usa | e : para separar os itens da lista, e um valor não pode conter esses caracteres")
	errACList      = errors.New("a lista precisa continuar na forma id:valor|id:valor, com os mesmos campos em cada item e sem | nem : dentro de um valor")
)

// acLists são os textos na forma id:valor|id:valor. Alguns itens têm mais campos
// depois do valor, como id:quantidade:#:#:# no inventário.
var acLists = []string{"runtimeVariablesData", "localVariablesData", "inventoryData"}

// acDoc é um save do Adventure Creator: a parte principal, "||" e as cenas, cada
// parte serializada em separado. O texto de cada parte e o que há entre elas são a
// única cópia do arquivo, e uma edição regrava só a parte dela.
// https://adventurecreator.org/scripting-guide/class_a_c_1_1_save_system.html
type acDoc struct {
	TreeOnly
	box     container
	format  *acFormat
	parts   []acPart
	tail    []byte
	noLists bool
}

type acPart struct {
	lead []byte // prefixo ou separador, com os espaços em volta
	text []byte
	doc  acContent
}

// acContent é o documento dentro de uma parte.
type acContent interface {
	Tree
	Bytes() ([]byte, error)
}

// ListTree é implementada pelos saves que mostram um texto inteiro e, ao lado, os itens
// dele. A chave de um item vale só para o texto atual: "40 (2)" é o segundo 40.
type ListTree interface {
	Tree
	// ListText devolve o caminho do texto que guarda o item em path, ou nil se path não
	// for um item. shape é esse texto sem os valores: enquanto ele não muda, cada chave
	// é do mesmo item.
	ListText(path []string) (text []string, shape string)
}

// acFormat é um dos formatos em que o jogo serializa as partes.
type acFormat struct {
	name   string
	prefix string // o jogo o põe no começo do arquivo
	// size diz quantos bytes do começo de data são a parte. Os separadores podem
	// aparecer dentro dela se o formato permitir.
	size   func(data []byte) int
	open   func(text []byte) (acContent, error)
	isMain func(acContent) bool
	// manyScenes marca o formato que grava uma parte por cena, em vez de uma lista.
	manyScenes bool
	// owns informa se um erro de open, em um arquivo com o prefixo, é de um save danificado
	// do Adventure Creator, e não de outro arquivo que começa igual.
	owns func(error) bool
}

var acFormats = []*acFormat{
	{name: "NRBF em base64", prefix: "Binary", size: base64Size, open: openACBinary, isMain: func(c acContent) bool {
		class := c.(*nrbfDoc).file.RootClass()
		return class == "AC.SaveData" || class == "AC.OptionsData"
	}},
	{name: "JSON", prefix: "Json", size: jsonSize, open: openACJSON, manyScenes: true, isMain: func(c acContent) bool {
		return c.(acJSON).root.Object("mainData") != nil
	}},
	{name: "XML", prefix: "XML", size: xmlSize, open: openACXML, owns: func(err error) bool { return err != errACXMLRoot }, isMain: func(c acContent) bool {
		return c.(*xmlDoc).root.name != acXMLScenes
	}},
}

func openAC(data []byte, box container) (Document, error) {
	d := &acDoc{box: box}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *acDoc) Engine() string            { return engineAC }
func (d *acDoc) Container() string         { return d.box.describe(d.format.name) }
func (d *acDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.text()), nil }
func (d *acDoc) snapshot() ([]byte, error) { return d.text(), nil }

func (d *acDoc) text() []byte {
	var out []byte
	for _, p := range d.parts {
		out = append(append(out, p.lead...), p.text...)
	}
	return append(out, d.tail...)
}

func (d *acDoc) restore(data []byte) error {
	for _, f := range acFormats {
		start := skipACSpace(data, 0)
		prefixed := bytes.HasPrefix(data[start:], []byte(f.prefix))
		if prefixed {
			start = skipACSpace(data, start+len(f.prefix))
		}
		end := start + f.size(data[start:])
		next := skipACSpace(data, end)
		divided := bytes.HasPrefix(data[next:], []byte(acDivider))
		// Sem prefixo nem separador, é um JSON ou um NRBF como os de outros jogos.
		if end == start || !divided && !(prefixed && next == len(data)) {
			continue
		}
		main, err := f.open(data[start:end])
		if err != nil && prefixed && f.owns != nil && f.owns(err) {
			return fmt.Errorf("o save do Adventure Creator está danificado na parte principal: %w", err)
		}
		if err != nil || !f.isMain(main) {
			continue
		}
		d.format, d.parts, d.tail = f, []acPart{{data[:start], data[start:end], main}}, data[end:]
		if divided {
			return d.readScenes(data, end, next+len(acDivider))
		}
		return nil
	}
	return errNotAC
}

// readScenes lê as cenas a partir de pos. A parte anterior termina em end.
func (d *acDoc) readScenes(data []byte, end, pos int) error {
	for {
		start := skipACSpace(data, pos)
		size := d.format.size(data[start:])
		if size == 0 {
			return fmt.Errorf("o save do Adventure Creator está danificado: faltam os dados da cena %d", len(d.parts)-1)
		}
		doc, err := d.format.open(data[start : start+size])
		if err != nil {
			return fmt.Errorf("o save do Adventure Creator está danificado nos dados da cena %d: %w", len(d.parts)-1, err)
		}
		d.parts = append(d.parts, acPart{data[end:start], data[start : start+size], doc})
		end = start + size
		next := skipACSpace(data, end)
		if next == len(data) {
			d.tail = data[end:]
			return nil
		}
		if !d.format.manyScenes || !bytes.HasPrefix(data[next:], []byte(acRoomDivider)) {
			return errors.New("o save do Adventure Creator está danificado: há dados desconhecidos depois das cenas")
		}
		pos = next + len(acRoomDivider)
	}
}

func skipACSpace(data []byte, pos int) int {
	return len(data) - len(bytes.TrimLeft(data[pos:], acSpace))
}

func base64Size(data []byte) int {
	for i, c := range data {
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '+', c == '/', c == '=':
		default:
			return i
		}
	}
	return len(data)
}

func openACBinary(text []byte) (acContent, error) {
	// Strict recusa o que não voltaria igual ao ser codificado de novo.
	data, err := base64.StdEncoding.Strict().DecodeString(string(text))
	if err != nil {
		return nil, errors.New("o base64 está incompleto ou inválido")
	}
	d, err := openNRBF(data, container{outer: "none", inner: []string{"base64"}})
	if err != nil {
		return nil, err
	}
	return d.(*nrbfDoc), nil
}

// jsonSize acha o fim do objeto no começo de data. O que está entre aspas não conta,
// nem os separadores: uma versão antiga do jogo pode ter gravado "||" em um valor.
func jsonSize(data []byte) int {
	if len(data) == 0 || data[0] != '{' {
		return 0
	}
	depth, quoted := 0, false
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return len(data)
}

// acJSON é uma parte gravada pelo JsonUtility da Unity.
type acJSON struct{ *jsonDoc }

func openACJSON(text []byte) (acContent, error) {
	v, err := ojson.Parse(text)
	if err != nil {
		return nil, err
	}
	root := v.(*ojson.Object)
	return acJSON{&jsonDoc{box: container{outer: "none"}, text: text, file: root, root: root}}, nil
}

func (d acJSON) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d acJSON) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d acJSON) setNode(path []string, value string, write bool) error {
	current, err := d.lookup(path)
	if err != nil {
		return err
	}
	if n, ok := current.(ojson.Number); ok {
		if value, err = acNumber(value, string(n)); err != nil {
			return err
		}
	}
	return d.jsonDoc.setNode(path, value, write)
}

// acNumber confere um número digitado no lugar de current. Os campos das classes do
// Adventure Creator são int ou float, os dois de 32 bits.
func acNumber(text, current string) (string, error) {
	n, err := pgmmvNumber(text, isDecimal(current))
	if err != nil {
		return "", err
	}
	if _, err := strconv.ParseFloat(n, 32); err != nil {
		return "", errors.New("número grande demais para o jogo")
	}
	return n, nil
}

// locate acha a parte de um caminho e o que sobra dele dentro da parte, que é vazio
// na raiz dela.
func (d *acDoc) locate(path []string) (*acPart, []string, error) {
	switch {
	case path[0] == acMain:
		return &d.parts[0], path[1:], nil
	case path[0] != acScenes || len(d.parts) == 1:
	case !d.format.manyScenes:
		return &d.parts[1], path[1:], nil
	case len(path) > 1:
		i, err := strconv.Atoi(path[1])
		if err == nil && i >= 0 && i < len(d.parts)-1 && strconv.Itoa(i) == path[1] {
			return &d.parts[i+1], path[2:], nil
		}
	}
	return nil, nil, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
}

func (d *acDoc) Children(path []string) ([]Node, error) {
	if len(path) == 0 {
		main, err := d.Children([]string{acMain})
		if err != nil {
			return nil, err
		}
		nodes := []Node{{Key: acMain, Kind: "object", Children: len(main)}}
		if len(d.parts) > 1 {
			scenes, err := d.Children([]string{acScenes})
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, Node{Key: acScenes, Kind: "array", Children: len(scenes)})
		}
		return nodes, nil
	}
	if d.format.manyScenes && len(d.parts) > 1 && len(path) == 1 && path[0] == acScenes {
		nodes := make([]Node, len(d.parts)-1)
		for i := range nodes {
			key := strconv.Itoa(i)
			fields, err := d.Children([]string{acScenes, key})
			if err != nil {
				return nil, err
			}
			nodes[i] = Node{Key: key, Kind: "object", Children: len(fields)}
		}
		return nodes, nil
	}
	p, path, err := d.locate(path)
	if err != nil {
		return nil, err
	}
	if d.noLists {
		return p.doc.Children(path)
	}
	if _, entries, ok := p.list(path); ok {
		nodes := make([]Node, len(entries))
		for i, e := range entries {
			nodes[i] = Node{Key: e.key, Kind: "string", Value: e.value}
			if e.isNumber() {
				nodes[i].Kind = "number"
			}
		}
		return nodes, nil
	}
	nodes, err := p.doc.Children(path)
	if err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(nodes)+len(acLists))
	for _, n := range nodes {
		out = append(out, n)
		if entries := acEntriesOf(nodes, n); len(entries) > 0 {
			out = append(out, Node{Key: n.Key + acListSuffix, Kind: "object", Children: len(entries)})
		}
	}
	return out, nil
}

func (d *acDoc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *acDoc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *acDoc) setNode(path []string, value string, write bool) error {
	if len(path) == 0 {
		return errors.New("a raiz não pode ser trocada")
	}
	if len(path) == 1 && path[0] == acScenes && len(d.parts) > 1 {
		return errors.New("só valores simples podem ser trocados")
	}
	p, path, err := d.locate(path)
	if err != nil {
		return err
	}
	if len(path) == 0 {
		return errors.New("só valores simples podem ser trocados")
	}
	if _, _, ok := p.list(path); ok {
		return errors.New("só valores simples podem ser trocados")
	}
	if source, entries, ok := p.list(path[:len(path)-1]); ok {
		if value, err = replaceACEntry(source, entries, path[len(path)-1], value); err != nil {
			return err
		}
		path = append(slices.Clone(path[:len(path)-2]), source.Key)
	}
	if hasACDivider(value) {
		return errACDivider
	}
	if slices.Contains(acLists, path[len(path)-1]) {
		nodes, err := p.doc.Children(path[:len(path)-1])
		if err != nil {
			return err
		}
		if n, ok := findNode(nodes, path[len(path)-1]); ok && n.Kind == "string" && !keepsACList(n.Value, value) {
			return errACList
		}
	}
	if !write {
		return p.doc.CheckNode(path, value)
	}
	if err := p.doc.SetNode(path, value); err != nil {
		return err
	}
	p.text, err = p.doc.Bytes()
	return err
}

func hasACDivider(text string) bool {
	return strings.Contains(text, acDivider) || strings.Contains(text, acRoomDivider)
}

func findNode(nodes []Node, key string) (Node, bool) {
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.Key == key })
	if i < 0 {
		return Node{}, false
	}
	return nodes[i], true
}

// ListText implementa ListTree.
func (d *acDoc) ListText(path []string) (text []string, shape string) {
	if len(path) < 2 {
		return nil, ""
	}
	p, inner, err := d.locate(path)
	if err != nil || len(inner) < 2 {
		return nil, ""
	}
	source, entries, ok := p.list(inner[:len(inner)-1])
	if !ok {
		return nil, ""
	}
	var rest strings.Builder
	pos := 0
	for _, e := range entries {
		rest.WriteString(source.Value[pos:e.start])
		pos = e.start + len(e.value)
	}
	rest.WriteString(source.Value[pos:])
	return append(slices.Clone(path[:len(path)-2]), source.Key), rest.String()
}

// withoutLists é o mesmo save sem as listas, que repetem na árvore o texto ao lado.
func (d *acDoc) withoutLists() *acDoc {
	c := *d
	c.noLists = true
	return &c
}

// acEntry é um item de uma lista. O valor ocupa text[start:start+len(value)].
type acEntry struct {
	key, value string
	start      int
}

func (e acEntry) isNumber() bool {
	v, _ := convert(nil, e.value)
	_, ok := v.(ojson.Number)
	return ok
}

// list acha o texto que o nó de lista em path separa em itens.
func (p *acPart) list(path []string) (source Node, entries []acEntry, ok bool) {
	if len(path) == 0 {
		return Node{}, nil, false
	}
	key, isList := strings.CutSuffix(path[len(path)-1], acListSuffix)
	if !isList || !slices.Contains(acLists, key) {
		return Node{}, nil, false
	}
	nodes, err := p.doc.Children(path[:len(path)-1])
	if err != nil {
		return Node{}, nil, false
	}
	source, _ = findNode(nodes, key)
	entries = acEntriesOf(nodes, source)
	return source, entries, len(entries) > 0
}

// acEntriesOf separa os itens de n, um dos nós de nodes, ou devolve nil se ele não for
// uma lista.
func acEntriesOf(nodes []Node, n Node) []acEntry {
	if n.Kind != "string" || n.ReadOnly || !slices.Contains(acLists, n.Key) || strings.Count(n.Value, "|") >= maxACEntries {
		return nil
	}
	// Com um separador no texto, nenhum item poderia ser gravado.
	if hasACDivider(n.Value) {
		return nil
	}
	// Um byte que não é UTF-8 aparece trocado no nó e se perderia ao regravar o texto.
	if strings.ContainsRune(n.Value, utf8.RuneError) {
		return nil
	}
	if _, taken := findNode(nodes, n.Key+acListSuffix); taken {
		return nil
	}
	var out []acEntry
	seen := map[string]int{}
	pos := 0
	for chunk := range strings.SplitSeq(n.Value, "|") {
		if id, _, ok := acShape(chunk); ok {
			value, _, _ := strings.Cut(chunk[len(id)+1:], ":")
			e := acEntry{key: id, value: value, start: pos + len(id) + 1}
			// O inventário pode ter o mesmo item em mais de uma posição.
			if seen[id]++; seen[id] > 1 {
				e.key = fmt.Sprintf("%s (%d)", id, seen[id])
			}
			out = append(out, e)
		}
		pos += len(chunk) + 1
	}
	return out
}

// acShape devolve o id de um item e quantos campos ele tem.
func acShape(chunk string) (id string, fields int, ok bool) {
	id, _, ok = strings.Cut(chunk, ":")
	if _, err := strconv.Atoi(id); err != nil {
		ok = false
	}
	return id, strings.Count(chunk, ":") + 1, ok
}

func replaceACEntry(source Node, entries []acEntry, key, value string) (string, error) {
	i := slices.IndexFunc(entries, func(e acEntry) bool { return e.key == key })
	if i < 0 {
		return "", fmt.Errorf("a lista não tem o item %q", key)
	}
	if strings.ContainsAny(value, "|:") {
		return "", errACSeparator
	}
	e := entries[i]
	if e.isNumber() {
		n, err := acNumber(value, e.value)
		if err != nil {
			return "", fmt.Errorf("%w; para trocar o tipo do valor, edite o texto inteiro em %s", err, source.Key)
		}
		value = n
	}
	return source.Value[:e.start] + value + source.Value[e.start+len(e.value):], nil
}

// keepsACList confere o texto inteiro de uma lista. Um : a mais em um item conhecido, ou
// em um novo diferente de todos os outros, estaria dentro de um valor. Os itens que
// já fugiam da forma podem ficar.
func keepsACList(old, text string) bool {
	if text == "" {
		return true
	}
	type shape struct {
		id     string
		fields int
	}
	kept, ids, counts, shapes := map[string]bool{}, map[string]bool{}, map[int]bool{}, map[shape]bool{}
	for chunk := range strings.SplitSeq(old, "|") {
		kept[chunk] = true
		if id, fields, ok := acShape(chunk); ok {
			ids[id], counts[fields], shapes[shape{id, fields}] = true, true, true
		}
	}
	for chunk := range strings.SplitSeq(text, "|") {
		id, fields, ok := acShape(chunk)
		switch {
		case kept[chunk]:
		case !ok, ids[id] && !shapes[shape{id, fields}], !ids[id] && len(counts) > 0 && !counts[fields]:
			return false
		}
	}
	return true
}

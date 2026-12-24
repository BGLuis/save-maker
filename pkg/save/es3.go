package save

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ojson"
)

const engineES3 = "Unity (Easy Save 3)"

var errNotES3 = errors.New("não é um save do Easy Save 3")

// es3Doc é um save do Easy Save 3: um JSON com cada valor da raiz dentro de
// {"__type":…,"value":…}. O texto do arquivo é a única cópia dos dados, e uma
// edição troca só os bytes do valor, porque o Easy Save tem formatação própria e
// foge do JSON nas chaves de dicionário que não são texto ({1:"a"}).
// https://docs.moodkie.com/easy-save-3/es3-supported-types/
type es3Doc struct {
	TreeOnly
	box  container
	raw  []byte
	lock *es3Lock // nil num save sem senha
}

// openES3 reconhece o save pelos tipos na raiz ou, se eles faltam, pela extensão.
func openES3(data []byte, box container, ext string) (Document, error) {
	d := &es3Doc{box: box, raw: data}
	root := d.root()
	if root.start == len(data) || data[root.start] != '{' || ext != ".es3" && !bytes.Contains(data, []byte(`"__type"`)) {
		return nil, errNotES3
	}
	s := es3Scanner{data: data, pos: root.start}
	typed, untyped := 0, 0
	_, err := s.value(func(_, v es3Span) {
		if _, _, ok := d.unwrap(v); ok {
			typed++
		} else {
			untyped++
		}
	})
	if err == nil {
		if s.space(); s.pos != len(data) {
			err = s.unexpected()
		}
	}
	switch {
	case ext == ".es3" && err != nil && utf8.Valid(data):
		return nil, fmt.Errorf("o save do Easy Save 3 está danificado ou usa uma escrita desconhecida: %w", err)
	case err != nil || ext != ".es3" && (typed == 0 || untyped > 0):
		return nil, errNotES3
	}
	return d, nil
}

func (d *es3Doc) Engine() string            { return engineES3 }
func (d *es3Doc) snapshot() ([]byte, error) { return d.raw, nil }

func (d *es3Doc) Container() string {
	switch {
	case d.lock == nil:
		return d.box.describeJSON()
	case d.box.bare():
		return "senha"
	}
	return "senha + " + d.box.String()
}

func (d *es3Doc) Bytes() ([]byte, error) {
	data := d.box.wrap(d.raw)
	if d.lock != nil {
		data = d.lock.encrypt(data)
	}
	return data, nil
}

func (d *es3Doc) restore(data []byte) error {
	d.raw = data
	return nil
}

func (d *es3Doc) goldNode() (es3Member, bool) {
	members := d.members(d.root())
	for _, k := range goldKeys {
		i := slices.IndexFunc(members, func(m es3Member) bool { return m.key == k })
		if i < 0 {
			continue
		}
		if _, ok := ojson.AsInt(ojson.Number(d.text(members[i].value))); ok {
			return members[i], true
		}
	}
	return es3Member{}, false
}

func (d *es3Doc) Gold() (int, bool) {
	m, ok := d.goldNode()
	if !ok {
		return 0, false
	}
	return ojson.AsInt(ojson.Number(d.text(m.value)))
}

func (d *es3Doc) SetGold(value int) error {
	m, ok := d.goldNode()
	if !ok {
		return ErrUnsupported
	}
	d.replace(m.value, strconv.Itoa(max(0, value)))
	return nil
}

// es3Member é um filho de um objeto ou vetor, já sem o embrulho do tipo.
type es3Member struct {
	key   string
	typ   string
	value es3Span
}

func (d *es3Doc) root() es3Span {
	s := es3Scanner{data: d.raw, pos: len(d.raw) - len(bytes.TrimPrefix(d.raw, []byte("\xEF\xBB\xBF")))}
	s.space()
	return es3Span{s.pos, len(d.raw)}
}

func (d *es3Doc) text(v es3Span) string { return string(d.raw[v.start:v.end]) }

// each percorre os filhos diretos de v, um trecho que já foi validado.
func (d *es3Doc) each(v es3Span, f func(key, value es3Span)) {
	s := es3Scanner{data: d.raw, pos: v.start}
	s.value(f)
}

func (d *es3Doc) unwrap(v es3Span) (typ string, inner es3Span, ok bool) {
	if d.raw[v.start] != '{' {
		return "", v, false
	}
	var name es3Span
	n := 0
	inner = v
	d.each(v, func(key, value es3Span) {
		n++
		switch string(d.raw[key.start:key.end]) {
		case `"__type"`:
			name = value
		case `"value"`:
			inner = value
		}
	})
	if n != 2 || inner == v || name.end == 0 || d.raw[name.start] != '"' {
		return "", v, false
	}
	return es3String(d.text(name)), inner, true
}

func (d *es3Doc) members(v es3Span) []es3Member {
	var out []es3Member
	seen := map[string]int{}
	object := d.raw[v.start] == '{'
	d.each(v, func(key, value es3Span) {
		m := es3Member{key: strconv.Itoa(len(out))}
		if object {
			m.key = d.text(key)
			if d.raw[key.start] == '"' {
				m.key = es3String(m.key)
			}
			// Uma classe e a classe base podem ter campos com o mesmo nome.
			base := m.key
			for seen[m.key] > 0 {
				seen[base]++
				m.key = fmt.Sprintf("%s (%d)", base, seen[base])
			}
			seen[m.key]++
		}
		m.typ, m.value, _ = d.unwrap(value)
		out = append(out, m)
	})
	return out
}

func (d *es3Doc) node(m es3Member) Node {
	n := Node{Key: m.key, Type: m.typ}
	first := d.raw[m.value.start]
	if first == '{' || first == '[' {
		n.Kind = "object"
		if first == '[' {
			n.Kind = "array"
		}
		d.each(m.value, func(_, _ es3Span) { n.Children++ })
		return n
	}
	n.Value = d.text(m.value)
	switch first {
	case '"':
		n.Kind, n.Value = "string", es3String(n.Value)
		// O Easy Save usa o __type para saber que classe criar.
		n.ReadOnly = m.key == "__type"
	case 't', 'f':
		n.Kind = "bool"
	case 'n':
		// O arquivo não diz que tipo o jogo espera no lugar do null.
		n.Kind, n.ReadOnly = "null", true
	default:
		n.Kind = "number"
	}
	return n
}

func (d *es3Doc) lookup(path []string) (es3Member, error) {
	at := es3Member{value: d.root()}
	for _, key := range path {
		members := d.members(at.value)
		i := slices.IndexFunc(members, func(m es3Member) bool { return m.key == key })
		if i < 0 {
			return at, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
		}
		at = members[i]
	}
	return at, nil
}

// Children lista os filhos do nó em path.
func (d *es3Doc) Children(path []string) ([]Node, error) {
	at, err := d.lookup(path)
	if err != nil {
		return nil, err
	}
	nodes := []Node{}
	if c := d.raw[at.value.start]; c == '{' || c == '[' {
		for _, m := range d.members(at.value) {
			nodes = append(nodes, d.node(m))
		}
	}
	return nodes, nil
}

// SetNode troca um valor simples, mantendo o tipo atual.
func (d *es3Doc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *es3Doc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *es3Doc) setNode(path []string, value string, write bool) error {
	if len(path) == 0 {
		return errors.New("a raiz não pode ser trocada")
	}
	m, err := d.lookup(path)
	if err != nil {
		return err
	}
	n := d.node(m)
	if value == n.Value {
		return nil
	}
	var current any
	switch {
	case n.ReadOnly:
		return ErrUnsupported
	case n.Kind == "object" || n.Kind == "array":
		return errors.New("este nó guarda um valor composto; edite os campos dele")
	case n.Kind == "string":
		current = n.Value
	case n.Kind == "bool":
		current = n.Value == "true"
	default:
		current = ojson.Number(n.Value)
	}
	v, err := convert(current, value)
	if err != nil {
		return err
	}
	if _, ok := v.(ojson.Number); n.Kind == "number" && !ok {
		return fmt.Errorf("%q não é um número", value)
	}
	if !write {
		return nil
	}
	text := string(ojson.Marshal(v))
	if n.Kind == "string" {
		text = es3Quotes.Replace(text)
	}
	d.replace(m.value, text)
	return nil
}

// Precaução, não confirmada na documentação: o Easy Save também trataria as aspas
// curvas como fim do texto e as grava com barra.
var es3Quotes = strings.NewReplacer("“", `\“`, "”", `\”`)

func (d *es3Doc) replace(v es3Span, text string) {
	d.raw = slices.Concat(d.raw[:v.start], []byte(text), d.raw[v.end:])
}

// export devolve o save como JSON ou, se o JSON perderia parte dele, como texto.
func (d *es3Doc) export() any {
	v, err := ojson.Parse(d.raw)
	if err != nil {
		return string(d.raw)
	}
	s := es3Scanner{data: d.raw, pos: d.root().start}
	s.value(nil)
	if s.members != countMembers(v) {
		return string(d.raw)
	}
	return v
}

func countMembers(v any) int {
	n := 0
	switch t := v.(type) {
	case *ojson.Object:
		n = t.Len()
		for _, k := range t.Keys() {
			n += countMembers(field(t, k))
		}
	case *ojson.Array:
		n = len(t.Items)
		for _, item := range t.Items {
			n += countMembers(item)
		}
	}
	return n
}

// importES3 embrulha o texto de um save que export não pôde converter em JSON.
func importES3(text string, box container) ([]byte, error) {
	out := box.wrap([]byte(text))
	if _, err := Decode("import.es3", out, nil); err != nil {
		return nil, fmt.Errorf("o save gerado com a compressão %q não pôde ser relido: %w", box, err)
	}
	return out, nil
}

type es3Span struct{ start, end int }

const maxES3Depth = 10000

// es3Scanner percorre o texto do Easy Save sem montar os valores na memória.
// Aceita o JSON e o que o Easy Save escreve fora dele: chaves que não são texto,
// barra antes de qualquer caractere e números sem representação em JSON.
type es3Scanner struct {
	data    []byte
	pos     int
	depth   int
	members int
}

func (s *es3Scanner) space() {
	for s.pos < len(s.data) && strings.IndexByte(" \t\r\n", s.data[s.pos]) >= 0 {
		s.pos++
	}
}

func (s *es3Scanner) next(c byte) bool {
	s.space()
	if s.pos < len(s.data) && s.data[s.pos] == c {
		s.pos++
		return true
	}
	return false
}

func (s *es3Scanner) unexpected() error {
	if s.pos >= len(s.data) {
		return errors.New("fim inesperado")
	}
	return fmt.Errorf("caractere inesperado %q na posição %d", s.data[s.pos], s.pos)
}

// value avança um valor e entrega a each os filhos diretos dele. Num vetor, a
// chave é vazia.
func (s *es3Scanner) value(each func(key, value es3Span)) (es3Span, error) {
	s.space()
	if s.pos >= len(s.data) {
		return es3Span{}, s.unexpected()
	}
	start := s.pos
	var err error
	switch s.data[s.pos] {
	case '{':
		err = s.container(true, '}', each)
	case '[':
		err = s.container(false, ']', each)
	case '"':
		err = s.str()
	default:
		err = s.scalar()
	}
	return es3Span{start, s.pos}, err
}

func (s *es3Scanner) container(object bool, end byte, each func(key, value es3Span)) error {
	s.pos++
	if s.depth++; s.depth > maxES3Depth {
		return errors.New("aninhamento excessivo")
	}
	defer func() { s.depth-- }()
	if s.next(end) {
		return nil
	}
	for {
		var key es3Span
		var err error
		if object {
			if key, err = s.value(nil); err != nil {
				return err
			}
			if !s.next(':') {
				return s.unexpected()
			}
		}
		value, err := s.value(nil)
		if err != nil {
			return err
		}
		s.members++
		if each != nil {
			each(key, value)
		}
		if s.next(',') {
			continue
		}
		if s.next(end) {
			return nil
		}
		return s.unexpected()
	}
}

func (s *es3Scanner) str() error {
	for s.pos++; s.pos < len(s.data); s.pos++ {
		switch s.data[s.pos] {
		case '"':
			s.pos++
			return nil
		case '\\':
			s.pos++
			if s.pos < len(s.data) && s.data[s.pos] == 'u' {
				hex := s.data[s.pos+1 : min(s.pos+5, len(s.data))]
				if _, err := strconv.ParseUint(string(hex), 16, 16); err != nil || len(hex) < 4 {
					return fmt.Errorf("escape \\u inválido na posição %d", s.pos-1)
				}
			}
		}
	}
	return s.unexpected()
}

func (s *es3Scanner) scalar() error {
	start := s.pos
	for s.pos < len(s.data) && strings.IndexByte(" \t\r\n,:]}", s.data[s.pos]) < 0 {
		s.pos++
	}
	switch word := string(s.data[start:s.pos]); word {
	case "true", "false", "null", "NaN", "Infinity", "-Infinity":
		return nil
	default:
		_, err := strconv.ParseFloat(word, 64)
		if strings.Trim(word, "+-0123456789.eE") == "" && (err == nil || errors.Is(err, strconv.ErrRange)) {
			return nil
		}
	}
	s.pos = start
	return s.unexpected()
}

// es3String lê um texto entre aspas já validado. Uma barra antes de um caractere
// que o JSON não escapa vale o próprio caractere.
func es3String(quoted string) string {
	strict := make([]byte, 0, len(quoted))
	for i := 0; i < len(quoted); i++ {
		if quoted[i] == '\\' {
			i++
			if strings.IndexByte(`"\/bfnrtu`, quoted[i]) >= 0 {
				strict = append(strict, '\\')
			}
		}
		strict = append(strict, quoted[i])
	}
	v, _ := ojson.Parse(strict)
	text, _ := v.(string)
	return text
}

// Package ojson lê e grava JSON preservando a ordem das chaves e o texto exato
// dos números. Um save editado precisa sair igual ao original em tudo que o
// usuário não tocou, o que map[string]any e float64 não garantem.
package ojson

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Number é um número JSON no texto original.
type Number string

// Array é um vetor JSON. É usado por ponteiro para poder crescer no lugar.
type Array struct {
	Items []any
}

// Object é um objeto JSON com ordem de inserção.
type Object struct {
	keys   []string
	values map[string]any
}

// NewObject cria um objeto vazio.
func NewObject() *Object {
	return &Object{values: map[string]any{}}
}

// Keys devolve as chaves na ordem de inserção.
func (o *Object) Keys() []string { return o.keys }

// Len devolve o número de chaves.
func (o *Object) Len() int { return len(o.keys) }

// Get devolve o valor da chave.
func (o *Object) Get(key string) (any, bool) {
	v, ok := o.values[key]
	return v, ok
}

// Object devolve o valor da chave quando ele é um objeto; senão, nil.
func (o *Object) Object(key string) *Object {
	if o == nil {
		return nil
	}
	v, _ := o.values[key].(*Object)
	return v
}

// Set grava a chave, mantendo a posição quando ela já existe.
func (o *Object) Set(key string, value any) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

// Delete remove a chave.
func (o *Object) Delete(key string) {
	if _, ok := o.values[key]; !ok {
		return
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			return
		}
	}
}

// Int converte um inteiro para Number.
func Int(v int) Number { return Number(strconv.Itoa(v)) }

// AsInt interpreta v como inteiro; frações são truncadas.
func AsInt(v any) (int, bool) {
	n, ok := v.(Number)
	if !ok {
		return 0, false
	}
	if i, err := strconv.Atoi(string(n)); err == nil {
		return i, true
	}
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return int(f), true
}

var errUnexpectedEnd = errors.New("json: fim inesperado")

// ErrNotFinite indica um número que o JSON não tem, mas que alguns jogos gravam.
var ErrNotFinite = errors.New("json: NaN ou Infinity")

const maxDepth = 10000

type parser struct {
	data      []byte
	pos       int
	depth     int
	notFinite bool // NaN e Infinity viram Number
}

// Parse lê um documento JSON completo. Um BOM UTF-8 inicial é ignorado.
func Parse(data []byte) (any, error) { return parse(data, false) }

// ParseNotFinite é Parse para os jogos que gravam NaN e Infinity, que viram Number.
func ParseNotFinite(data []byte) (any, error) { return parse(data, true) }

func parse(data []byte, notFinite bool) (any, error) {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}
	p := &parser{data: data, notFinite: notFinite}
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos != len(p.data) {
		return nil, fmt.Errorf("json: conteúdo após o fim do documento (posição %d)", p.pos)
	}
	return v, nil
}

func (p *parser) space() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) unexpected() error {
	if p.pos >= len(p.data) {
		return errUnexpectedEnd
	}
	return fmt.Errorf("json: caractere inesperado %q na posição %d", p.data[p.pos], p.pos)
}

func (p *parser) next(c byte) bool {
	p.space()
	if p.pos < len(p.data) && p.data[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *parser) value() (any, error) {
	p.space()
	if p.pos >= len(p.data) {
		return nil, errUnexpectedEnd
	}
	start := p.pos
	switch c := p.data[p.pos]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		return p.str()
	case p.literal("NaN"), p.literal("Infinity"), p.literal("-Infinity"):
		if p.notFinite {
			return Number(p.data[start:p.pos]), nil
		}
		return nil, ErrNotFinite
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	case p.literal("true"):
		return true, nil
	case p.literal("false"):
		return false, nil
	case p.literal("null"):
		return nil, nil
	}
	return nil, p.unexpected()
}

func (p *parser) literal(s string) bool {
	if strings.HasPrefix(string(p.data[p.pos:min(p.pos+len(s), len(p.data))]), s) {
		p.pos += len(s)
		return true
	}
	return false
}

func (p *parser) enter() error {
	p.pos++
	p.depth++
	if p.depth > maxDepth {
		return errors.New("json: aninhamento excessivo")
	}
	return nil
}

func (p *parser) object() (any, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	o := NewObject()
	if p.next('}') {
		return o, nil
	}
	for {
		p.space()
		if p.pos >= len(p.data) || p.data[p.pos] != '"' {
			return nil, p.unexpected()
		}
		key, err := p.str()
		if err != nil {
			return nil, err
		}
		if !p.next(':') {
			return nil, p.unexpected()
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		o.Set(key, v)
		if p.next(',') {
			continue
		}
		if p.next('}') {
			return o, nil
		}
		return nil, p.unexpected()
	}
}

func (p *parser) array() (any, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	a := &Array{}
	if p.next(']') {
		return a, nil
	}
	for {
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		a.Items = append(a.Items, v)
		if p.next(',') {
			continue
		}
		if p.next(']') {
			return a, nil
		}
		return nil, p.unexpected()
	}
}

func (p *parser) number() (any, error) {
	start := p.pos
	for p.pos < len(p.data) && strings.IndexByte("+-0123456789.eE", p.data[p.pos]) >= 0 {
		p.pos++
	}
	raw := string(p.data[start:p.pos])
	if _, err := strconv.ParseFloat(raw, 64); err != nil && !errors.Is(err, strconv.ErrRange) {
		return nil, fmt.Errorf("json: número inválido %q na posição %d", raw, start)
	}
	return Number(raw), nil
}

func (p *parser) str() (string, error) {
	p.pos++
	start := p.pos
	for p.pos < len(p.data) && p.data[p.pos] != '"' && p.data[p.pos] != '\\' {
		p.pos++
	}
	if p.pos < len(p.data) && p.data[p.pos] == '"' {
		s := string(p.data[start:p.pos])
		p.pos++
		return s, nil
	}
	buf := append([]byte(nil), p.data[start:p.pos]...)
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		p.pos++
		switch c {
		case '"':
			return string(buf), nil
		case '\\':
			if p.pos >= len(p.data) {
				return "", errUnexpectedEnd
			}
			e := p.data[p.pos]
			p.pos++
			switch e {
			case '"', '\\', '/':
				buf = append(buf, e)
			case 'b':
				buf = append(buf, '\b')
			case 'f':
				buf = append(buf, '\f')
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			case 'u':
				u, err := p.hex4()
				if err != nil {
					return "", err
				}
				if u >= 0xD800 && u < 0xDC00 && p.pos+6 <= len(p.data) && p.data[p.pos] == '\\' && p.data[p.pos+1] == 'u' {
					save := p.pos
					p.pos += 2
					lo, err := p.hex4()
					if err != nil {
						return "", err
					}
					if lo >= 0xDC00 && lo < 0xE000 {
						buf = utf8.AppendRune(buf, (rune(u)-0xD800)<<10+rune(lo)-0xDC00+0x10000)
						continue
					}
					p.pos = save
				}
				buf = AppendUnit(buf, u)
			default:
				return "", fmt.Errorf("json: escape inválido \\%c na posição %d", e, p.pos-1)
			}
		default:
			buf = append(buf, c)
		}
	}
	return "", errUnexpectedEnd
}

func (p *parser) hex4() (uint16, error) {
	if p.pos+4 > len(p.data) {
		return 0, errUnexpectedEnd
	}
	v, err := strconv.ParseUint(string(p.data[p.pos:p.pos+4]), 16, 16)
	if err != nil {
		return 0, fmt.Errorf("json: escape \\u inválido na posição %d", p.pos)
	}
	p.pos += 4
	return uint16(v), nil
}

// AppendUnit acrescenta uma unidade UTF-16 isolada. Strings JavaScript podem ter
// substitutos sem par; eles são guardados na forma de 3 bytes (WTF-8), porque
// utf8.AppendRune os trocaria por U+FFFD e corromperia o texto do save.
func AppendUnit(buf []byte, u uint16) []byte {
	if u >= 0xD800 && u < 0xE000 {
		return append(buf, 0xE0|byte(u>>12), 0x80|byte(u>>6)&0xBF, 0x80|byte(u)&0xBF)
	}
	return utf8.AppendRune(buf, rune(u))
}

// Surrogate lê o substituto isolado que AppendUnit gravou no começo de s, se houver.
// Em um texto fora de UTF-8, o 0xED pode ser só um caractere.
func Surrogate[T string | []byte](s T) (u uint16, ok bool) {
	if len(s) < 3 || s[0] != 0xED || s[1]&0xE0 != 0xA0 || s[2]&0xC0 != 0x80 {
		return 0, false
	}
	return 0xD000 | uint16(s[1]&0x3F)<<6 | uint16(s[2]&0x3F), true
}

// Marshal grava v de forma compacta, com os mesmos escapes de JSON.stringify.
func Marshal(v any) []byte { return appendValue(nil, v, "", "") }

// MarshalIndent grava v com recuo de dois espaços.
func MarshalIndent(v any) []byte { return appendValue(nil, v, "\n", "  ") }

func appendValue(buf []byte, v any, nl, indent string) []byte {
	inner := nl
	if nl != "" {
		inner = nl + indent
	}
	colon := ":"
	if nl != "" {
		colon = ": "
	}
	switch t := v.(type) {
	case nil:
		return append(buf, "null"...)
	case bool:
		return strconv.AppendBool(buf, t)
	case Number:
		return append(buf, t...)
	case int:
		return strconv.AppendInt(buf, int64(t), 10)
	case int64:
		return strconv.AppendInt(buf, t, 10)
	case string:
		return appendString(buf, t)
	case *Array:
		if len(t.Items) == 0 {
			return append(buf, "[]"...)
		}
		buf = append(buf, '[')
		for i, item := range t.Items {
			if i > 0 {
				buf = append(buf, ',')
			}
			buf = append(buf, inner...)
			buf = appendValue(buf, item, inner, indent)
		}
		buf = append(buf, nl...)
		return append(buf, ']')
	case *Object:
		if len(t.keys) == 0 {
			return append(buf, "{}"...)
		}
		buf = append(buf, '{')
		for i, k := range t.keys {
			if i > 0 {
				buf = append(buf, ',')
			}
			buf = append(buf, inner...)
			buf = appendString(buf, k)
			buf = append(buf, colon...)
			buf = appendValue(buf, t.values[k], inner, indent)
		}
		buf = append(buf, nl...)
		return append(buf, '}')
	}
	panic(fmt.Sprintf("ojson: tipo não suportado %T", v))
}

const hexDigits = "0123456789abcdef"

func appendString(buf []byte, s string) []byte {
	buf = append(buf, '"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		var esc string
		skip := 1
		switch {
		case c == '"':
			esc = `\"`
		case c == '\\':
			esc = `\\`
		case c == '\n':
			esc = `\n`
		case c == '\r':
			esc = `\r`
		case c == '\t':
			esc = `\t`
		case c == '\b':
			esc = `\b`
		case c == '\f':
			esc = `\f`
		case c < 0x20:
			esc = `\u00` + string(hexDigits[c>>4]) + string(hexDigits[c&15])
		case c == 0xED:
			u, ok := Surrogate(s[i:])
			if !ok {
				continue
			}
			// Parse juntaria os escapes de um par em um caractere só.
			if low, ok := Surrogate(s[i+3:]); ok && u < 0xDC00 && low >= 0xDC00 {
				i += 5
				continue
			}
			esc = fmt.Sprintf(`\u%04x`, u)
			skip = 3
		default:
			continue
		}
		buf = append(buf, s[start:i]...)
		buf = append(buf, esc...)
		i += skip - 1
		start = i + 1
	}
	buf = append(buf, s[start:]...)
	return append(buf, '"')
}

package godot

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ini"
)

// blankAfterSection é o que o ConfigFile grava depois do nome de cada seção.
var blankAfterSection = regexp.MustCompile(`\]\r?\n\r?\n`)

// commonValue casa com os valores que qualquer INI pode ter: lógicos, números e
// textos de uma linha sem aspas escapadas.
var commonValue = regexp.MustCompile(`^(true|false|-?[0-9]|"([^"\\\n]|\\[^"\n])*")`)

// parseConfig é mais rígido que o Godot, que ignora o que não entende e junta
// linhas em uma chave só: aqui isso indica um arquivo de outro programa.
func (f *File) parseConfig() error {
	if !utf8.Valid(f.data) || bytes.IndexByte(f.data, 0) >= 0 {
		return ErrNotGodot
	}
	var values []node
	entries, err := ini.Parse(f.data, ";", func(start int) (int, error) {
		p := textParser{f: f, pos: start}
		v, err := p.value(0)
		values = append(values, v)
		return p.pos, err
	})
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return errors.New("nenhuma chave")
	}

	// Um INI só com textos, números e lógicos pode ser de qualquer programa. Sem
	// outro sinal do Godot, não dá para dizer de quem é.
	signs, gap := false, 0
	type id struct{ section, key string }
	sections, keys := map[string]int{}, map[id]int{}
	for i, e := range entries {
		signs = signs || e.Section == "" || !commonValue.Match(f.data[e.Start:]) || blankAfterSection.Match(f.data[gap:e.Start])
		gap = e.End

		key, err := configKey(e.Key)
		if err != nil {
			return err
		}
		values[i].key = key
		at := &f.root
		if e.Section != "" {
			n, ok := sections[e.Section]
			if !ok {
				n = len(f.root)
				sections[e.Section] = n
				f.root = append(f.root, node{key: strings.ReplaceAll(e.Section, `\]`, "]"), kind: kDictionary})
			}
			at = &f.root[n].children
		}
		// O Godot junta seções repetidas e, em chaves repetidas, fica com a última.
		if n, repeated := keys[id{e.Section, key}]; repeated {
			(*at)[n] = values[i]
			continue
		}
		keys[id{e.Section, key}] = len(*at)
		*at = append(*at, values[i])
	}
	if !signs {
		return ErrNotGodot
	}
	uniqueKeys(f.root)
	return nil
}

func configKey(raw string) (string, error) {
	if strings.HasPrefix(raw, `"`) {
		return unquote([]byte(raw))
	}
	// O ConfigFile põe entre aspas a chave que tem qualquer outro caractere.
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"[]`, r) }) {
		return "", fmt.Errorf("a chave %q deveria estar entre aspas", raw)
	}
	return raw, nil
}

type textParser struct {
	f      *File
	pos    int
	locked bool
}

var errSyntax = errors.New("o valor não é um Variant do Godot")

// aliases são os nomes do Godot 3 que o 4 ainda lê.
var aliases = map[string]kind{
	"Matrix32": kTransform2D, "Quat": kQuaternion, "Rect3": kAABB, "Matrix3": kBasis, "Transform": kTransform3D,
	"PoolByteArray": kPackedByte, "ByteArray": kPackedByte,
	"PackedIntArray": kPackedInt32, "PoolIntArray": kPackedInt32, "IntArray": kPackedInt32,
	"PackedRealArray": kPackedFloat32, "PoolRealArray": kPackedFloat32, "FloatArray": kPackedFloat32,
	"PoolStringArray": kPackedString, "StringArray": kPackedString,
	"PoolVector2Array": kPackedVector2, "Vector2Array": kPackedVector2,
	"PoolVector3Array": kPackedVector3, "Vector3Array": kPackedVector3,
	"PoolVector4Array": kPackedVector4, "Vector4Array": kPackedVector4,
	"PoolColorArray": kPackedColor, "ColorArray": kPackedColor,
}

func init() {
	for k, name := range kindNames {
		aliases[name] = kind(k)
	}
}

func (p *textParser) peek() byte {
	if p.pos < len(p.f.data) {
		return p.f.data[p.pos]
	}
	return 0
}

// next pula espaços e comentários e devolve o próximo caractere sem consumi-lo.
func (p *textParser) next() byte {
	for ; ; p.pos++ {
		switch p.peek() {
		case ' ', '\t', '\r', '\n':
		case ';':
			for p.peek() != '\n' && p.pos < len(p.f.data) {
				p.pos++
			}
			if p.pos == len(p.f.data) {
				return 0
			}
		default:
			return p.peek()
		}
	}
}

func (p *textParser) expect(b byte) error {
	if p.next() != b {
		return errSyntax
	}
	p.pos++
	return nil
}

// list lê elementos separados por vírgula até end, já com a abertura consumida. O
// Godot aceita uma vírgula sobrando antes do fim.
func (p *textParser) list(end byte, item func() error) error {
	for p.next() != end {
		if err := item(); err != nil {
			return err
		}
		if p.next() != ',' {
			break
		}
		p.pos++
	}
	return p.expect(end)
}

func isAlpha(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' || b == '_' }
func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func (p *textParser) node(k kind, f form, start int) node {
	return node{kind: k, form: f, locked: p.locked, start: start, end: p.pos}
}

func (p *textParser) value(depth int) (node, error) {
	if depth > maxDepth {
		return node{}, errDepth
	}
	if err := p.f.add(1); err != nil {
		return node{}, err
	}
	// Um valor vazio na linha da chave não é gravado pelo Godot.
	if depth == 0 && (p.peek() == '\n' || p.peek() == ';') {
		return node{}, errSyntax
	}
	c := p.next()
	start := p.pos
	switch {
	case c == '{':
		p.pos++
		children, err := p.pairs('}', depth)
		n := p.node(kDictionary, opaque, start)
		n.children = children
		return n, err
	case c == '[':
		p.pos++
		n := node{}
		err := p.list(']', func() error {
			v, err := p.value(depth + 1)
			n.children = append(n.children, v)
			return err
		})
		n.kind, n.start, n.end = kArray, start, p.pos
		return n, err
	case c == '"':
		return p.str(kString)
	case c == '&' || c == '@':
		p.pos++
		return p.str(kStringName)
	case c == '#':
		for p.pos++; isDigit(p.peek()) || p.peek()|0x20 >= 'a' && p.peek()|0x20 <= 'f'; {
			p.pos++
		}
		return p.node(kColor, opaque, start), nil
	case c == '-' || isDigit(c):
		return p.number()
	case !isAlpha(c):
		return node{}, errSyntax
	}

	id := p.ident()
	switch id {
	case "true", "false":
		return p.node(kBool, textBool, start), nil
	case "null", "nil":
		return p.node(kNil, opaque, start), nil
	case "inf", "inf_neg", "nan":
		return p.node(kFloat, textFloat, start), nil
	case "Resource", "SubResource", "ExtResource":
		return p.resource(start)
	}
	k, ok := aliases[id]
	if !ok {
		return node{}, errSyntax
	}
	n, err := p.construct(k, depth)
	n.kind, n.locked, n.start, n.end = k, p.locked, start, p.pos
	return n, err
}

func (p *textParser) ident() string {
	start := p.pos
	for isAlpha(p.peek()) || p.pos > start && isDigit(p.peek()) {
		p.pos++
	}
	return string(p.f.data[start:p.pos])
}

// construct lê o que vem depois do nome do tipo, como em Vector2(1, 2).
func (p *textParser) construct(k kind, depth int) (node, error) {
	n := node{}
	if k == kArray || k == kDictionary {
		return p.typed(k, depth)
	}
	if err := p.expect('('); err != nil {
		return n, err
	}
	switch k {
	case kObject:
		return p.object(depth)
	case kCallable, kSignal:
		return n, p.expect(')')
	case kRID:
		if p.next() != ')' {
			if v, err := p.number(); err != nil || v.kind != kInt {
				return n, errSyntax
			}
		}
		return n, p.expect(')')
	case kNodePath:
		if _, err := p.str(kString); err != nil {
			return n, err
		}
		return n, p.expect(')')
	case kPackedByte:
		if p.next() == '"' {
			v, err := p.str(kString)
			if err != nil {
				return n, err
			}
			if _, err := base64.StdEncoding.DecodeString(p.f.value(&v)); err != nil {
				return n, err
			}
			return n, p.expect(')')
		}
		_, err := p.numbers(kInt)
		return n, err
	case kPackedString:
		err := p.list(')', func() error {
			if err := p.f.add(1); err != nil {
				return err
			}
			v, err := p.str(kString)
			n.children = append(n.children, v)
			return err
		})
		return n, err
	}

	element := k
	if packed[k] != 0 {
		element = packed[k]
	}
	names := parts[element]
	if packed[k] == 0 && names == nil {
		return n, errSyntax // bool(…), por exemplo
	}
	scalar := kFloat
	if element == kInt || intParts(element) {
		scalar = kInt
	}
	numbers, err := p.numbers(scalar)
	if err != nil {
		return n, err
	}
	if k == kPackedInt64 {
		for i := range numbers {
			numbers[i].form = textInt
		}
	}
	switch {
	case names == nil:
		n.children = numbers
	case packed[k] == 0 && len(numbers) != len(names) || len(numbers)%len(names) != 0:
		return n, errSyntax
	case packed[k] == 0:
		n = named(k, numbers)
	default:
		n.children = group(element, numbers)
	}
	return n, nil
}

// numbers lê os números de um construtor até o fecha parênteses.
func (p *textParser) numbers(k kind) ([]node, error) {
	var out []node
	err := p.list(')', func() error {
		if err := p.f.add(1); err != nil {
			return err
		}
		c := p.next()
		start := p.pos
		var n node
		if isAlpha(c) {
			switch p.ident() {
			case "inf", "inf_neg", "nan":
				n = p.node(k, 0, start)
			default:
				return errSyntax
			}
		} else {
			var err error
			if n, err = p.number(); err != nil {
				return err
			}
		}
		n.kind, n.form = k, textPart
		if k == kInt {
			n.form = textInt32
		}
		out = append(out, n)
		return nil
	})
	return out, err
}

func (p *textParser) number() (node, error) {
	p.next()
	start := p.pos
	if p.peek() == '-' {
		p.pos++
		if p.peek() == 'i' && p.ident() == "inf" {
			return p.node(kFloat, textFloat, start), nil
		}
	}
	digits := func() bool {
		from := p.pos
		for isDigit(p.peek()) {
			p.pos++
		}
		return p.pos > from
	}
	if !digits() {
		return node{}, errSyntax
	}
	isFloat := false
	if p.peek() == '.' {
		isFloat = true
		p.pos++
		digits()
	}
	if p.peek()|0x20 == 'e' {
		isFloat = true
		if p.pos++; p.peek() == '-' || p.peek() == '+' {
			p.pos++
		}
		if !digits() {
			return node{}, errSyntax
		}
	}
	if isFloat {
		return p.node(kFloat, textFloat, start), nil
	}
	return p.node(kInt, textInt, start), nil
}

func (p *textParser) str(k kind) (node, error) {
	if k == kString {
		p.next()
	}
	start := p.pos
	if p.peek() != '"' {
		return node{}, errSyntax
	}
	for p.pos++; p.peek() != '"'; p.pos++ {
		if p.peek() == '\\' {
			p.pos++
		}
		if p.pos >= len(p.f.data) {
			return node{}, errSyntax
		}
	}
	p.pos++
	n := p.node(k, textString, start)
	_, err := unquote(p.f.data[start:p.pos])
	return n, err
}

func (p *textParser) pairs(end byte, depth int) ([]node, error) {
	var out []node
	err := p.list(end, func() error {
		k, err := p.value(depth + 1)
		if err != nil {
			return err
		}
		if err := p.expect(':'); err != nil {
			return err
		}
		v, err := p.value(depth + 1)
		if err != nil {
			return err
		}
		v.key = p.f.label(&k)
		out = append(out, v)
		return nil
	})
	uniqueKeys(out)
	return out, err
}

// object lê Object(Classe,"propriedade":valor). O Godot cria o objeto ao abrir o
// arquivo; aqui ele é só um conjunto de valores.
func (p *textParser) object(depth int) (node, error) {
	n := node{}
	p.next()
	start := p.pos
	if p.ident() == "" {
		return n, errSyntax
	}
	class := node{key: classKey, kind: kString, start: start, end: p.pos}
	if err := p.expect(','); err != nil {
		return n, err
	}
	defer func(old bool) { p.locked = old }(p.locked)
	p.locked = true
	properties, err := p.pairs(')', depth)
	n.children = append([]node{class}, properties...)
	uniqueKeys(n.children)
	return n, err
}

// typed lê Array[int]([…]) e Dictionary[String, int]({…}).
func (p *textParser) typed(k kind, depth int) (node, error) {
	n := node{}
	if err := p.expect('['); err != nil {
		return n, err
	}
	types := 1
	if k == kDictionary {
		types = 2
	}
	for i := range types {
		if i > 0 {
			if err := p.expect(','); err != nil {
				return n, err
			}
		}
		p.next()
		start := p.pos
		switch p.ident() {
		case "":
			return n, errSyntax
		case "Resource", "SubResource", "ExtResource": // o script da classe
			if p.next() == '(' {
				if _, err := p.resource(start); err != nil {
					return n, err
				}
			}
		}
	}
	if err := p.expect(']'); err != nil {
		return n, err
	}
	if err := p.expect('('); err != nil {
		return n, err
	}
	open := byte('[')
	if k == kDictionary {
		open = '{'
	}
	if p.next() != open {
		return n, errSyntax
	}
	n, err := p.value(depth + 1)
	if err != nil {
		return n, err
	}
	return n, p.expect(')')
}

// resource lê Resource("res://…"), com um ou dois textos, sem abrir o caminho.
func (p *textParser) resource(start int) (node, error) {
	if err := p.expect('('); err != nil {
		return node{}, err
	}
	count := 0
	err := p.list(')', func() error {
		count++
		_, err := p.str(kString)
		return err
	})
	if err == nil && (count == 0 || count > 2) {
		err = errSyntax
	}
	return p.node(kObject, opaque, start), err
}

// quote escapa só o que o ConfigFile escapa: os outros caracteres, inclusive a
// quebra de linha, vão como estão.
func quote(s string) []byte {
	return []byte(`"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`)
}

func unquote(raw []byte) (string, error) {
	raw = raw[1 : len(raw)-1]
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw), nil
	}
	out := make([]byte, 0, len(raw))
	var lead rune
	for i := 0; i < len(raw); i++ {
		r := rune(-1)
		if raw[i] == '\\' {
			i++
			if i == len(raw) {
				return "", errSyntax
			}
			switch raw[i] {
			case 'b':
				r = '\b'
			case 't':
				r = '\t'
			case 'n':
				r = '\n'
			case 'f':
				r = '\f'
			case 'r':
				r = '\r'
			case 'u', 'U':
				size := 4
				if raw[i] == 'U' {
					size = 6
				}
				if i+size >= len(raw) {
					return "", errSyntax
				}
				v, err := strconv.ParseUint(string(raw[i+1:i+1+size]), 16, 32)
				if err != nil {
					return "", errSyntax
				}
				r = rune(v)
				i += size
			}
		}
		switch {
		case r >= 0xD800 && r < 0xDC00 && lead == 0:
			lead = r
			continue
		case lead != 0:
			if r = utf16.DecodeRune(lead, r); r == utf8.RuneError {
				return "", errSyntax
			}
			lead = 0
		case utf16.IsSurrogate(r):
			return "", errSyntax
		}
		if r < 0 {
			out = append(out, raw[i])
		} else {
			out = utf8.AppendRune(out, r)
		}
	}
	if lead != 0 {
		return "", errSyntax
	}
	return string(out), nil
}

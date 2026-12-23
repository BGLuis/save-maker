package godot

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var errBinary = errors.New("os dados não são valores de store_var")

// parseVars exige que os tamanhos, os tipos e o preenchimento com zeros batam até
// o último byte: o formato não tem assinatura, e é isso que o distingue de outro
// arquivo binário.
func (f *File) parseVars() error {
	p, empty := binParser{f: f, end: len(f.data)}, true
	for p.pos < len(f.data) {
		f.vars = append(f.vars, p.pos)
		p.end = len(f.data)
		size, err := p.u32()
		if err != nil || uint64(size) > uint64(p.end-p.pos) {
			return errBinary
		}
		p.end = p.pos + int(size)
		v, err := p.value(0)
		if err != nil {
			return err
		}
		if p.pos != p.end {
			return errBinary
		}
		empty = empty && v.kind == kNil
		f.root = append(f.root, v)
	}
	// Só com nulos não há o que editar, e oito bytes quase zerados são comuns em
	// outros formatos.
	if empty {
		return errBinary
	}
	// Quase todo save é um Dictionary só, e um nível a mais não ajudaria.
	if len(f.root) == 1 && f.root[0].kind == kDictionary {
		f.root = f.root[0].children
		return nil
	}
	for i := range f.root {
		f.root[i].key = fmt.Sprint(i)
	}
	return nil
}

type binParser struct {
	f        *File
	pos, end int
	locked   bool
}

func (p *binParser) take(n int) ([]byte, error) {
	if n < 0 || n > p.end-p.pos {
		return nil, errBinary
	}
	p.pos += n
	return p.f.data[p.pos-n : p.pos], nil
}

func (p *binParser) u32() (uint32, error) {
	raw, err := p.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(raw), nil
}

func padding(n int) int { return -n & 3 }

// str lê o tamanho, o texto em UTF-8 e o preenchimento até múltiplo de quatro.
func (p *binParser) str(k kind) (node, error) {
	start := p.pos
	text, err := p.bytes()
	if err != nil || !utf8.Valid(text) {
		return node{}, errBinary
	}
	return p.node(k, binString, start), nil
}

func (p *binParser) bytes() ([]byte, error) {
	size, err := p.u32()
	if err != nil || uint64(size) > uint64(p.end-p.pos) {
		return nil, errBinary
	}
	data, err := p.take(int(size))
	if err != nil {
		return nil, err
	}
	pad, err := p.take(padding(int(size)))
	for _, b := range pad {
		if b != 0 {
			return nil, errBinary
		}
	}
	return data, err
}

func (p *binParser) node(k kind, f form, start int) node {
	return node{kind: k, form: f, locked: p.locked, start: start, end: p.pos}
}

const flag64 = 1 << 16

// flags são os bits do cabeçalho que cada tipo pode usar, além do próprio tipo.
func (k kind) flags() uint32 {
	switch k {
	case kInt, kFloat, kObject, kPackedVector2, kPackedVector3, kPackedVector4:
		return flag64
	case kArray:
		return 0b11 << 16
	case kDictionary:
		return 0b1111 << 16
	}
	if parts[k] != nil && !intParts(k) && k != kColor {
		return flag64
	}
	return 0
}

func (p *binParser) value(depth int) (node, error) {
	if depth > maxDepth {
		return node{}, errDepth
	}
	if err := p.f.add(1); err != nil {
		return node{}, err
	}
	header, err := p.u32()
	if err != nil {
		return node{}, err
	}
	k := kind(header)
	if k >= kindCount || header&^(0xFF|k.flags()) != 0 {
		return node{}, errBinary
	}
	start, wide := p.pos, header&flag64 != 0
	var n node
	switch k {
	case kNil, kCallable:
	case kBool:
		v, err := p.u32()
		if err != nil || v > 1 {
			return node{}, errBinary
		}
		return p.node(k, binBool, start), nil
	case kInt, kFloat:
		return p.number(k, wide)
	case kString, kStringName:
		return p.str(k)
	case kNodePath:
		err = p.nodePath()
	case kRID:
		_, err = p.take(8)
	case kSignal:
		if _, err = p.str(kString); err == nil {
			_, err = p.take(8)
		}
	case kObject:
		if wide {
			_, err = p.take(8)
		} else {
			n.children, err = p.object(depth)
		}
	case kDictionary:
		n.children, err = p.dictionary(header, depth)
	case kArray:
		n.children, err = p.array(header, depth)
	case kPackedByte:
		_, err = p.bytes()
	case kPackedString:
		n.children, err = p.strings()
	default:
		if packed[k] == 0 {
			n, err = p.composite(k, wide)
			break
		}
		n.children, err = p.packed(k, wide)
	}
	n.kind, n.locked, n.start, n.end = k, p.locked, start, p.pos
	return n, err
}

func (p *binParser) number(k kind, wide bool) (node, error) {
	start, size, f := p.pos, 4, binInt32
	switch {
	case k == kInt && wide:
		size, f = 8, binInt64
	case k == kFloat && wide:
		size, f = 8, binFloat64
	case k == kFloat:
		f = binFloat32
	}
	_, err := p.take(size)
	return p.node(k, f, start), err
}

func (p *binParser) composite(k kind, wide bool) (node, error) {
	scalar := kFloat
	if intParts(k) {
		scalar = kInt
	}
	if err := p.f.add(len(parts[k])); err != nil {
		return node{}, err
	}
	numbers := make([]node, len(parts[k]))
	for i := range numbers {
		var err error
		if numbers[i], err = p.number(scalar, wide); err != nil {
			return node{}, err
		}
	}
	return named(k, numbers), nil
}

func (p *binParser) packed(k kind, wide bool) ([]node, error) {
	count, err := p.u32()
	if err != nil {
		return nil, err
	}
	element := packed[k]
	var out []node
	for range count {
		if err := p.f.add(1); err != nil {
			return nil, err
		}
		var n node
		if parts[element] != nil {
			n, err = p.composite(element, wide)
		} else {
			n, err = p.number(element, k == kPackedInt64 || k == kPackedFloat64)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (p *binParser) strings() ([]node, error) {
	count, err := p.u32()
	if err != nil {
		return nil, err
	}
	var out []node
	for range count {
		if err := p.f.add(1); err != nil {
			return nil, err
		}
		n, err := p.str(kString)
		if err != nil {
			return nil, err
		}
		if size := int(binary.LittleEndian.Uint32(p.f.data[n.start:])); size > 0 && p.f.data[n.start+4+size-1] == 0 {
			n.form = binStringZ
		}
		out = append(out, n)
	}
	return out, nil
}

// containerType pula o tipo dos elementos de Array[T] ou Dictionary[K, V].
func (p *binParser) containerType(how uint32) error {
	switch how & 0b11 {
	case 0:
		return nil
	case 1:
		k, err := p.u32()
		if err != nil || k >= uint32(kindCount) {
			return errBinary
		}
		return nil
	}
	_, err := p.str(kString)
	return err
}

func (p *binParser) array(header uint32, depth int) ([]node, error) {
	if err := p.containerType(header >> 16); err != nil {
		return nil, err
	}
	count, err := p.u32()
	if err != nil {
		return nil, err
	}
	var out []node
	for range count {
		n, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (p *binParser) dictionary(header uint32, depth int) ([]node, error) {
	for _, how := range []uint32{header >> 16, header >> 18} {
		if err := p.containerType(how); err != nil {
			return nil, err
		}
	}
	return p.pairs(func() (node, error) { return p.value(depth + 1) }, depth)
}

func (p *binParser) pairs(key func() (node, error), depth int) ([]node, error) {
	count, err := p.u32()
	if err != nil {
		return nil, err
	}
	var out []node
	for range count {
		k, err := key()
		if err != nil {
			return nil, err
		}
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		v.key = p.f.label(&k)
		out = append(out, v)
	}
	uniqueKeys(out)
	return out, nil
}

// object lê a classe e as propriedades de um objeto gravado inteiro. O Godot cria
// o objeto ao abrir o arquivo; aqui ele é só um conjunto de valores.
func (p *binParser) object(depth int) ([]node, error) {
	defer func(old bool) { p.locked = old }(p.locked)
	p.locked = true
	class, err := p.str(kString)
	if err != nil {
		return nil, err
	}
	class.key = classKey
	if binary.LittleEndian.Uint32(p.f.data[class.start:]) == 0 {
		return []node{class}, nil // objeto nulo
	}
	properties, err := p.pairs(func() (node, error) { return p.str(kString) }, depth)
	out := append([]node{class}, properties...)
	uniqueKeys(out)
	return out, err
}

const newNodePath = 1 << 31

func (p *binParser) nodePath() error {
	names, err := p.u32()
	if err != nil || names&newNodePath == 0 {
		return errBinary
	}
	subnames, err := p.u32()
	if err != nil {
		return err
	}
	absolute, err := p.u32()
	if err != nil || absolute > 1 {
		return errBinary
	}
	for range uint64(names&^newNodePath) + uint64(subnames) {
		if _, err := p.str(kString); err != nil {
			return err
		}
	}
	return nil
}

// describe mostra os valores que não podem ser editados.
func describe(k kind, raw []byte) string {
	u32 := func() (v uint32) {
		v, raw = binary.LittleEndian.Uint32(raw), raw[4:]
		return v
	}
	str := func() string {
		size := int(u32())
		s := string(raw[:size])
		raw = raw[size+padding(size):]
		return s
	}
	switch k {
	case kNil:
		return "null"
	case kRID, kObject:
		return fmt.Sprintf("%s(%d)", kindNames[k], binary.LittleEndian.Uint64(raw))
	case kSignal:
		return fmt.Sprintf("Signal(%q)", str())
	case kPackedByte:
		return `PackedByteArray("` + base64.StdEncoding.EncodeToString(raw[4:4+binary.LittleEndian.Uint32(raw)]) + `")`
	case kNodePath:
		names, subnames := int(u32()&^newNodePath), int(u32())
		var b strings.Builder
		if u32() == 1 {
			b.WriteByte('/')
		}
		for i := range names + subnames {
			switch {
			case i >= names:
				b.WriteByte(':')
			case i > 0:
				b.WriteByte('/')
			}
			b.WriteString(str())
		}
		return "NodePath(" + string(quote(b.String())) + ")"
	}
	return kindNames[k] + "()"
}

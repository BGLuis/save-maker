// Package marshal lê e grava Ruby Marshal 4.8, o formato dos saves e dados de
// RPG Maker XP, VX e VX Ace.
//
// Cada objeto Ruby vira um ponteiro único, então referências compartilhadas
// continuam compartilhadas ao regravar: um arquivo não editado sai idêntico.
package marshal

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
)

// Symbol é um símbolo Ruby (:nome).
type Symbol string

// Pair é um par ordenado de hash.
type Pair struct{ Key, Value any }

// Ivar é uma variável de instância; Name inclui o '@' quando existe no arquivo.
type Ivar struct {
	Name  Symbol
	Value any
}

type (
	// String é uma string Ruby. Bytes não tem encoding garantido: RGSS1 e RGSS2
	// não gravam essa informação.
	String struct {
		Bytes []byte
		Ivars []Ivar
		Class Symbol
	}
	// Float guarda o texto original do número.
	Float struct{ Text []byte }
	// Bignum é um inteiro fora da faixa de 31 bits do Fixnum.
	Bignum struct{ Value *big.Int }
	// Array é um vetor Ruby.
	Array struct {
		Items []any
		Class Symbol
	}
	// Hash é um hash Ruby com a ordem de inserção.
	Hash struct {
		Pairs      []Pair
		Default    any
		HasDefault bool
		Class      Symbol
	}
	// Object é uma instância de classe (ou Struct) com variáveis de instância.
	Object struct {
		Class    Symbol
		Ivars    []Ivar
		Extended []Symbol
		IsStruct bool
	}
	// UserDefined é um objeto serializado por _dump (Table, Color, Tone).
	UserDefined struct {
		Class Symbol
		Data  []byte
		Ivars []Ivar
	}
	// UserMarshal é um objeto serializado por marshal_dump.
	UserMarshal struct {
		Class Symbol
		Value any
	}
	// Regexp é uma expressão regular.
	Regexp struct {
		Source  []byte
		Options byte
		Ivars   []Ivar
	}
	// ClassRef é uma referência a classe ('c') ou módulo ('m').
	ClassRef struct {
		Kind byte
		Name []byte
	}
)

// Get devolve a variável de instância, com ou sem '@' no nome.
func (o *Object) Get(name string) (any, bool) {
	if o == nil {
		return nil, false
	}
	for _, iv := range o.Ivars {
		if string(iv.Name) == "@"+name || string(iv.Name) == name {
			return iv.Value, true
		}
	}
	return nil, false
}

// Set grava a variável de instância, criando "@name" se ela não existir.
func (o *Object) Set(name string, value any) {
	for i, iv := range o.Ivars {
		if string(iv.Name) == "@"+name || string(iv.Name) == name {
			o.Ivars[i].Value = value
			return
		}
	}
	o.Ivars = append(o.Ivars, Ivar{Symbol("@" + name), value})
}

// Get devolve o valor de uma chave int64 ou Symbol.
func (h *Hash) Get(key any) (any, bool) {
	for _, p := range h.Pairs {
		if p.Key == key {
			return p.Value, true
		}
	}
	return nil, false
}

// Set grava uma chave int64 ou Symbol.
func (h *Hash) Set(key, value any) {
	for i, p := range h.Pairs {
		if p.Key == key {
			h.Pairs[i].Value = value
			return
		}
	}
	h.Pairs = append(h.Pairs, Pair{key, value})
}

// Delete remove uma chave int64 ou Symbol.
func (h *Hash) Delete(key any) {
	h.Pairs = slices.DeleteFunc(h.Pairs, func(p Pair) bool { return p.Key == key })
}

// AsInt interpreta v como inteiro.
func AsInt(v any) (int, bool) {
	switch t := v.(type) {
	case int64:
		return int(t), true
	case *Bignum:
		if t.Value.IsInt64() {
			return int(t.Value.Int64()), true
		}
	case *Float:
		if f, err := strconv.ParseFloat(string(t.Text), 64); err == nil {
			return int(f), true
		}
	}
	return 0, false
}

var errTruncated = errors.New("marshal: arquivo truncado")

type reader struct {
	data    []byte
	pos     int
	symbols []Symbol
	objects []any
	depth   int
}

// ReadAll lê todos os documentos concatenados: o VX Ace grava dois por save, o
// VX e o XP gravam mais de dez.
func ReadAll(data []byte) ([]any, error) {
	var docs []any
	for pos := 0; pos < len(data); {
		if len(data)-pos < 2 || data[pos] != 4 || data[pos+1] != 8 {
			return nil, fmt.Errorf("marshal: cabeçalho 4.8 ausente na posição %d", pos)
		}
		r := &reader{data: data, pos: pos + 2}
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		docs = append(docs, v)
		pos = r.pos
	}
	if len(docs) == 0 {
		return nil, errTruncated
	}
	return docs, nil
}

func (r *reader) byte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errTruncated
	}
	r.pos++
	return r.data[r.pos-1], nil
}

func (r *reader) long() (int, error) {
	b, err := r.byte()
	if err != nil {
		return 0, err
	}
	c := int(int8(b))
	switch {
	case c == 0:
		return 0, nil
	case c > 4:
		return c - 5, nil
	case c < -4:
		return c + 5, nil
	}
	n := max(c, -c)
	v := 0
	if c < 0 {
		v = -1
	}
	for i := range n {
		b, err := r.byte()
		if err != nil {
			return 0, err
		}
		v &^= 0xFF << (8 * i)
		v |= int(b) << (8 * i)
	}
	return v, nil
}

func (r *reader) count() (int, error) {
	n, err := r.long()
	if err != nil {
		return 0, err
	}
	if n < 0 || n > len(r.data)-r.pos {
		return 0, errTruncated
	}
	return n, nil
}

func (r *reader) bytes() ([]byte, error) {
	n, err := r.count()
	if err != nil {
		return nil, err
	}
	b := bytes.Clone(r.data[r.pos : r.pos+n])
	r.pos += n
	return b, nil
}

func (r *reader) symbol() (Symbol, error) {
	b, err := r.byte()
	if err != nil {
		return "", err
	}
	return r.symbolOf(b)
}

func (r *reader) symbolOf(tag byte) (Symbol, error) {
	switch tag {
	case ':':
		b, err := r.bytes()
		if err != nil {
			return "", err
		}
		r.symbols = append(r.symbols, Symbol(b))
		return Symbol(b), nil
	case ';':
		i, err := r.long()
		if err != nil {
			return "", err
		}
		if i < 0 || i >= len(r.symbols) {
			return "", fmt.Errorf("marshal: símbolo %d inexistente", i)
		}
		return r.symbols[i], nil
	}
	return "", fmt.Errorf("marshal: esperava símbolo, veio %q na posição %d", tag, r.pos-1)
}

func (r *reader) ivars() ([]Ivar, error) {
	n, err := r.count()
	if err != nil {
		return nil, err
	}
	var out []Ivar
	for range n {
		name, err := r.symbol()
		if err != nil {
			return nil, err
		}
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		out = append(out, Ivar{name, v})
	}
	return out, nil
}

func (r *reader) value() (any, error) {
	if r.depth++; r.depth > 10000 {
		return nil, errors.New("marshal: aninhamento excessivo")
	}
	defer func() { r.depth-- }()

	tag, err := r.byte()
	if err != nil {
		return nil, err
	}
	switch tag {
	case '0':
		return nil, nil
	case 'T':
		return true, nil
	case 'F':
		return false, nil
	case 'i':
		n, err := r.long()
		return int64(n), err
	case ':', ';':
		return r.symbolOf(tag)
	case '@':
		i, err := r.long()
		if err != nil {
			return nil, err
		}
		if i < 0 || i >= len(r.objects) {
			return nil, fmt.Errorf("marshal: referência %d inexistente", i)
		}
		return r.objects[i], nil
	case 'I':
		if r.pos < len(r.data) && r.data[r.pos] == 'u' {
			r.pos++
			return r.userDefined(true)
		}
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		ivars, err := r.ivars()
		if err != nil {
			return nil, err
		}
		switch t := v.(type) {
		case *String:
			t.Ivars = ivars
		case *Regexp:
			t.Ivars = ivars
		default:
			return nil, fmt.Errorf("marshal: variáveis de instância em %T não suportadas", v)
		}
		return v, nil
	case '"':
		s := &String{}
		r.objects = append(r.objects, s)
		s.Bytes, err = r.bytes()
		return s, err
	case 'f':
		f := &Float{}
		r.objects = append(r.objects, f)
		f.Text, err = r.bytes()
		return f, err
	case 'l':
		return r.bignum()
	case '/':
		x := &Regexp{}
		r.objects = append(r.objects, x)
		if x.Source, err = r.bytes(); err != nil {
			return nil, err
		}
		x.Options, err = r.byte()
		return x, err
	case '[':
		a := &Array{}
		r.objects = append(r.objects, a)
		n, err := r.count()
		if err != nil {
			return nil, err
		}
		// Sem reservar n: listas aninhadas que declaram, cada uma, o resto do
		// arquivo multiplicariam a memória.
		a.Items = []any{}
		for range n {
			v, err := r.value()
			if err != nil {
				return nil, err
			}
			a.Items = append(a.Items, v)
		}
		return a, nil
	case '{', '}':
		h := &Hash{HasDefault: tag == '}'}
		r.objects = append(r.objects, h)
		n, err := r.count()
		if err != nil {
			return nil, err
		}
		for range n {
			k, err := r.value()
			if err != nil {
				return nil, err
			}
			v, err := r.value()
			if err != nil {
				return nil, err
			}
			h.Pairs = append(h.Pairs, Pair{k, v})
		}
		if h.HasDefault {
			h.Default, err = r.value()
		}
		return h, err
	case 'o', 'S':
		o := &Object{IsStruct: tag == 'S'}
		r.objects = append(r.objects, o)
		if o.Class, err = r.symbol(); err != nil {
			return nil, err
		}
		o.Ivars, err = r.ivars()
		return o, err
	case 'u':
		return r.userDefined(false)
	case 'U':
		u := &UserMarshal{}
		if u.Class, err = r.symbol(); err != nil {
			return nil, err
		}
		r.objects = append(r.objects, u)
		u.Value, err = r.value()
		return u, err
	case 'C':
		class, err := r.symbol()
		if err != nil {
			return nil, err
		}
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		switch t := v.(type) {
		case *String:
			t.Class = class
		case *Array:
			t.Class = class
		case *Hash:
			t.Class = class
		default:
			return nil, fmt.Errorf("marshal: subclasse de %T não suportada", v)
		}
		return v, nil
	case 'e':
		module, err := r.symbol()
		if err != nil {
			return nil, err
		}
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		o, ok := v.(*Object)
		if !ok {
			return nil, fmt.Errorf("marshal: extend em %T não suportado", v)
		}
		o.Extended = append([]Symbol{module}, o.Extended...)
		return o, nil
	case 'c', 'm':
		c := &ClassRef{Kind: tag}
		r.objects = append(r.objects, c)
		c.Name, err = r.bytes()
		return c, err
	}
	return nil, fmt.Errorf("marshal: tipo %q não suportado na posição %d", tag, r.pos-1)
}

func (r *reader) bignum() (any, error) {
	b := &Bignum{Value: new(big.Int)}
	r.objects = append(r.objects, b)
	sign, err := r.byte()
	if err != nil {
		return nil, err
	}
	shorts, err := r.count()
	if err != nil {
		return nil, err
	}
	if shorts*2 > len(r.data)-r.pos {
		return nil, errTruncated
	}
	raw := bytes.Clone(r.data[r.pos : r.pos+shorts*2])
	r.pos += shorts * 2
	slices.Reverse(raw)
	b.Value.SetBytes(raw)
	if sign == '-' {
		b.Value.Neg(b.Value)
	}
	return b, nil
}

// userDefined registra o objeto depois das variáveis de instância, a ordem que o
// Ruby usa para objetos com _load.
func (r *reader) userDefined(hasIvars bool) (any, error) {
	class, err := r.symbol()
	if err != nil {
		return nil, err
	}
	u := &UserDefined{Class: class}
	if u.Data, err = r.bytes(); err != nil {
		return nil, err
	}
	if hasIvars {
		if u.Ivars, err = r.ivars(); err != nil {
			return nil, err
		}
	}
	r.objects = append(r.objects, u)
	return u, nil
}

type writer struct {
	buf     []byte
	symbols map[Symbol]int
	objects map[any]int
	next    int
}

// WriteAll grava os documentos em sequência, cada um com o próprio cabeçalho.
func WriteAll(docs []any) ([]byte, error) {
	var out []byte
	for _, d := range docs {
		w := &writer{buf: append(out, 4, 8), symbols: map[Symbol]int{}, objects: map[any]int{}}
		if err := w.value(d); err != nil {
			return nil, err
		}
		out = w.buf
	}
	return out, nil
}

func (w *writer) long(v int) {
	switch {
	case v == 0:
		w.buf = append(w.buf, 0)
		return
	case v > 0 && v < 123:
		w.buf = append(w.buf, byte(v+5))
		return
	case v < 0 && v > -124:
		w.buf = append(w.buf, byte(v-5))
		return
	}
	var b [4]byte
	n := 0
	for x := v; n < 4; {
		b[n] = byte(x)
		n++
		x >>= 8
		if x == 0 || x == -1 {
			break
		}
	}
	if v > 0 {
		w.buf = append(w.buf, byte(n))
	} else {
		w.buf = append(w.buf, byte(-n))
	}
	w.buf = append(w.buf, b[:n]...)
}

func (w *writer) bytes(b []byte) {
	w.long(len(b))
	w.buf = append(w.buf, b...)
}

func (w *writer) symbol(s Symbol) {
	if i, ok := w.symbols[s]; ok {
		w.buf = append(w.buf, ';')
		w.long(i)
		return
	}
	w.symbols[s] = len(w.symbols)
	w.buf = append(w.buf, ':')
	w.bytes([]byte(s))
}

func (w *writer) ivars(ivars []Ivar) error {
	w.long(len(ivars))
	for _, iv := range ivars {
		w.symbol(iv.Name)
		if err := w.value(iv.Value); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) register(v any) {
	w.objects[v] = w.next
	w.next++
}

func (w *writer) class(c Symbol) {
	if c != "" {
		w.buf = append(w.buf, 'C')
		w.symbol(c)
	}
}

const fixnumMax = 1<<30 - 1

func (w *writer) value(v any) error {
	switch t := v.(type) {
	case nil:
		w.buf = append(w.buf, '0')
		return nil
	case bool:
		if t {
			w.buf = append(w.buf, 'T')
		} else {
			w.buf = append(w.buf, 'F')
		}
		return nil
	case int64:
		if t > fixnumMax || t < -fixnumMax-1 {
			return w.value(&Bignum{Value: big.NewInt(t)})
		}
		w.buf = append(w.buf, 'i')
		w.long(int(t))
		return nil
	case Symbol:
		w.symbol(t)
		return nil
	}

	if i, ok := w.objects[v]; ok {
		w.buf = append(w.buf, '@')
		w.long(i)
		return nil
	}

	switch t := v.(type) {
	case *String:
		w.register(v)
		if t.Ivars != nil {
			w.buf = append(w.buf, 'I')
		}
		w.class(t.Class)
		w.buf = append(w.buf, '"')
		w.bytes(t.Bytes)
		if t.Ivars != nil {
			return w.ivars(t.Ivars)
		}
	case *Float:
		w.register(v)
		w.buf = append(w.buf, 'f')
		w.bytes(t.Text)
	case *Bignum:
		w.register(v)
		sign := byte('+')
		if t.Value.Sign() < 0 {
			sign = '-'
		}
		raw := t.Value.Bytes()
		slices.Reverse(raw)
		if len(raw)%2 == 1 {
			raw = append(raw, 0)
		}
		w.buf = append(w.buf, 'l', sign)
		w.long(len(raw) / 2)
		w.buf = append(w.buf, raw...)
	case *Regexp:
		w.register(v)
		if t.Ivars != nil {
			w.buf = append(w.buf, 'I')
		}
		w.buf = append(w.buf, '/')
		w.bytes(t.Source)
		w.buf = append(w.buf, t.Options)
		if t.Ivars != nil {
			return w.ivars(t.Ivars)
		}
	case *Array:
		w.register(v)
		w.class(t.Class)
		w.buf = append(w.buf, '[')
		w.long(len(t.Items))
		for _, item := range t.Items {
			if err := w.value(item); err != nil {
				return err
			}
		}
	case *Hash:
		w.register(v)
		w.class(t.Class)
		tag := byte('{')
		if t.HasDefault {
			tag = '}'
		}
		w.buf = append(w.buf, tag)
		w.long(len(t.Pairs))
		for _, p := range t.Pairs {
			if err := w.value(p.Key); err != nil {
				return err
			}
			if err := w.value(p.Value); err != nil {
				return err
			}
		}
		if t.HasDefault {
			return w.value(t.Default)
		}
	case *Object:
		w.register(v)
		for _, m := range t.Extended {
			w.buf = append(w.buf, 'e')
			w.symbol(m)
		}
		tag := byte('o')
		if t.IsStruct {
			tag = 'S'
		}
		w.buf = append(w.buf, tag)
		w.symbol(t.Class)
		return w.ivars(t.Ivars)
	case *UserDefined:
		if t.Ivars != nil {
			w.buf = append(w.buf, 'I')
		}
		w.buf = append(w.buf, 'u')
		w.symbol(t.Class)
		w.bytes(t.Data)
		if t.Ivars != nil {
			if err := w.ivars(t.Ivars); err != nil {
				return err
			}
		}
		w.register(v)
	case *UserMarshal:
		w.register(v)
		w.buf = append(w.buf, 'U')
		w.symbol(t.Class)
		return w.value(t.Value)
	case *ClassRef:
		w.register(v)
		w.buf = append(w.buf, t.Kind)
		w.bytes(t.Name)
	default:
		return fmt.Errorf("marshal: tipo não suportado %T", v)
	}
	return nil
}

package gvas

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Node é um filho na árvore, com os mesmos campos de save.Node.
type Node struct {
	Key      string
	Kind     string
	Type     string
	Value    string
	Children int
	ReadOnly bool
}

func (n *node) isList() bool { return n.packed || n.shape.form == list }

func (n *node) len() int {
	switch {
	case n.packed:
		return int(n.end-n.off) / n.shape.size
	case n.shape.parts != nil:
		return len(n.shape.parts)
	}
	return len(n.children)
}

// child devolve uma cópia do filho i. Os elementos dos vetores de números e os
// campos de estruturas como Vector só existem aqui.
func (n *node) child(i int) node {
	if n.packed {
		off := n.off + int32(i*n.shape.size)
		_, elem, _ := strings.Cut(n.typ, "<")
		return node{
			key: strconv.Itoa(i), typ: strings.TrimSuffix(elem, ">"), shape: n.shape,
			off: off, end: off + int32(n.shape.size), locked: n.locked,
		}
	}
	if n.shape.parts != nil {
		off := n.off
		for _, p := range n.shape.parts[:i] {
			off += int32(p.shape.size)
		}
		p := n.shape.parts[i]
		return node{key: p.key, typ: p.shape.typ, shape: p.shape, off: off, end: off + int32(p.shape.size), locked: n.locked}
	}
	c := n.children[i]
	if n.isList() {
		c.key = strconv.Itoa(i)
	}
	return c
}

func (f *File) find(n *node, key string) (int, bool) {
	switch {
	case n.isList():
		i, err := strconv.Atoi(key)
		return i, err == nil && i >= 0 && i < n.len() && strconv.Itoa(i) == key
	case n.shape.parts != nil:
		i := slices.IndexFunc(n.shape.parts, func(p part) bool { return p.key == key })
		return i, i >= 0
	case len(n.children) <= 16:
		i := slices.IndexFunc(n.children, func(c node) bool { return c.key == key })
		return i, i >= 0
	}
	// Exportar procura cada filho pelo nome, e um mapa pode ter centenas de
	// milhares deles.
	at := &n.children[0]
	index := f.index[at]
	if index == nil {
		index = make(map[string]int, len(n.children))
		for i, c := range n.children {
			index[c.key] = i
		}
		f.index[at] = index
	}
	i, ok := index[key]
	return i, ok
}

// locate devolve os nós do caminho, da raiz ao último.
func (f *File) locate(path []string) ([]node, error) {
	chain := []node{f.root}
	for _, key := range path {
		last := &chain[len(chain)-1]
		i, ok := f.find(last, key)
		if !ok {
			return nil, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
		}
		chain = append(chain, last.child(i))
	}
	return chain, nil
}

func (f *File) describe(n *node) Node {
	out := Node{Key: n.key, Type: n.typ, Children: n.len()}
	switch {
	case n.isList():
		out.Kind = "array"
	case n.shape.form == object:
		out.Kind = "object"
	default:
		var editable bool
		out.Kind, out.Value, editable = n.shape.show(f.data[n.off:n.end])
		out.ReadOnly = !editable || n.locked
	}
	return out
}

// Children lista os filhos do nó em path.
func (f *File) Children(path []string) ([]Node, error) {
	chain, err := f.locate(path)
	if err != nil {
		return nil, err
	}
	n := &chain[len(chain)-1]
	out := make([]Node, n.len())
	for i := range out {
		c := n.child(i)
		out[i] = f.describe(&c)
	}
	return out, nil
}

// Set troca um valor simples, mantendo o tipo dele.
func (f *File) Set(path []string, value string) error { return f.set(path, value, true) }

// Check devolve o erro que Set daria, sem mudar o arquivo. Só fica de fora o que
// aparece ao reler o arquivo alterado.
func (f *File) Check(path []string, value string) error { return f.set(path, value, false) }

func (f *File) set(path []string, value string, write bool) error {
	if len(path) == 0 {
		return errors.New("a raiz não pode ser trocada")
	}
	chain, err := f.locate(path)
	if err != nil {
		return err
	}
	n, parent := &chain[len(chain)-1], &chain[len(chain)-2]
	switch now := f.describe(n); {
	case now.Kind == "object" || now.Kind == "array":
		return errors.New("só valores simples podem ser trocados")
	case now.ReadOnly:
		return errors.New("este valor é somente leitura")
	case now.Value == value:
		return nil
	}
	raw, err := n.shape.parse(value, f.data[n.off:n.end])
	if err != nil {
		return err
	}
	if strings.HasPrefix(parent.typ, "SetProperty") {
		for i := range parent.len() {
			if c := parent.child(i); bytes.Equal(f.data[c.off:c.end], raw) && c.off != n.off {
				return errors.New("este conjunto já tem esse valor, e o jogo descartaria a repetição")
			}
		}
	}
	if !write {
		return nil
	}
	data := slices.Concat(f.data[:n.off], raw, f.data[n.end:])
	grown := int64(len(raw)) - int64(n.end-n.off)
	for _, around := range chain {
		for _, at := range []int32{around.size, around.inner} {
			if at == 0 {
				continue
			}
			size := int64(binary.LittleEndian.Uint32(data[at:])) + grown
			if size > math.MaxInt32 {
				return errors.New("o texto é grande demais")
			}
			binary.LittleEndian.PutUint32(data[at:], uint32(size))
		}
	}
	next, err := Parse(data)
	if err != nil {
		return fmt.Errorf("a alteração deixaria o arquivo ilegível: %w", err)
	}
	// O arquivo pode ser legível e o valor ter virado outra coisa, em um tipo que é
	// reconhecido pelo conteúdo.
	chain, err = next.locate(path)
	if err != nil {
		return err
	}
	if got := chain[len(chain)-1]; got.shape != n.shape || got.off != n.off || int(got.end-got.off) != len(raw) {
		return errors.New("este valor mudaria o modo como o arquivo é lido")
	}
	*f = *next
	return nil
}

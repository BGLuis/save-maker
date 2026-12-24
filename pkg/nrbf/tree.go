package nrbf

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// maxDepth limita a árvore, não o arquivo: uma lista encadeada de cem mil nós
	// vira um caminho de cem mil chaves.
	maxDepth = 200
	// maxListed é o maior vetor de números mostrado posição por posição. Acima
	// disso costuma ser uma imagem ou um mapa.
	maxListed = 1 << 16
	// maxText limita a soma dos nomes e textos mostrados: uma referência de 5
	// bytes repete um texto de qualquer tamanho.
	maxText = 256 << 20
	// maxLabel limita o caminho mostrado no lugar de um objeto repetido.
	maxLabel = 200
)

var errTooMuchText = errors.New("NRBF: os textos repetidos tornam este save grande demais")

// Node é um filho na árvore, com os mesmos campos de save.Node.
type Node struct {
	Key      string
	Kind     string
	Value    string
	Children int
	ReadOnly bool
}

// place é a posição de um objeto na árvore. Os objetos formam um grafo, com
// ciclos: cada um é aberto só na posição mais próxima da raiz (pos em parent) e
// nas outras aparece como referência. Assim a árvore tem o tamanho do arquivo, e
// editar um objeto compartilhado muda o que todos os donos dele veem.
type place struct {
	placed bool
	parent *object
	pos    int
	depth  int

	// List<T> e Dictionary<K,V> aparecem como vetor e como objeto. list é o vetor
	// interno deles, e entries, os nomes das chaves do dicionário.
	list    *object
	size    int
	entries *names
}

type names struct {
	keys  []string
	index map[string]int
}

// uniqueNames numera os nomes repetidos.
func uniqueNames(keys []string) *names {
	n := &names{keys, make(map[string]int, len(keys))}
	next := map[string]int{}
	for i, base := range keys {
		base = strings.ToValidUTF8(base, "\uFFFD")
		key := base
		for _, used := n.index[key]; used; _, used = n.index[key] {
			next[base]++
			key = fmt.Sprintf("%s#%d", base, next[base]+1)
		}
		n.keys[i], n.index[key] = key, i
	}
	return n
}

// O C# guarda a propriedade automática Gold no campo <Gold>k__BackingField.
var backingField = regexp.MustCompile(`<([^<>]+)>k__BackingField`)

func memberNames(fields []string) *names {
	raw := make(map[string]bool, len(fields))
	for _, f := range fields {
		raw[f] = true
	}
	for i, f := range fields {
		if short := backingField.ReplaceAllString(f, "$1"); !raw[short] {
			fields[i] = short
		}
	}
	return uniqueNames(fields)
}

// member devolve o valor de um campo pelo nome.
func (o *object) member(name string) (value, bool) {
	if o.kind != isClass {
		return value{}, false
	}
	i, ok := o.class.names.index[name]
	if !ok {
		return value{}, false
	}
	return o.items[i], true
}

func (o *object) isEnum() bool {
	v, ok := o.member("value__")
	return ok && len(o.items) == 1 && v.kind == isPrimitive
}

func (o *object) isLeaf() bool {
	return o.kind == isText || o.kind == isChars || o.count > maxListed || o.isEnum()
}

func (o *object) len() int {
	switch {
	case o.entries != nil:
		return len(o.entries.keys)
	case o.list != nil:
		return o.size
	case o.packed != 0:
		return o.count
	}
	return len(o.items)
}

func (o *object) at(i int) value {
	switch {
	case o.entries != nil:
		v, _ := o.list.items[i].obj.member("value")
		return v
	case o.list != nil:
		return o.list.at(i)
	case o.packed != 0:
		return value{off: o.data + i*o.packed.size(), kind: isPrimitive, prim: o.packed}
	}
	return o.items[i]
}

// names devolve nil quando as chaves são posições.
func (o *object) names() *names {
	if o.entries != nil {
		return o.entries
	}
	if o.kind == isClass && o.list == nil {
		return o.class.names
	}
	return nil
}

func (o *object) key(i int) string {
	if n := o.names(); n != nil {
		return n.keys[i]
	}
	if o.lengths == nil {
		return strconv.Itoa(i)
	}
	parts := make([]string, len(o.lengths))
	for d, n := range slices.Backward(o.lengths) {
		parts[d] = strconv.Itoa(o.bounds[d] + i%n)
		i /= n
	}
	return strings.Join(parts, ",")
}

func (o *object) find(key string) (int, bool) {
	if n := o.names(); n != nil {
		i, ok := n.index[key]
		return i, ok
	}
	pos := 0
	if o.lengths == nil {
		pos, _ = strconv.Atoi(key)
	} else {
		parts := strings.Split(key, ",")
		if len(parts) != len(o.lengths) {
			return 0, false
		}
		for d, part := range parts {
			i, _ := strconv.Atoi(part)
			if i -= o.bounds[d]; i < 0 || i >= o.lengths[d] {
				return 0, false
			}
			pos = pos*o.lengths[d] + i
		}
	}
	return pos, pos >= 0 && pos < o.len() && o.key(pos) == key
}

// layout escolhe a posição de cada objeto, em largura a partir da raiz.
func (f *File) layout() error {
	if root := f.messages[0].root; len(f.messages) == 1 && !root.isLeaf() {
		f.top = root
	} else {
		f.top = &object{kind: isArray}
		if len(f.messages) == 1 {
			f.top = &object{class: &class{names: uniqueNames([]string{"value"})}}
		}
		for _, m := range f.messages {
			f.top.items = append(f.top.items, value{obj: m.root, off: m.root.off, kind: isInline})
		}
	}
	f.top.placed = true
	text := 0
	for queue := []*object{f.top}; len(queue) > 0; queue = queue[1:] {
		o := queue[0]
		if o.kind == isClass {
			f.openList(o)
			if err := f.openDictionary(o, maxText-text); err != nil {
				return err
			}
		}
		if n := o.names(); n != nil {
			for _, key := range n.keys {
				text += len(key)
			}
		}
		if o.packed != 0 || o.list != nil && o.list.packed != 0 {
			continue
		}
		for i := range o.len() {
			c := o.at(i).obj
			switch {
			case c == nil:
			case c.kind == isText:
				text += c.end - c.off
			case !c.placed && o.depth < maxDepth:
				c.placed, c.parent, c.pos, c.depth = true, o, i, o.depth+1
				queue = append(queue, c)
			}
		}
		if text > maxText {
			return errTooMuchText
		}
	}
	return nil
}

// adopt põe o vetor interno de uma coleção na posição dela.
func (o *object) adopt(inner *object) {
	o.list = inner
	inner.placed, inner.parent, inner.pos = true, o.parent, o.pos
}

func (f *File) openList(o *object) {
	items, _ := o.member("_items")
	size, _ := o.member("_size")
	if !strings.HasPrefix(o.class.name, "System.Collections.Generic.List`1[") || size.prim != primInt32 ||
		items.obj == nil || items.obj.kind != isArray || items.obj.placed || items.obj.lengths != nil || items.obj.isLeaf() {
		return
	}
	_, text, _, _ := primInt32.show(f.data, size.off)
	n, _ := strconv.Atoi(text)
	if n < 0 || n > items.obj.len() {
		return
	}
	o.size = n
	o.adopt(items.obj)
}

// openDictionary recusa o arquivo se os nomes das chaves passam de budget bytes.
func (f *File) openDictionary(o *object, budget int) error {
	if !strings.HasPrefix(o.class.name, "System.Collections.Generic.Dictionary`2[") {
		return nil
	}
	pairs, ok := o.member("KeyValuePairs")
	if !ok {
		// O .NET omite o campo quando o dicionário está vazio.
		if _, ok := o.member("HashSize"); ok {
			o.entries = uniqueNames(nil)
		}
		return nil
	}
	if pairs.obj == nil || pairs.obj.kind != isArray || pairs.obj.placed || pairs.obj.lengths != nil || pairs.obj.packed != 0 {
		return nil
	}
	// As chaves só são copiadas depois que todas foram aceitas: um arquivo pode ter
	// milhares de dicionários que falham no último par.
	found := make([]value, 0, len(pairs.obj.items))
	for _, p := range pairs.obj.items {
		if p.kind != isInline || p.obj.placed {
			return nil
		}
		key, hasKey := p.obj.member("key")
		_, hasValue := p.obj.member("value")
		if key.obj != nil && key.obj.isEnum() {
			key = key.obj.items[0]
		}
		if !hasKey || !hasValue {
			return nil
		}
		if key.kind != isPrimitive && (key.obj == nil || key.obj.kind != isText) {
			return nil
		}
		if key.obj != nil {
			budget -= key.obj.end - key.obj.off
		}
		found = append(found, key)
	}
	if budget < 0 {
		return errTooMuchText
	}
	keys := make([]string, len(found))
	for i, key := range found {
		if key.kind == isPrimitive {
			_, keys[i], _, _ = key.prim.show(f.data, key.off)
		} else {
			keys[i] = f.textOf(key.obj)
		}
	}
	for i, p := range pairs.obj.items {
		p.obj.placed, p.obj.parent, p.obj.pos = true, o, i
	}
	o.entries = uniqueNames(keys)
	o.adopt(pairs.obj)
	return nil
}

// node descreve a posição i de p. leaf é o valor que uma edição troca.
func (f *File) node(p *object, i int) (n Node, leaf value) {
	n, leaf = Node{Key: p.key(i), Kind: "string"}, p.at(i)
	o := leaf.obj
	if o != nil && o.kind != isText {
		switch {
		case !o.placed:
			n.Value, n.ReadOnly = "(fundo demais para mostrar)", true
			return n, leaf
		case o.parent != p || o.pos != i:
			n.Value, n.ReadOnly = "→ "+o.path(), true
			return n, leaf
		case o.isEnum():
			leaf = o.items[0]
		}
	}
	switch {
	case leaf.kind == isPrimitive:
		var editable bool
		n.Kind, n.Value, _, editable = leaf.prim.show(f.data, leaf.off)
		n.ReadOnly = !editable
	case o == nil:
		n.Kind, n.Value, n.ReadOnly = "null", "null", true
	case o.kind == isText:
		n.Value = strings.ToValidUTF8(f.textOf(o), "\uFFFD")
	case o.kind == isChars:
		n.Value = string(f.data[o.data:o.end])
	case o.isLeaf():
		n.Value, n.ReadOnly = fmt.Sprintf("(%d valores)", o.count), true
	default:
		n.Kind, n.Children = "array", o.len()
		if o.names() != nil {
			n.Kind = "object"
		}
	}
	return n, leaf
}

func (o *object) path() string {
	if o.parent == nil {
		return "(raiz)"
	}
	var chain []*object
	for ; o.parent != nil; o = o.parent {
		chain = append(chain, o)
	}
	// Os nomes podem ter megabytes, e cada referência ao objeto mostra o caminho.
	label := ""
	for i, c := range slices.Backward(chain) {
		key := c.parent.key(c.pos)
		label += key[:min(len(key), maxLabel+1)]
		if i > 0 {
			label += "."
		}
		if len(label) > maxLabel {
			return strings.ToValidUTF8(label[:maxLabel], "") + "…"
		}
	}
	return label
}

func (f *File) locate(path []string) (*object, error) {
	o := f.top
	for _, key := range path {
		i, ok := o.find(key)
		if !ok {
			return nil, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
		}
		c := o.at(i).obj
		if c == nil || c.isLeaf() || c.parent != o || c.pos != i {
			return nil, fmt.Errorf("%q não tem campos", strings.Join(path, "."))
		}
		o = c
	}
	return o, nil
}

// RootClass é o nome da classe do objeto raiz, ou vazio se ele não for de uma classe.
func (f *File) RootClass() string {
	if root := f.messages[0].root; root.kind == isClass {
		return root.class.name
	}
	return ""
}

// Children lista os filhos do nó em path.
func (f *File) Children(path []string) ([]Node, error) {
	o, err := f.locate(path)
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, o.len())
	for i := range nodes {
		nodes[i], _ = f.node(o, i)
	}
	return nodes, nil
}

// Set troca um valor simples, mantendo o tipo.
func (f *File) Set(path []string, text string) error { return f.set(path, text, true) }

// Check devolve o erro que Set daria, sem mudar o arquivo.
func (f *File) Check(path []string, text string) error { return f.set(path, text, false) }

func (f *File) set(path []string, text string, write bool) error {
	if len(path) == 0 {
		return errors.New("a raiz não pode ser trocada")
	}
	last := len(path) - 1
	o, err := f.locate(path[:last])
	if err != nil {
		return err
	}
	i, ok := o.find(path[last])
	if !ok {
		return fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
	}
	n, v := f.node(o, i)
	switch {
	case n.Children > 0 || n.Kind == "object" || n.Kind == "array":
		return errors.New("só valores simples podem ser trocados")
	case n.ReadOnly:
		return errors.New("este valor é somente leitura")
	case n.Value == text:
		return nil
	case !utf8.ValidString(text):
		return errors.New("o texto tem caracteres inválidos")
	case v.kind == isPrimitive:
		_, _, end, _ := v.prim.show(f.data, v.off)
		data, err := v.prim.parse(text, f.data[v.off:end])
		if err != nil || !write {
			return err
		}
		return f.apply(patch{v.off, end, data})
	case v.obj.kind == isChars:
		if want := len(utf16.Encode([]rune(n.Value))); len(utf16.Encode([]rune(text))) != want {
			return fmt.Errorf("este vetor guarda exatamente %d caracteres", want)
		}
		if !write {
			return nil
		}
		return f.apply(patch{v.obj.data, v.obj.end, []byte(text)})
	}
	if !write {
		return nil
	}
	return f.setText(v, text)
}

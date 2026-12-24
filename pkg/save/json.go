package save

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// jsonDoc é a base dos saves em JSON: o texto original, o arquivo inteiro (file) e o
// nó que contém os dados do jogo (root).
type jsonDoc struct {
	db     *gamedb.DB
	engine string
	box    container
	text   []byte
	file   any
	root   *ojson.Object
}

func (d *jsonDoc) Engine() string            { return d.engine }
func (d *jsonDoc) Container() string         { return d.box.describeJSON() }
func (d *jsonDoc) Bytes() ([]byte, error)    { return d.box.wrap(ojson.Rewrite(d.text, d.file)), nil }
func (d *jsonDoc) snapshot() ([]byte, error) { return ojson.Marshal(d.file), nil }

func (d *jsonDoc) restore(data []byte) error {
	v, err := ojson.Parse(data)
	if err != nil {
		return err
	}
	return d.bind(v)
}

// bind aceita o JSON do jogo, o JSON exportado por este programa e o embrulho
// {"@":"JsonEx","data":…} de alguns jogos.
func (d *jsonDoc) bind(v any) error {
	root, ok := v.(*ojson.Object)
	if !ok {
		return errors.New("o JSON não tem um objeto na raiz")
	}
	d.file = v
	if inner := root.Object("data"); inner != nil {
		at, _ := root.Get("@")
		if _, exported := root.Get("compression"); exported || at == "JsonEx" {
			root = inner
		}
	}
	d.root = root
	return nil
}

func bindJSON(text []byte, v any, box container, engine string, db *gamedb.DB) (Document, error) {
	d := &jsonDoc{db: db, engine: engine, box: box, text: text}
	if err := d.bind(v); err != nil {
		return nil, err
	}
	if engine == "" && isPGMMV(d.root) {
		d.engine = enginePGMMV
		return &pgmmvDoc{&genericDoc{d}}, nil
	}
	if engine == "" {
		if t := openTLD(d); t != nil {
			return t, nil
		}
	}
	if party := d.root.Object("party"); party != nil {
		if _, ok := party.Get("_gold"); ok || engine != "" {
			if d.engine == "" {
				d.engine = "RPG Maker MV/MZ"
			}
			return &mvDoc{d}, nil
		}
	}
	if engine != "" {
		return nil, errors.New("o arquivo abriu, mas não tem os dados de grupo de um save do RPG Maker (global e config não são saves de jogo)")
	}
	if isPixelCrushers(d.root) {
		d.engine = enginePixelCrushers
		return openPixelCrushers(d), nil
	}
	d.engine = "JSON genérico"
	return &genericDoc{d}, nil
}

// arrayOf devolve o vetor, desfazendo o embrulho {"@c":…,"@a":[…]} do MV 1.6.
func arrayOf(v any) *ojson.Array {
	if o, ok := v.(*ojson.Object); ok {
		v, _ = o.Get("@a")
	}
	a, _ := v.(*ojson.Array)
	return a
}

func field(o *ojson.Object, key string) any {
	if o == nil {
		return nil
	}
	v, _ := o.Get(key)
	return v
}

func intField(o *ojson.Object, key string) int {
	n, _ := ojson.AsInt(field(o, key))
	return n
}

func grow(a *ojson.Array, size int, fill any) {
	for len(a.Items) < size {
		a.Items = append(a.Items, fill)
	}
}

func variableOf(id int, name string, v any) Variable {
	out := Variable{ID: id, Name: name}
	switch t := v.(type) {
	case nil:
	case string:
		out.Value = t
	case ojson.Number:
		out.Value = string(t)
	default:
		out.Value = string(ojson.Marshal(v))
		_, isBool := v.(bool)
		out.Fixed = !isBool
	}
	return out
}

// convert interpreta o texto digitado mantendo o tipo do valor atual, porque os
// eventos do jogo comparam número com número e texto com texto.
func convert(current any, text string) (any, error) {
	switch current.(type) {
	case string:
		return text, nil
	case bool:
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, errors.New("o valor atual é lógico: use true ou false")
		}
		return b, nil
	case *ojson.Object, *ojson.Array:
		return nil, errors.New("esta variável guarda um valor composto; edite pela árvore de dados")
	}
	// O ojson aceita números como 007, que o jogo não conseguiria reler.
	number := []byte(strings.TrimSpace(text))
	if n, err := ojson.Parse(number); err == nil && json.Valid(number) {
		if num, ok := n.(ojson.Number); ok {
			return num, nil
		}
	}
	return text, nil
}

func sortItems(items []Item) []Item {
	slices.SortStableFunc(items, func(a, b Item) int {
		x, errX := strconv.Atoi(a.ID)
		y, errY := strconv.Atoi(b.ID)
		if errX == nil && errY == nil {
			return x - y
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items
}

// Node é um filho na árvore de dados. ReadOnly marca valores que só podem ser
// vistos, como os dados que o leitor preserva sem interpretar.
type Node struct {
	Key      string
	Kind     string // object, array, string, number, bool, null
	Type     string // tipo gravado no arquivo, quando há
	Value    string
	Children int
	ReadOnly bool
}

// Tree é implementada pelos saves que permitem editar qualquer valor. As chaves
// de um mesmo nível são únicas, porque é por elas que o caminho acha o nó, e
// SetNode recusa os nós ReadOnly. CheckNode devolve o erro que SetNode daria, sem
// mudar o save.
type Tree interface {
	Children(path []string) ([]Node, error)
	SetNode(path []string, value string) error
	CheckNode(path []string, value string) error
}

func (d *jsonDoc) lookup(path []string) (any, error) {
	var cur any = d.root
	for _, key := range path {
		var ok bool
		if cur, ok = child(cur, key); !ok {
			return nil, noPath(path)
		}
	}
	return cur, nil
}

func noPath(path []string) error {
	return fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
}

func child(v any, key string) (any, bool) {
	switch t := v.(type) {
	case *ojson.Object:
		return t.Get(key)
	case *ojson.Array:
		if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(t.Items) {
			return t.Items[i], true
		}
	}
	return nil, false
}

func nodeOf(key string, v any) Node {
	n := Node{Key: key}
	switch t := v.(type) {
	case *ojson.Object:
		n.Kind, n.Children = "object", t.Len()
	case *ojson.Array:
		n.Kind, n.Children = "array", len(t.Items)
	case string:
		n.Kind, n.Value = "string", t
	case ojson.Number:
		n.Kind, n.Value = "number", string(t)
	case bool:
		n.Kind, n.Value = "bool", strconv.FormatBool(t)
	default:
		n.Kind, n.Value = "null", "null"
	}
	return n
}

// Children lista os filhos do nó em path.
func (d *jsonDoc) Children(path []string) ([]Node, error) {
	v, err := d.lookup(path)
	if err != nil {
		return nil, err
	}
	nodes := []Node{}
	switch t := v.(type) {
	case *ojson.Object:
		for _, k := range t.Keys() {
			child, _ := t.Get(k)
			nodes = append(nodes, nodeOf(k, child))
		}
	case *ojson.Array:
		for i, child := range t.Items {
			nodes = append(nodes, nodeOf(strconv.Itoa(i), child))
		}
	}
	return nodes, nil
}

// SetNode troca um valor simples, mantendo o tipo atual.
func (d *jsonDoc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *jsonDoc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *jsonDoc) setNode(path []string, value string, write bool) error {
	if len(path) == 0 {
		return errors.New("a raiz não pode ser trocada")
	}
	parent, err := d.lookup(path[:len(path)-1])
	if err != nil {
		return err
	}
	current, err := d.lookup(path)
	if err != nil {
		return err
	}
	v, err := convert(current, value)
	if err != nil {
		return err
	}
	if _, wasNumber := current.(ojson.Number); wasNumber {
		if _, ok := v.(ojson.Number); !ok {
			return fmt.Errorf("%q não é um número", value)
		}
	}
	if !write {
		return nil
	}
	key := path[len(path)-1]
	switch t := parent.(type) {
	case *ojson.Object:
		t.Set(key, v)
	case *ojson.Array:
		i, _ := strconv.Atoi(key)
		t.Items[i] = v
	}
	return nil
}

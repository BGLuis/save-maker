package native

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

// treePage é de quantos em quantos filhos um nó é mostrado.
const treePage = 200

type treeState struct {
	open   map[string]bool // contêineres abertos, por pathID
	limit  map[string]int  // filhos mostrados dos que passaram da primeira página
	drafts map[string]*nodeDraft

	sel    []string // o nó selecionado
	onMore bool     // o cursor está na linha "Carregar mais" dos filhos de sel

	cache    map[string]children
	cacheRev int

	rows                []treeRow
	built               bool
	rowsRev, rowsLayout int
	layout              int // muda ao abrir, fechar e carregar mais
	cursor              int

	list                          ui.ListState
	reveal, focusTree, focusValue bool
	valueFocused                  time.Time
	original                      *pristine
	originalParent                string
	originalNodes                 []save.Node
	originalShape                 string
	originalWatched               bool
}

type children struct {
	nodes []save.Node
	err   error
}

type treeRow struct {
	node   save.Node
	parent int // linha do pai; -1 na raiz
	depth  int
	item   bool // é posição de uma lista
	open   bool
	more   int // numa linha "Carregar mais", quantos filhos faltam
}

// nodeDraft é o que foi digitado num nó. text diferente de base está por aplicar.
type nodeDraft struct {
	path                []string
	list, shape         string // de um item de lista: id do texto que o guarda e a forma da lista
	text, base, problem string

	checked    string
	checkedRev int
	valid      bool // problem já é o de checked em checkedRev
}

// pristine é o save como foi aberto, lido à parte para mostrar o valor original.
type pristine struct {
	ready chan struct{}
	doc   save.Document
}

func childID(parent, key string) string { return parent + strconv.Itoa(len(key)) + ":" + key }

func pathID(path []string) string {
	id := ""
	for _, k := range path {
		id = childID(id, k)
	}
	return id
}

func container(n save.Node) bool { return n.Kind == "object" || n.Kind == "array" }

func editable(n save.Node) bool { return !n.ReadOnly && !container(n) && n.Kind != "null" }

func (t *treeState) childrenOf(d *openSave, id string, path []string) children {
	if t.cache == nil || t.cacheRev != d.rev {
		t.cache, t.cacheRev = map[string]children{}, d.rev
	}
	c, ok := t.cache[id]
	if !ok {
		c.nodes, c.err = d.f.Doc.(save.Tree).Children(path)
		t.cache[id] = c
	}
	return c
}

func childIndex(nodes []save.Node, key string) int {
	return slices.IndexFunc(nodes, func(n save.Node) bool { return n.Key == key })
}

func (t *treeState) node(d *openSave, path []string) (save.Node, bool) {
	if len(path) == 0 {
		return save.Node{}, false
	}
	parent := path[:len(path)-1]
	nodes := t.childrenOf(d, pathID(parent), parent).nodes
	i := childIndex(nodes, path[len(path)-1])
	if i < 0 {
		return save.Node{}, false
	}
	return nodes[i], true
}

func (t *treeState) prepare() {
	if t.open == nil {
		t.open, t.limit = map[string]bool{"": true}, map[string]int{}
		t.drafts = map[string]*nodeDraft{}
	}
}

// build refaz as linhas visíveis quando o save muda ou um nó abre ou fecha.
func (t *treeState) build(d *openSave) {
	t.prepare()
	if t.built && t.rowsRev == d.rev && t.rowsLayout == t.layout {
		return
	}
	t.built, t.rowsRev, t.rowsLayout = true, d.rev, t.layout
	top := t.childrenOf(d, "", nil)
	root := save.Node{Kind: "object", Children: len(top.nodes)}
	if len(top.nodes) > 0 && top.nodes[0].Key == "0" && top.nodes[len(top.nodes)-1].Key == strconv.Itoa(len(top.nodes)-1) {
		root.Kind = "array"
	}
	t.rows = append(t.rows[:0], treeRow{node: root, parent: -1, open: t.open[""]})
	if t.open[""] {
		t.flatten(d, "", nil, 0)
	}
	t.locate()
}

// flatten acrescenta os filhos abertos da linha parent.
func (t *treeState) flatten(d *openSave, id string, path []string, parent int) {
	nodes := t.childrenOf(d, id, path).nodes
	depth, item := t.rows[parent].depth+1, t.rows[parent].node.Kind == "array"
	shown := min(len(nodes), max(treePage, t.limit[id]))
	for _, n := range nodes[:shown] {
		row := treeRow{node: n, parent: parent, depth: depth, item: item}
		sub := ""
		if container(n) && n.Children > 0 {
			sub = childID(id, n.Key)
			row.open = t.open[sub]
		}
		t.rows = append(t.rows, row)
		if row.open {
			t.flatten(d, sub, append(path, n.Key), len(t.rows)-1)
		}
	}
	if more := len(nodes) - shown; more > 0 {
		t.rows = append(t.rows, treeRow{parent: parent, depth: depth, more: more})
	}
}

// locate acha a linha da seleção. Um caminho que sumiu, ou que um pai fechado
// escondeu, leva a seleção para o pai mais próximo.
func (t *treeState) locate() {
	at := 0
	for level, key := range t.sel {
		next := slices.IndexFunc(t.rows[at+1:], func(r treeRow) bool {
			return r.parent == at && r.more == 0 && r.node.Key == key
		})
		if next < 0 {
			t.sel, t.onMore = t.sel[:level], false
			break
		}
		at += 1 + next
	}
	if t.onMore {
		next := slices.IndexFunc(t.rows[at+1:], func(r treeRow) bool { return r.parent == at && r.more > 0 })
		if next < 0 {
			t.onMore = false
		} else {
			at += 1 + next
		}
	}
	t.cursor = at
}

// path é o caminho do nó da linha i.
func (t *treeState) path(i int) []string {
	path := make([]string, t.rows[i].depth)
	for ; t.rows[i].parent >= 0; i = t.rows[i].parent {
		path[t.rows[i].depth-1] = t.rows[i].node.Key
	}
	return path
}

func (t *treeState) choose(i int) {
	t.cursor, t.onMore = i, t.rows[i].more > 0
	if t.onMore {
		t.sel = t.path(t.rows[i].parent)
	} else {
		t.sel = t.path(i)
	}
}

// setOpen abre ou fecha o contêiner da linha i.
func (t *treeState) setOpen(d *openSave, i int, open bool) {
	r := t.rows[i]
	if !container(r.node) || r.node.Children == 0 || r.open == open {
		return
	}
	t.open[pathID(t.path(i))] = open
	t.layout++
	t.build(d)
}

// loadMore mostra a próxima página e leva o cursor ao primeiro nó dela.
func (t *treeState) loadMore(d *openSave, i int) {
	parent := t.rows[i].parent
	id := pathID(t.path(parent))
	t.limit[id] = max(treePage, t.limit[id]) + treePage
	t.layout++
	onIt := t.onMore && t.cursor == i
	t.build(d)
	if onIt {
		t.choose(i)
	}
}

// showNode abre os pais de path e leva a janela até o nó.
func (a *app) showNode(path []string) {
	d := a.doc
	if d == nil || !d.hasTree() {
		return
	}
	a.screen = treeView
	t := &d.nodes
	t.prepare()
	found := 0
	for ; found < len(path); found++ {
		id := pathID(path[:found])
		i := childIndex(t.childrenOf(d, id, path[:found]).nodes, path[found])
		if i < 0 {
			break
		}
		t.open[id] = true
		t.limit[id] = max(t.limit[id], (i/treePage+1)*treePage)
	}
	t.sel, t.onMore = slices.Clone(path[:found]), false
	t.layout++
	t.reveal, t.focusTree = true, true
}

// draftOf devolve o que foi digitado no nó, criando-o com o valor atual.
func (t *treeState) draftOf(d *openSave, path []string, n save.Node) *nodeDraft {
	id := pathID(path)
	e := t.drafts[id]
	if e == nil {
		e = &nodeDraft{path: path, text: n.Value, base: n.Value}
		e.list, e.shape = listOf(d.f.Doc, path)
		t.drafts[id] = e
	}
	return e
}

// listOf devolve o id do texto que guarda o item em path e a forma da lista dele, ou
// vazio se path não for um item.
func listOf(doc save.Document, path []string) (list, shape string) {
	tree, ok := doc.(save.ListTree)
	if !ok {
		return "", ""
	}
	text, shape := tree.ListText(path)
	return pathID(text), shape
}

// clashes informa se o texto inteiro de uma lista e um item dela foram mudados juntos.
// Aplicar um muda o que o outro significa: o segundo 40 da lista pode virar outro.
func (t *treeState) clashes(e *nodeDraft) bool {
	if e.text == e.base {
		return false
	}
	id := pathID(e.path)
	for otherID, o := range t.drafts {
		if o.text != o.base && (o.list == id || e.list == otherID) {
			return true
		}
	}
	return false
}

// validate devolve por que o texto não pode ser aplicado, ou "".
func (e *nodeDraft) validate(d *openSave) string {
	if d.nodes.clashes(e) {
		return "O texto inteiro desta lista e um item dela foram mudados juntos. Reverta um dos dois."
	}
	if !e.valid || e.checked != e.text || e.checkedRev != d.rev {
		e.valid, e.checked, e.checkedRev, e.problem = true, e.text, d.rev, ""
		if e.text != e.base {
			if err := d.f.Doc.(save.Tree).CheckNode(e.path, e.text); err != nil {
				e.problem = sentence(err.Error())
			}
		}
	}
	return e.problem
}

// pending são os nós com um valor por aplicar, o selecionado primeiro.
func (t *treeState) pending() []*nodeDraft {
	var ids []string
	for id, e := range t.drafts {
		if e.text != e.base {
			ids = append(ids, id)
		}
	}
	sel := pathID(t.sel)
	slices.Sort(ids)
	slices.SortStableFunc(ids, func(a, b string) int {
		switch sel {
		case a:
			return -1
		case b:
			return 1
		}
		return 0
	})
	out := make([]*nodeDraft, len(ids))
	for i, id := range ids {
		out[i] = t.drafts[id]
	}
	return out
}

func (t *treeState) typed() bool {
	for _, e := range t.drafts {
		if e.text != e.base {
			return true
		}
	}
	return false
}

func (t *treeState) check(a *app) bool {
	for _, e := range t.pending() {
		if e.validate(a.doc) != "" {
			a.showNode(e.path)
			t.focusValue = true
			return false
		}
	}
	return true
}

func (t *treeState) store(doc save.Document) error {
	for _, e := range t.pending() {
		if err := doc.(save.Tree).SetNode(e.path, e.text); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(e.path, "."), err)
		}
	}
	return nil
}

func (t *treeState) settle() { clear(t.drafts) }

func (t *treeState) sync(d *openSave) {
	if !d.hasTree() {
		return
	}
	t.fetchOriginal(d)
	for id, e := range t.drafts {
		n, ok := t.node(d, e.path)
		if e.text == e.base || !ok || !editable(n) || n.Value != e.base {
			delete(t.drafts, id)
			continue
		}
		// Desfazer ou refazer a edição do texto pode pôr outro item na mesma chave. Em caso
		// de dúvida, perder o que foi digitado é melhor que gravar no item errado.
		if _, shape := listOf(d.f.Doc, e.path); shape != e.shape {
			delete(t.drafts, id)
		}
	}
}

// applyNode põe no save o que foi digitado num nó só.
func (a *app) applyNode(e *nodeDraft) {
	d := a.doc
	if d.leaving || e.text == e.base || e.validate(d) != "" {
		return
	}
	err := d.f.Edit(func(doc save.Document) error { return doc.(save.Tree).SetNode(e.path, e.text) })
	if err != nil {
		e.problem = sentence(err.Error())
		return
	}
	delete(d.nodes.drafts, pathID(e.path))
	d.changed()
}

// fetchOriginal lê o arquivo antes da primeira edição, ou na primeira visita à
// árvore: nos dois casos o disco ainda guarda o save como foi aberto.
func (t *treeState) fetchOriginal(d *openSave) {
	if t.original != nil {
		return
	}
	o := &pristine{ready: make(chan struct{})}
	t.original = o
	// A leitura fica aqui porque um Salvar pode vir logo em seguida e, no Windows,
	// não substitui um arquivo aberto. Se outro programa mudou o arquivo, o
	// original não é mais conhecido.
	var data []byte
	if modTime(d.f.Path).Equal(d.modified) {
		data, _ = os.ReadFile(d.f.Path)
	}
	f, name := d.f, filepath.Base(d.f.Path)
	go func() {
		defer close(o.ready)
		if data == nil {
			return
		}
		if doc, err := f.Reread(name, data, nil); err == nil {
			o.doc = doc
		}
	}()
}

// originalOf é o valor do nó ao abrir o save; false se não se sabe. shape é a forma atual
// da lista, se o nó for um item: com outra, a chave era de outro item.
func (t *treeState) originalOf(path []string, shape string) (string, bool) {
	select {
	case <-t.original.ready:
	default:
		return "", false
	}
	tree, ok := t.original.doc.(save.Tree)
	if !ok {
		return "", false
	}
	parent := path[:len(path)-1]
	if id := pathID(parent); t.originalNodes == nil || id != t.originalParent {
		nodes, err := tree.Children(parent)
		if err != nil {
			return "", false
		}
		t.originalParent, t.originalNodes = id, nodes
		_, t.originalShape = listOf(t.original.doc, path)
	}
	i := childIndex(t.originalNodes, path[len(path)-1])
	if i < 0 || container(t.originalNodes[i]) || shape != t.originalShape {
		return "", false
	}
	return t.originalNodes[i].Value, true
}

func (d *openSave) hasTree() bool {
	_, ok := d.f.Doc.(save.Tree)
	return ok
}

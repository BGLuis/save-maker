package native

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
)

type itemKey struct {
	kind gamedb.Kind
	id   string
}

// field é o campo de quantidade de um item. text diferente de base é um valor
// digitado e ainda não aplicado.
type field struct {
	text, base, problem string
	down, bumped        bool
	bumpedAt            time.Time
}

func (f *field) reset(n int) {
	f.text = strconv.Itoa(n)
	f.base, f.problem = f.text, ""
}

func (d *openSave) field(k itemKey) *field {
	f := d.fields[k]
	if f == nil {
		f = new(field)
		f.reset(d.owned[k.kind][k.id])
		d.fields[k] = f
	}
	return f
}

var kindNames = map[gamedb.Kind]string{gamedb.Items: "Itens", gamedb.Weapons: "Armas", gamedb.Armors: "Armaduras"}

// kinds são as categorias que o formato tem.
func (d *openSave) kinds() []gamedb.Kind {
	var out []gamedb.Kind
	for _, k := range gamedb.Kinds {
		if d.has(save.Section(k)) {
			out = append(out, k)
		}
	}
	return out
}

func (d *openSave) hasInventory() bool { return len(d.kinds()) > 0 }

func (d *openSave) readItems() {
	d.owned = map[gamedb.Kind]map[string]int{}
	for _, kind := range d.kinds() {
		m := map[string]int{}
		for _, it := range d.f.Doc.Items(kind) {
			m[it.ID] = it.Quantity
			d.itemNames[kind][it.ID] = library.Printable(it.Name)
		}
		d.owned[kind] = m
	}
}

// possessed conta os itens da categoria que o save tem.
func (d *openSave) possessed(kind gamedb.Kind) int {
	n := 0
	for _, q := range d.owned[kind] {
		if q > 0 {
			n++
		}
	}
	return n
}

// itemLimit é a maior quantidade que o formato grava sem perda.
func itemLimit(engine string) int {
	if engine == "RPG Maker 2000/2003" {
		return 99 // um byte, e o motor não aceita mais
	}
	return formatLimit(engine)
}

// maxItemID é o maior id que o formato aceita num item novo, ou zero quando não
// se cria item: no Wolf as linhas da tabela são fixas.
func maxItemID(engine string) int {
	switch {
	case engine == "RPG Maker 2000/2003":
		return 0x7FFF
	case strings.HasPrefix(engine, "Wolf"):
		return 0
	}
	return 1 << 20
}

type sortColumn int

const (
	byID sortColumn = iota
	byName
	byQuantity
)

// listKey é o que, mudando, refaz as linhas. Uma edição não refaz: nada pode
// sumir ou mudar de lugar sob o ponteiro.
type listKey struct {
	kind   gamedb.Kind
	filter string
	all    bool
	column sortColumn
	desc   bool
}

type invRow struct{ id, name string }

type inventoryState struct {
	tab    int
	filter string
	all    bool // completar com o banco do jogo
	column sortColumn
	desc   bool

	key      listKey
	built    bool
	rev      int
	rows     []invRow
	total    int // linhas sem o filtro
	list     ui.ListState
	selected map[string]bool
	reveal   string // linha a trazer para a vista

	mark slidingMark

	adding, bulk         bool // os painéis abertos
	addID, addAmount     string
	bulkAmount, panelErr string
}

func (d *openSave) kind() gamedb.Kind {
	kinds := d.kinds()
	d.inv.tab = max(0, min(d.inv.tab, len(kinds)-1))
	return kinds[d.inv.tab]
}

// fold tira maiúsculas e acentos, para o filtro.
func fold(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(s)))
}

func compareID(a, b string) int {
	x, errX := strconv.Atoi(a)
	y, errY := strconv.Atoi(b)
	if errX == nil && errY == nil {
		return cmp.Compare(x, y)
	}
	return cmp.Compare(a, b)
}

// paddedID escreve o id como a tabela o mostra.
func paddedID(id string) string {
	if n, err := strconv.Atoi(id); err == nil && n >= 0 {
		return strings.Repeat("0", max(0, 3-len(id))) + id
	}
	return library.Printable(id)
}

// rows devolve as linhas da tabela, refeitas só quando a aba, o filtro ou a ordem
// mudam.
func (d *openSave) rows() []invRow {
	v := &d.inv
	kind := d.kind()
	key := listKey{kind, v.filter, v.all && d.catalog[kind] > 0, v.column, v.desc}
	if v.selected == nil {
		v.selected = map[string]bool{}
	}
	switch {
	case !v.built || key != v.key:
		// A seleção nunca alcança linhas que o filtro escondeu.
		if v.built && (key.kind != v.key.kind || key.filter != v.key.filter || key.all != v.key.all) {
			clear(v.selected)
			v.bulk = false
			v.list.ScrollTo(0, ui.Start)
		}
		items := d.withTyped(kind, d.f.Inventory(kind, key.all))
		v.key, v.built, v.rev, v.total = key, true, d.rev, len(items)
		want := fold(strings.TrimSpace(key.filter))
		v.rows = make([]invRow, 0, len(items))
		for _, it := range items {
			name := library.Printable(it.Name)
			if want == "" || strings.Contains(fold(name), want) || strings.Contains(paddedID(it.ID), want) {
				v.rows = append(v.rows, invRow{it.ID, name})
			}
		}
		owned := d.owned[kind]
		slices.SortStableFunc(v.rows, func(a, b invRow) int {
			n := 0
			switch key.column {
			case byName:
				n = cmp.Compare(fold(a.name), fold(b.name))
			case byQuantity:
				n = cmp.Compare(owned[a.id], owned[b.id])
			}
			n = cmp.Or(n, compareID(a.id, b.id))
			if key.desc {
				return -n
			}
			return n
		})
		shown := make(map[string]bool, len(v.rows))
		for _, r := range v.rows {
			shown[r.id] = true
		}
		for id := range v.selected {
			if !shown[id] {
				delete(v.selected, id)
			}
		}
	case v.rev != d.rev:
		// O que a edição criou entra no fim, sem deslocar as outras linhas.
		v.rev = d.rev
		have := make(map[string]bool, len(v.rows))
		for _, r := range v.rows {
			have[r.id] = true
		}
		var fresh []string
		for id := range d.owned[kind] {
			if !have[id] && key.filter == "" {
				fresh = append(fresh, id)
			}
		}
		slices.SortFunc(fresh, compareID)
		for _, id := range fresh {
			v.rows = append(v.rows, invRow{id, d.itemNames[kind][id]})
		}
		v.total += len(fresh)
	}
	return v.rows
}

// withTyped junta a items os que têm um valor digitado e não estariam na lista.
// Sem a linha não haveria como ver nem corrigir um valor que impede de salvar.
func (d *openSave) withTyped(kind gamedb.Kind, items []save.Item) []save.Item {
	for k, f := range d.fields {
		if k.kind != kind || f.text == f.base || slices.ContainsFunc(items, func(it save.Item) bool { return it.ID == k.id }) {
			continue
		}
		name := d.itemNames[kind][k.id]
		if n, err := strconv.Atoi(k.id); err == nil && name == "" {
			name = d.f.DB.ItemName(kind, n)
		}
		items = append(items, save.Item{ID: k.id, Name: name})
	}
	return items
}

// showItem leva a janela até a linha de k.
func (a *app) showItem(k itemKey) {
	d := a.doc
	a.screen = inventoryView
	d.inv.tab = slices.Index(d.kinds(), k.kind)
	d.inv.filter, d.inv.reveal = "", k.id
}

// setItem muda a quantidade de um item.
func (a *app) setItem(k itemKey, n int) {
	d := a.doc
	if d.leaving {
		return
	}
	f := d.field(k)
	f.reset(d.owned[k.kind][k.id])
	if n == d.owned[k.kind][k.id] {
		return
	}
	if err := d.f.Edit(func(doc save.Document) error { return doc.SetItem(k.kind, k.id, n) }); err != nil {
		a.notice = "Não consegui mudar a quantidade: " + library.Printable(err.Error())
		return
	}
	d.changed()
}

// step soma delta à quantidade, partindo do que estiver digitado.
func (a *app) step(k itemKey, delta int) {
	d := a.doc
	f := d.field(k)
	limit := itemLimit(d.engine)
	n := d.owned[k.kind][k.id]
	if f.text != f.base {
		if typed, err := parseAmount(f.text, limit); err == nil {
			n = typed
		}
	}
	if delta > 0 && n >= limit {
		f.bumped = true
	} else {
		n = max(0, n+delta)
	}
	a.setItem(k, n)
}

// selection são as linhas marcadas, na ordem da tabela.
func (d *openSave) selection() []string {
	var out []string
	for _, r := range d.inv.rows {
		if d.inv.selected[r.id] {
			out = append(out, r.id)
		}
	}
	return out
}

// setSelected dá a mesma quantidade às linhas marcadas, numa edição só.
func (a *app) setSelected(c *ui.Context, n int, done string) {
	d := a.doc
	if d.leaving {
		return
	}
	kind := d.kind()
	var change []string
	for _, id := range d.selection() {
		// O pedido vale mais que o que estava digitado nessas linhas.
		d.field(itemKey{kind, id}).reset(d.owned[kind][id])
		if d.owned[kind][id] != n {
			change = append(change, id)
		}
	}
	if len(change) == 0 {
		c.Toast("Nada mudou: já estava assim.")
		return
	}
	err := d.f.Edit(func(doc save.Document) error {
		for _, id := range change {
			if err := doc.SetItem(kind, id, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.Toast(library.Printable(err.Error()))
		return
	}
	d.changed()
	a.offerUndo(c, done+": "+number(len(change))+plural(len(change), " item", " itens"))
}

// addItem cria o item pedido no painel; o erro fica no painel.
func (a *app) addItem(c *ui.Context) {
	d := a.doc
	v := &d.inv
	if d.leaving {
		return
	}
	kind := d.kind()
	id, err := strconv.Atoi(strings.TrimSpace(v.addID))
	if most := maxItemID(d.engine); err != nil || id < 1 || id > most {
		v.panelErr = "Digite o ID: um número de 1 a " + number(most) + "."
		return
	}
	n, err := parseAmount(v.addAmount, itemLimit(d.engine))
	if err != nil {
		v.panelErr = err.Error()
		return
	}
	if n == 0 {
		v.panelErr = "A quantidade tem de ser pelo menos 1."
		return
	}
	k := itemKey{kind, strconv.Itoa(id)}
	if err := d.f.Edit(func(doc save.Document) error { return doc.SetItem(k.kind, k.id, n) }); err != nil {
		v.panelErr = library.Printable(err.Error())
		return
	}
	v.adding, v.reveal = false, k.id
	d.field(k).reset(n)
	d.changed()
	a.offerUndo(c, d.itemNames[kind][k.id]+" × "+number(n))
}

package native

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

// charRow é uma linha da lista: o rótulo de um grupo ou um herói.
type charRow struct {
	title string
	actor int // índice em openSave.actors, se title está vazio
}

type charState struct {
	hero   string // o herói aberto
	filter string

	built  bool
	rev    int
	key    string // o filtro com que rows foi feita
	rows   []charRow
	list   ui.ListState
	mark   slidingMark
	follow bool     // trazer o herói aberto para a vista
	reveal fieldKey // o campo a trazer para a vista
}

func (d *openSave) readActors() {
	d.stats = map[fieldKey]int{}
	d.actors, d.heroes, d.party = nil, 0, nil
	if !d.has(save.SectionParty) {
		return
	}
	d.actors = d.f.Doc.Actors()
	d.heroes = len(d.actors)
	for i := range d.actors {
		actor := &d.actors[i]
		actor.Name = library.Printable(actor.Name)
		for _, s := range actor.Stats {
			d.stats[fieldKey{hero: actor.ID, id: s.Key}] = s.Value
		}
		if actor.InParty {
			d.party = append(d.party, *actor)
		}
	}
}

// levelMovesExp descobre, numa cópia do save, se mudar o nível muda a EXP: no XP
// e no VX isso depende de o save trazer a tabela de experiência.
func levelMovesExp(f *save.File) bool {
	raw, err := f.Doc.Bytes()
	if err != nil {
		return false
	}
	doc, err := save.Decode(f.Path, raw, f.DB)
	if err != nil {
		return false
	}
	for _, actor := range doc.Actors() {
		was, ok := actor.Stat("exp")
		if !ok {
			continue
		}
		// Dois níveis: a EXP atual pode já ser o mínimo de um deles.
		for _, level := range []int{2, 3} {
			if doc.SetActor(actor.ID, "level", level) != nil {
				return false
			}
			i := slices.IndexFunc(doc.Actors(), func(a save.Actor) bool { return a.ID == actor.ID })
			if now, _ := doc.Actors()[i].Stat("exp"); now != was {
				return true
			}
		}
		return false
	}
	return false
}

// limits são os valores que o campo aceita sem que o formato corte ou troque.
func (d *openSave) limits(k fieldKey) (lo, hi int) {
	if k.hero == "" {
		return 0, itemLimit(d.engine)
	}
	hi = formatLimit(d.engine)
	switch {
	case k.id == "level" && strings.HasPrefix(d.engine, "RPG Maker"):
		if d.engine == "RPG Maker 2000/2003" {
			return 1, hi
		}
		return 1, 999
	case strings.HasSuffix(k.id, "_plus"):
		return -hi - 1, hi
	}
	return 0, hi
}

func (d *openSave) parse(k fieldKey, text string) (int, error) {
	lo, hi := d.limits(k)
	return parseValue(text, lo, hi)
}

// maxKeys são os nomes com que um save guarda o máximo de cada reserva.
var maxKeys = []struct {
	current string
	most    []string
}{{"hp", []string{"maxhp", "max_hp"}}, {"mp", []string{"maxmp", "max_mp"}}, {"sp", []string{"maxsp", "max_sp"}}}

// pairProblem recusa um valor atual acima de um máximo gravado no save. O máximo
// calculado pela classe não conta: o equipamento pode aumentá-lo.
func (d *openSave) pairProblem(changes map[fieldKey]int) (fieldKey, string) {
	for _, actor := range d.actors {
		for _, pair := range maxKeys {
			for _, name := range pair.most {
				most, cur := fieldKey{hero: actor.ID, id: name}, fieldKey{hero: actor.ID, id: pair.current}
				m, stored := d.stats[most]
				c, has := d.stats[cur]
				if !stored || !has {
					continue
				}
				newMost, onMost := changes[most]
				newCur, onCur := changes[cur]
				if onMost {
					m = newMost
				}
				if onCur {
					c = newCur
				}
				// Zero gravado e não mexido é um máximo que o jogo não usa.
				switch {
				case !onMost && !onCur, !onMost && m <= 0, c <= m:
				case onCur:
					return cur, "Acima do máximo (" + number(m) + ")."
				default:
					return most, "Abaixo do valor atual (" + number(c) + ")."
				}
			}
		}
	}
	return fieldKey{}, ""
}

func store(doc save.Document, k fieldKey, n int) error {
	if k.hero != "" {
		return doc.SetActor(k.hero, k.id, n)
	}
	return doc.SetItem(k.kind, k.id, n)
}

// setValue grava um número, se o formato o aceita como está.
func (a *app) setValue(k fieldKey, n int) {
	d := a.doc
	if d.leaving {
		return
	}
	f := d.field(k)
	if n == d.value(k) {
		f.reset(n)
		return
	}
	// O que o formato cortaria é recusado aqui, e o campo guarda o pedido.
	_, err := d.parse(k, strconv.Itoa(n))
	problem := ""
	if err != nil {
		problem = err.Error()
	} else {
		_, problem = d.pairProblem(map[fieldKey]int{k: n})
	}
	if problem != "" {
		f.text, f.problem = strconv.Itoa(n), problem
		return
	}
	f.reset(d.value(k))
	if err := d.f.Edit(func(doc save.Document) error { return store(doc, k, n) }); err != nil {
		a.notice = "Não consegui mudar o valor: " + library.Printable(err.Error())
		return
	}
	// O erro do atual ou do máximo pode ter deixado de valer.
	for other, o := range d.fields {
		if other.hero == k.hero && k.hero != "" {
			o.problem = ""
		}
	}
	d.changed()
}

// step soma delta ao número, partindo do que estiver digitado.
func (a *app) step(k fieldKey, delta int) {
	d := a.doc
	f := d.field(k)
	lo, hi := d.limits(k)
	n := d.value(k)
	if f.text != f.base {
		if typed, err := d.parse(k, f.text); err == nil {
			n = typed
		}
	}
	switch {
	case delta > 0 && n >= hi, delta < 0 && n <= lo:
		f.bumped = true
		return
	}
	a.setValue(k, n+delta)
}

// typedKeys são os campos com um valor por aplicar, numa ordem fixa. O nível vem
// antes da EXP, que ele reescreve.
func (d *openSave) typedKeys() []fieldKey {
	var keys []fieldKey
	for k, f := range d.fields {
		if f.text != f.base {
			keys = append(keys, k)
		}
	}
	rank := func(k fieldKey) int {
		if k.id == "level" && k.hero != "" {
			return 0
		}
		return 1
	}
	slices.SortFunc(keys, func(a, b fieldKey) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.kind, b.kind),
			compareID(a.hero, b.hero), compareID(a.id, b.id))
	})
	return keys
}

// showField leva a janela até o campo de k.
func (a *app) showField(k fieldKey) {
	if k.hero == "" {
		a.showItem(k)
		return
	}
	v := &a.doc.chars
	a.screen = charactersView
	v.hero, v.filter, v.follow, v.reveal = k.hero, "", true, k
}

// hero devolve o herói aberto; sem escolha, o primeiro do grupo.
func (d *openSave) hero() (save.Actor, bool) {
	i := slices.IndexFunc(d.actors, func(a save.Actor) bool { return a.ID == d.chars.hero })
	if i < 0 {
		i = max(0, slices.IndexFunc(d.actors, func(a save.Actor) bool { return a.InParty }))
	}
	if i >= len(d.actors) {
		return save.Actor{}, false
	}
	d.chars.hero = d.actors[i].ID
	return d.actors[i], true
}

// charRows devolve as linhas da lista, refeitas quando o filtro ou o save mudam.
func (d *openSave) charRows() []charRow {
	v := &d.chars
	if v.built && v.rev == d.rev && v.key == v.filter {
		return v.rows
	}
	if v.built && v.key != v.filter {
		v.list.ScrollTo(0, ui.Start)
	}
	v.built, v.rev, v.key = true, d.rev, v.filter
	want := fold(strings.TrimSpace(v.filter))
	// Um herói com valor digitado nunca sai da lista.
	typed := map[string]bool{}
	for _, k := range d.typedKeys() {
		typed[k.hero] = true
	}
	var in, out []charRow
	for i, a := range d.actors {
		if want != "" && !typed[a.ID] && !strings.Contains(fold(a.Name), want) && !strings.Contains(paddedID(a.ID), want) {
			continue
		}
		if a.InParty {
			in = append(in, charRow{actor: i})
		} else {
			out = append(out, charRow{actor: i})
		}
	}
	// Sem ninguém no grupo, o save não diz quem está nele.
	if len(d.party) == 0 {
		v.rows = out
		return v.rows
	}
	v.rows = nil
	for _, g := range []struct {
		title string
		rows  []charRow
	}{{"NO GRUPO", in}, {"FORA DO GRUPO", out}} {
		if len(g.rows) > 0 {
			v.rows = append(append(v.rows, charRow{title: g.title}), g.rows...)
		}
	}
	return v.rows
}

// moveHero abre o herói acima ou abaixo na lista.
func (d *openSave) moveHero(delta int) {
	rows := d.charRows()
	var shown []string
	for _, r := range rows {
		if r.title == "" {
			shown = append(shown, d.actors[r.actor].ID)
		}
	}
	if len(shown) == 0 {
		return
	}
	i := slices.Index(shown, d.chars.hero)
	if i < 0 {
		i = 0
	} else {
		i = max(0, min(i+delta, len(shown)-1))
	}
	d.chars.hero, d.chars.follow = shown[i], true
}

package native

import (
	"cmp"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

type searchGroup int

// A ordem aqui desempata os grupos cujo melhor resultado vale o mesmo.
const (
	foundActions searchGroup = iota
	foundHeroes
	foundItems
	foundWeapons
	foundArmors
	foundSwitches
	foundVariables
	foundNodes
	foundRecents
	foundGames
	searchGroups
)

var groupTitles = [searchGroups]string{
	"AÇÕES", "HERÓIS", "ITENS", "ARMAS", "ARMADURAS", "SWITCHES", "VARIÁVEIS", "DADOS", "RECENTES", "JOGOS",
}

var groupIcons = [searchGroups]*ui.SVG{
	iconBolt, iconUsers, iconPackage, iconSword, iconShield, iconToggle, iconTrend, iconBraces, iconFile, iconGamepad,
}

const (
	groupCap   = 5
	actionsCap = 12 // sem nada digitado, as ações são o menu inteiro
)

type searchEntry struct {
	group         searchGroup
	title, detail string
	name, hay     string // prontos para comparar: o nome, e o nome com o ID
	id            string // sem os zeros da frente
	typedOnly     bool   // fora da lista de quando nada foi digitado
	run           func()
}

func entry(group searchGroup, title, detail, id string, run func()) searchEntry {
	e := searchEntry{group: group, title: title, detail: detail, name: quickFold(title), run: run}
	e.hay = e.name
	if id != "" {
		e.id, e.hay = trimZeros(id), e.name+" "+quickFold(paddedID(id))
	}
	return e
}

var foldedRunes = map[rune]string{}

// quickFold é o fold letra a letra, lembrando cada uma: normalizar quinze mil
// nomes ao abrir a paleta atrasaria o quadro. Só a thread da janela o chama.
func quickFold(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		if r < utf8.RuneSelf {
			out.WriteRune(unicode.ToLower(r))
			continue
		}
		f, ok := foldedRunes[r]
		if !ok {
			f = fold(string(r))
			foldedRunes[r] = f
		}
		out.WriteString(f)
	}
	return out.String()
}

func trimZeros(s string) string {
	if t := strings.TrimLeft(s, "0"); t != "" || s == "" {
		return t
	}
	return "0"
}

func isNumber(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

func startsWord(hay, word string) bool {
	for from := 0; ; {
		i := strings.Index(hay[from:], word)
		if i < 0 {
			return false
		}
		from += i
		r, _ := utf8.DecodeLastRuneInString(hay[:from])
		if from == 0 || !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return true
		}
		from++
	}
}

const (
	exactMatch = iota
	prefixMatch
	wordMatch
	insideMatch
	matchRanks
	noMatch = matchRanks
)

// match diz o quanto e combina com query, já passada por fold e partida em words.
func (e *searchEntry) match(query string, words []string) int {
	isID := func(w string) bool { return e.id != "" && isNumber(w) && trimZeros(w) == e.id }
	starts := true
	for _, w := range words {
		if !strings.Contains(e.hay, w) && !isID(w) {
			return noMatch
		}
		starts = starts && (startsWord(e.hay, w) || isID(w))
	}
	switch {
	case e.name == query || isID(query):
		return exactMatch
	case strings.HasPrefix(e.name, query):
		return prefixMatch
	case starts:
		return wordMatch
	}
	return insideMatch
}

type foundGroup struct {
	group   searchGroup
	entries []*searchEntry
	more    int // os que passaram do limite
}

// find separa em grupos o que combina com query, o melhor primeiro.
func find(query string, lists ...[]searchEntry) []foundGroup {
	query = strings.Join(strings.Fields(quickFold(query)), " ")
	words := strings.Fields(query)
	var found [searchGroups][matchRanks][]*searchEntry
	var total [searchGroups]int
	for _, list := range lists {
		for i := range list {
			e := &list[i]
			if query == "" && e.typedOnly {
				continue
			}
			rank := e.match(query, words)
			if rank == noMatch {
				continue
			}
			total[e.group]++
			if len(found[e.group][rank]) < actionsCap {
				found[e.group][rank] = append(found[e.group][rank], e)
			}
		}
	}
	type ranked struct {
		foundGroup
		best int
	}
	var groups []ranked
	for g := range searchGroups {
		limit := groupCap
		if query == "" && g == foundActions {
			limit = actionsCap
		}
		r := ranked{foundGroup: foundGroup{group: g}, best: noMatch}
		for rank, entries := range found[g] {
			if len(entries) > 0 {
				r.best = min(r.best, rank)
				r.entries = append(r.entries, entries[:min(len(entries), limit-len(r.entries))]...)
			}
		}
		if len(r.entries) > 0 {
			r.more = total[g] - len(r.entries)
			groups = append(groups, r)
		}
	}
	if query != "" {
		slices.SortStableFunc(groups, func(a, b ranked) int { return cmp.Compare(a.best, b.best) })
	}
	out := make([]foundGroup, len(groups))
	for i, g := range groups {
		out[i] = g.foundGroup
	}
	return out
}

// saveIndex é o que se procura dentro do save aberto, refeito só quando ele muda.
func (a *app) saveIndex() []searchEntry {
	d := a.doc
	if d == nil {
		return nil
	}
	var out []searchEntry
	for _, hero := range d.actors {
		id := hero.ID
		out = append(out, entry(foundHeroes, hero.Name, "Herói "+paddedID(id), id, func() {
			d.chars.hero, d.chars.filter, d.chars.follow = id, "", true
			a.screen = charactersView
		}))
	}
	for _, kind := range d.kinds() {
		group := map[gamedb.Kind]searchGroup{gamedb.Items: foundItems, gamedb.Weapons: foundWeapons, gamedb.Armors: foundArmors}[kind]
		for _, it := range d.f.Inventory(kind, true) {
			id := it.ID
			_, stored := d.owned[kind][id]
			detail := "não possui"
			if n := d.owned[kind][id]; n > 0 {
				detail = "×" + number(n)
			}
			name := cmp.Or(library.Printable(it.Name), kind.Label()+" "+paddedID(id))
			out = append(out, entry(group, name, paddedID(id)+" · "+detail, id, func() {
				// Sem completar com o banco, o item que o save não tem não tem linha.
				d.inv.all = d.inv.all || !stored
				a.showItem(itemKey(kind, id))
			}))
		}
	}
	if d.has(save.SectionSwitches) {
		for _, s := range d.switchList() {
			id, state := s.ID, "desligado"
			if s.Value {
				state = "ligado"
			}
			text := strconv.Itoa(id)
			name := cmp.Or(library.Printable(s.Name), "Switch "+paddedID(text))
			out = append(out, entry(foundSwitches, name, paddedID(text)+" · "+state, text, func() { a.showSwitch(id) }))
		}
	}
	if d.has(save.SectionVariables) {
		for _, v := range d.variableList() {
			id := v.ID
			text := strconv.Itoa(id)
			name := cmp.Or(library.Printable(v.Name), "Variável "+paddedID(text))
			detail := paddedID(text) + " · " + cmp.Or(short(library.Printable(v.Value), 24), "vazio")
			out = append(out, entry(foundVariables, name, detail, text, func() { a.showVariable(id) }))
		}
	}
	return out
}

func short(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return string([]rune(s)[:most]) + "…"
}

// nodeEntry acha o nó de um caminho com pontos, escrito exatamente como é. Só
// abre os níveis do caminho: procurar na árvore toda travaria um save grande.
func (a *app) nodeEntry(query string) []searchEntry {
	d := a.doc
	if d == nil || !d.hasTree() {
		return nil
	}
	path := strings.Split(strings.TrimSpace(query), ".")
	if len(path) < 2 || slices.Contains(path, "") {
		return nil
	}
	tree := d.f.Doc.(save.Tree)
	var node save.Node
	for i, key := range path {
		children, err := tree.Children(path[:i])
		at := slices.IndexFunc(children, func(n save.Node) bool { return n.Key == key })
		if err != nil || at < 0 {
			return nil
		}
		node = children[at]
	}
	detail := short(library.Printable(node.Value), 24)
	if node.Kind == "object" || node.Kind == "array" {
		detail = number(node.Children) + plural(node.Children, " item", " itens")
	}
	e := entry(foundNodes, library.Printable(strings.Join(path, ".")), detail, "", func() { a.showNode(path) })
	e.name = quickFold(strings.TrimSpace(query))
	e.hay = e.name
	return []searchEntry{e}
}

func (a *app) clearRecent() {
	if err := a.lib.ClearRecent(); err != nil {
		a.notice = "Não consegui limpar os recentes: " + library.Printable(err.Error())
		return
	}
	a.notice = "Lista de recentes limpa. Os saves continuam onde estão."
}

// actionEntries são as telas e as ações que valem agora, e os saves e jogos já
// abertos.
func (a *app) actionEntries(c *ui.Context) []searchEntry {
	var out []searchEntry
	add := func(title, detail string, run func()) {
		out = append(out, entry(foundActions, title, detail, "", run))
	}
	d := a.doc
	if a.editing() {
		if d.unsaved() {
			add("Salvar", "Ctrl S", func() { a.saveDoc() })
		}
		add("Salvar como…", "Ctrl Shift S", a.saveAs)
		if d.f.CanUndo() {
			add("Desfazer", "Ctrl Z", a.undo)
		}
		if d.f.CanRedo() {
			add("Refazer", "Ctrl Y", a.redo)
		}
		add("Exportar JSON…", "", a.export)
	}
	show := func(title, keys string, s screen, ok bool) {
		if ok && a.screen != s {
			add(title, cmp.Or(keys, "Tela"), func() { a.screen = s })
		}
	}
	if d != nil {
		show("Visão geral", "Ctrl 1", saveView, true)
		show("Personagens", "Ctrl 2", charactersView, d.has(save.SectionParty))
		show("Inventário", "Ctrl 3", inventoryView, d.hasInventory())
		show("Switches & variáveis", "Ctrl 4", switchesView, d.hasSwitches())
		show("Árvore de dados", "Ctrl 5", treeView, d.hasTree())
	}
	show("Resumo do jogo", "", gameView, a.info != nil)
	show("Saves do jogo", "", slotsView, a.info != nil && len(a.slots) > 0)
	if a.screen != startView && a.screen != libraryView {
		add("Biblioteca", "Ctrl 0", a.home)
	}
	add("Escolher pasta do jogo…", "", func() { a.pick(pickFolder) })
	add("Escolher arquivo…", "Ctrl O", func() { a.pick(a.fileDialog) })
	if len(a.lib.Recent) > 0 {
		add("Limpar recentes", "", a.clearRecent)
		out[len(out)-1].typedOnly = true
	}

	current := a.settings.current(c.Theme().Dark).id
	theme := func(title, id string) {
		add(title, "Aparência", func() { a.setTheme(id) })
		out[len(out)-1].typedOnly = true
	}
	for _, t := range themes {
		if t.id != current || a.settings.Theme == followSystem {
			theme("Tema: "+t.name, t.id)
		}
	}
	if a.settings.Theme != followSystem {
		theme("Tema: seguir o sistema", followSystem)
	}

	home, _ := os.UserHomeDir()
	for _, r := range a.lib.Recent {
		if d != nil && r.Path == d.f.Path {
			continue
		}
		out = append(out, entry(foundRecents, library.Printable(r.Filename), library.Printable(r.Title), "", func() { a.open(r.Path) }))
	}
	games := slices.SortedFunc(maps.Values(a.lib.Games), func(x, y library.Game) int {
		return cmp.Or(cmp.Compare(y.LastOpened, x.LastOpened), cmp.Compare(x.Path, y.Path))
	})
	for _, g := range games {
		e := entry(foundGames, library.Printable(g.Title), library.Printable(tilde(g.Path, home)), "", func() { a.open(g.Path) })
		e.typedOnly = true
		out = append(out, e)
	}
	return out
}

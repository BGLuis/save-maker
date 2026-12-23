package native

import (
	"github.com/egoist/mygo/ui"
)

type searchState struct {
	open     bool
	query    string
	selected int

	actions []searchEntry // as de quando a paleta abriu
	data    []searchEntry
	doc     *openSave // de quem é data, e em qual edição
	rev     int

	built  string // o texto com que groups foi feita
	groups []foundGroup
	stale  bool // groups precisa ser refeita

	x, y   float32 // o ponteiro no quadro anterior
	seen   bool
	follow bool // trazer o selecionado para a vista
}

func (a *app) openSearch(c *ui.Context) {
	s := &a.search
	a.menu = false
	*s = searchState{open: true, stale: true, actions: a.actionEntries(c), data: s.data, doc: s.doc, rev: s.rev}
}

// results refaz a lista quando o texto ou o save mudam.
func (a *app) results() []foundGroup {
	s := &a.search
	rev := 0
	if a.doc != nil {
		rev = a.doc.rev
	}
	if a.doc != s.doc || rev != s.rev {
		s.doc, s.rev, s.data, s.stale = a.doc, rev, nil, true
	}
	if a.doc != nil && s.data == nil {
		s.data = a.saveIndex()
	}
	if s.stale || s.built != s.query {
		s.built, s.stale, s.selected, s.follow = s.query, false, 0, true
		s.groups = find(s.query, s.actions, s.data, a.nodeEntry(s.query))
	}
	return s.groups
}

func (a *app) choose(e *searchEntry) {
	a.search.open = false
	// Quem chega pela busca não vê a marca da navegação deslizar.
	a.byKey = true
	e.run()
}

// searchPalette é a busca por cima da janela. Enquanto ela está aberta, os
// atalhos da janela esperam.
func (a *app) searchPalette(c *ui.Context, p palette) {
	s := &a.search
	width, height := c.Size()
	ui.DialogBase(c, &s.open, func(back, panel ui.Element) {
		top := max(height/10, 24)
		back.Justify(ui.Start).Padding(top, 24, 24, 24).Background(p.app.Alpha(0.72))
		// A janela aceita arquivos também com a busca na frente.
		if files := back.DroppedFiles(); len(files) > 0 {
			s.open = false
			a.open(files[0])
		}
		panel.Label("Busca").Width(min(width-48, 640)).MaxHeight(height-top-24).Radius(12).Background(p.surface).
			Border(1, p.borderStrong).Shadow(0, 12, 30, 0, ui.RGBA(0, 0, 0, 0.35)).AlignItems(ui.Stretch).
			Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Scale: 0.96}})

		if c.Shortcut(ui.Cmd, ui.KeyK) {
			s.open = false
		}
		x, y, _ := panel.PointerPosition()
		moved := s.seen && (x != s.x || y != s.y)
		s.x, s.y, s.seen = x, y, true

		var enter bool
		ui.Row(c).Height(52).Shrink(0).Padding(0, 16).Gap(10).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			ui.Icon(c, iconSearch).FontSize(16).TextColor(p.muted)
			hint := "Buscar ações e saves recentes…"
			if a.doc != nil {
				hint = "Buscar heróis, itens, switches, ações…"
			}
			enter = ui.TextInputBase(c, &s.query).Label("Buscar").Placeholder(hint).Grow(1).Shrink(1).Submitted()
		})

		groups := a.results()
		var flat []*searchEntry
		for _, g := range groups {
			flat = append(flat, g.entries...)
		}
		if n := len(flat); n > 0 {
			step := 0
			if panel.Shortcut(0, ui.KeyDown) {
				step = 1
			}
			if panel.Shortcut(0, ui.KeyUp) {
				step = n - 1
			}
			if step != 0 {
				s.selected, s.follow = (s.selected+step)%n, true
			}
			s.selected = min(s.selected, n-1)
		}

		chosen := -1
		ui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Shrink(0).Padding(8).AlignItems(ui.Stretch).Children(func() {
				if len(flat) == 0 {
					ui.Column(c).Padding(24).Center().Children(func() {
						ui.Text(c, "Nada encontrado.").TextColor(p.secondary)
					})
					return
				}
				i := 0
				for _, g := range groups {
					ui.Row(c.Key(groupTitles[g.group])).Height(28).Shrink(0).Padding(6, 10, 0, 10).Gap(8).Children(func() {
						ui.Text(c, groupTitles[g.group]).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted).Grow(1)
						if g.more > 0 {
							ui.Text(c, "mais "+number(g.more)).FontSize(11).TextColor(p.muted)
						}
					})
					for _, e := range g.entries {
						if a.searchRow(c.Key(i), p, e, i, moved) {
							chosen = i
						}
						i++
					}
				}
			})
		})
		s.follow = false
		ui.Row(c).Height(32).Shrink(0).Padding(0, 16).Gap(16).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
			for _, hint := range []string{"↑↓ escolher", "Enter abrir", "Esc fechar"} {
				ui.Text(c, hint).Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
			}
		})
		if enter && chosen < 0 && len(flat) > 0 {
			chosen = s.selected
		}
		if chosen >= 0 && s.open {
			a.choose(flat[chosen])
		}
	})
}

// searchRow é um resultado; devolve true quando é clicado.
func (a *app) searchRow(c *ui.Context, p palette, e *searchEntry, i int, moved bool) bool {
	s := &a.search
	row := ui.ButtonBase(c).Label("Resultado: "+e.title).Cursor(ui.CursorPointer).Height(36).Shrink(0).
		Padding(0, 10).Gap(10).Radius(8).Justify(ui.Start)
	// A lista que rola sob um ponteiro parado não rouba a escolha do teclado.
	if moved && row.Hovered() || row.FocusVisible() {
		s.selected = i
	}
	current := s.selected == i
	if current {
		row.Background(p.hover)
		if s.follow {
			row.ScrollIntoView()
		}
	}
	row.Checked(current).Children(func() {
		icon := p.muted
		if current {
			icon = p.goldText
		}
		ui.Icon(c, groupIcons[e.group]).FontSize(16).TextColor(icon)
		ui.Text(c, e.title).FontWeight(500).SingleLine().Shrink(1).Grow(1)
		ui.Text(c, e.detail).Font(mono).FontSize(11).TextColor(p.muted).SingleLine().Shrink(2)
	})
	return row.Clicked()
}

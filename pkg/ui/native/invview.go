package native

import (
	"slices"
	"strconv"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

const (
	checkColumn = 40
	idColumn    = 72
	qtyColumn   = 132
	rowHeight   = 48
	footHeight  = 48
)

func (a *app) inventory(c *ui.Context, p palette) {
	d := a.doc
	if !d.hasInventory() {
		return
	}
	v := &d.inv
	ui.Column(c).Grow(1).Basis(0).Padding(24, 28).Gap(16).AlignItems(ui.Stretch).Children(func() {
		a.invToolbar(c, p)
		rows := d.rows()
		if v.reveal != "" {
			if i := slices.IndexFunc(rows, func(r invRow) bool { return r.id == v.reveal }); i >= 0 {
				v.list.ScrollTo(i, ui.Center)
			}
			v.reveal = ""
		}
		a.invTable(c, p, rows)
	})
}

func (a *app) invToolbar(c *ui.Context, p palette) {
	d := a.doc
	v := &d.inv
	kinds := d.kinds()
	kind := d.kind()
	ui.Row(c).Shrink(0).Gap(12).Children(func() {
		seg := ui.SegmentedBase(c, &v.tab, len(kinds))
		seg.Track.Height(36).Padding(3).Gap(2).Radius(8).Background(p.surface).Border(1, p.border).Label("Categoria")
		seg.Track.Children(func() {
			for i, k := range kinds {
				name := kindNames[k]
				s := seg.Segment(i).Height(28).Padding(0, 12).Gap(6).Radius(6).Cursor(ui.CursorPointer).Label(name)
				fg := p.secondary
				if i == v.tab {
					fg = p.text
					slide := !c.Preferences().ReduceMotion
					s.Draw(func(pt *ui.Painter, r ui.Rect) { v.mark.paint(pt, r, name, p.hover, 6, slide) })
				}
				s.Children(func() {
					ui.Text(c, name).FontSize(13).FontWeight(500).TextColor(fg)
					ui.Text(c, number(d.possessed(k))).Font(mono).FontSize(11).TextColor(p.muted)
				})
			}
		})
		// O filtro ocupa a sobra, até 260: assim encolhe antes de os botões saírem.
		slot := ui.Row(c).Grow(1).Shrink(1).MinWidth(0)
		slot.Children(func() { a.invFilter(c, p) })
		a.invActions(c, p, kind)
	})
}

func (a *app) invFilter(c *ui.Context, p palette) {
	v := &a.doc.inv
	ui.Row(c).Grow(1).MaxWidth(260).Height(36).Padding(0, 12).Gap(8).Radius(8).Background(p.raised).Border(1, p.border).Children(func() {
		ui.Icon(c, iconSearch).FontSize(16).TextColor(p.muted)
		ui.TextInputBase(c, &v.filter).Label("Filtro").Placeholder(filterHint(c)).Grow(1).Shrink(1)
	})
}

func filterHint(c *ui.Context) string {
	if width, _ := c.Size(); width < 1200 {
		return "Nome ou ID…"
	}
	return "Filtrar por nome ou ID…"
}

// invActions são os botões da barra; sem largura, o rótulo deles só existe para
// leitores de tela.
func (a *app) invActions(c *ui.Context, p palette, kind gamedb.Kind) {
	d := a.doc
	v := &d.inv
	width, _ := c.Size()
	tool := func(label string, icon *ui.SVG, bg, border, mark ui.Color) ui.Element {
		b := button(c.Key(label), label, bg, p.hover).Height(36).Shrink(0).Padding(0, 12).Gap(8).Radius(8).Border(1, border)
		b.Children(func() {
			ui.Icon(c, icon).FontSize(16).TextColor(mark)
			if width >= compactBelow {
				ui.Text(c, label).FontWeight(500).SingleLine()
			}
		})
		return b
	}
	if d.catalog[kind] > 0 {
		bg, border, icon := p.raised, p.borderStrong, iconGift
		if v.all {
			bg, border, icon = over(p.raised, p.goldSubtle), p.goldText, iconCheck
		}
		if tool("Completar com BD", icon, bg, border, p.success).Checked(v.all).Clicked() {
			v.all = !v.all
		}
	}
	if maxItemID(d.engine) > 0 {
		b := tool("Adicionar item", iconPlus, p.raised, p.borderStrong, p.text)
		if b.Clicked() {
			v.adding, v.addID, v.addAmount, v.panelErr = !v.adding, "", "1", ""
		}
		a.addPanel(c, p, b)
	}
}

// panelStyle dá aos painéis o mesmo aspecto do menu de temas.
func panelStyle(panel ui.Element, p palette) {
	panel.Width(280).Margin(8, 0).Padding(16).Gap(10).Radius(12).Background(p.raised).Border(1, p.borderStrong).
		Shadow(0, 12, 30, 0, ui.RGBA(0, 0, 0, 0.35)).
		Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.94}})
}

// panelInput é um campo rotulado dos painéis; devolve true com Enter.
func panelInput(c *ui.Context, p palette, label string, value *string, first bool) bool {
	submitted := false
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(p.secondary)
		ui.Row(c).Height(32).Padding(0, 10).Radius(6).Background(p.app).Border(1, p.borderStrong).Children(func() {
			in := ui.TextInputBase(c, value).Label("Campo " + label).Grow(1).Shrink(1).Font(mono).FontSize(13)
			if first {
				in.AutoFocus()
			}
			submitted = in.Submitted()
		})
	})
	return submitted
}

func panelError(c *ui.Context, p palette, message string) {
	if message != "" {
		ui.Text(c, message).FontSize(12).TextColor(p.danger)
	}
}

func (a *app) addPanel(c *ui.Context, p palette, anchor ui.Element) {
	d := a.doc
	v := &d.inv
	ui.PopoverBase(c, anchor, &v.adding, func(panel ui.Element) {
		panelStyle(panel, p)
		kind := d.kind()
		submit := panelInput(c, p, "ID do item", &v.addID, true)
		if panelInput(c, p, "Quantidade", &v.addAmount, false) {
			submit = true
		}
		if id, err := strconv.Atoi(v.addID); err == nil && id > 0 {
			name := library.Printable(d.f.DB.ItemName(kind, id))
			if name == "" {
				name = "Sem nome no banco do jogo"
			}
			ui.Text(c, name).FontSize(13).FontWeight(500)
			if n := d.owned[kind][strconv.Itoa(id)]; n > 0 {
				ui.Text(c, "O save já tem "+number(n)+": a quantidade será trocada.").FontSize(12).TextColor(p.goldText)
			}
		}
		panelError(c, p, v.panelErr)
		if outlineButton(c, p, "Adicionar", nil).Clicked() || submit {
			a.addItem(c)
		}
	})
}

func (a *app) invTable(c *ui.Context, p palette, rows []invRow) {
	d := a.doc
	v := &d.inv
	kind := d.kind()
	width, _ := c.Size()
	// desc é a largura da coluna da descrição; zero a esconde.
	desc := float32(0)
	switch {
	case len(d.descriptions[kind]) == 0 || width < sideBySide:
	case width < 1360:
		desc = 240
	default:
		desc = 360
	}
	selected := d.selection()
	ui.Column(c).Grow(1).Basis(0).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Height(40).Shrink(0).Radius(11, 11, 0, 0).Background(p.raised).Children(func() {
			all := len(rows) > 0 && len(selected) == len(rows)
			if a.checkbox(c.Key("all"), p, "Selecionar tudo", all) {
				clear(v.selected)
				if !all {
					for _, r := range rows {
						v.selected[r.id] = true
					}
				}
			}
			a.columnHead(c, p, "ID", byID).Width(idColumn)
			a.columnHead(c, p, "NOME", byName).Grow(1).Basis(0)
			if desc > 0 {
				ui.Row(c).Width(desc).Padding(0, 8).Children(func() {
					ui.Text(c, "DESCRIÇÃO").FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted)
				})
			}
			a.columnHead(c, p, "QUANTIDADE", byQuantity).Width(qtyColumn).Radius(0, 11, 0, 0)
		})
		if len(rows) == 0 {
			a.emptyTable(c, p, kind)
		} else {
			v.list.Key = func(i int) any { return string(v.key.kind) + "/" + rows[i].id }
			v.list.KeepOffset = true
			ui.List(c, &v.list, len(rows), func(i int) { a.itemRow(c, p, rows[i], desc) }).Grow(1).Basis(0)
		}
		a.invFooter(c, p, len(rows), selected)
	})
}

func (a *app) emptyTable(c *ui.Context, p palette, kind gamedb.Kind) {
	d := a.doc
	ui.Column(c).Grow(1).Basis(0).Center().Padding(16).Gap(6).Children(func() {
		title, hint := "O save não tem nada em "+kindNames[kind]+".", ""
		switch {
		case d.inv.total > 0:
			title, hint = "Nada bate com o filtro.", "Procure por parte do nome ou pelo número do ID."
		case d.catalog[kind] > 0:
			hint = "Use “Completar com BD” para ver o que o jogo tem."
		case maxItemID(d.engine) > 0:
			hint = "Use “Adicionar item” com o ID."
		}
		ui.Text(c, title).FontWeight(500).TextAlign(ui.Center)
		ui.Text(c, hint).FontSize(12).TextColor(p.muted).TextAlign(ui.Center)
	})
}

// checkbox é a caixa de seleção de uma linha; devolve true quando é clicada.
func (a *app) checkbox(c *ui.Context, p palette, label string, on bool) bool {
	value := on
	box := ui.CheckboxBase(c, &value).Label(label).Width(checkColumn).Height(rowHeight - 8).Justify(ui.Center).Cursor(ui.CursorPointer)
	box.Children(func() {
		square := ui.Row(c).Size(16, 16).Radius(4).Center()
		if on {
			square.Background(p.gold).Children(func() { ui.Icon(c, iconCheck).FontSize(12).TextColor(p.onGold) })
		} else {
			square.Border(1, p.borderStrong)
		}
	})
	return box.Changed()
}

func (a *app) columnHead(c *ui.Context, p palette, label string, column sortColumn) ui.Element {
	v := &a.doc.inv
	b := button(c.Key(label), "Ordenar por "+label, p.raised, p.hover).Height(40).Padding(0, 8).Gap(4).Justify(ui.Start)
	b.Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted)
		if v.column == column {
			arrow := iconChevron
			if v.desc {
				arrow = iconUp
			}
			ui.Icon(c, arrow).FontSize(14).TextColor(p.goldText)
		}
	})
	if b.Clicked() {
		v.column, v.desc = column, v.column == column && !v.desc
	}
	return b
}

// badge é um selo de linha que entra e sai como o das alterações não salvas.
func badge(e ui.Element) {
	e.Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Scale: 0.8}, Exit: &ui.Motion{Scale: 0.8}})
}

func (a *app) itemRow(c *ui.Context, p palette, r invRow, desc float32) {
	d := a.doc
	v := &d.inv
	kind := v.key.kind
	k := itemKey{kind, r.id}
	n := d.owned[kind][r.id]
	f := d.field(k)
	on := v.selected[r.id]
	row := ui.Row(c).Height(rowHeight).BorderWidth(0, 0, 1, 0).BorderColor(p.border)
	if on {
		row.Background(over(p.surface, p.goldSubtle))
	}
	row.Children(func() {
		if a.checkbox(c, p, "Selecionar "+r.name, on) {
			if on {
				delete(v.selected, r.id)
			} else {
				v.selected[r.id] = true
			}
		}
		ui.Row(c).Width(idColumn).Padding(0, 8).Children(func() {
			ui.Text(c, paddedID(r.id)).Font(mono).FontSize(13).TextColor(p.muted).SingleLine()
		})
		ui.Row(c).Grow(1).Basis(0).Padding(0, 8).Gap(10).Children(func() {
			color := p.text
			if n == 0 {
				color = p.secondary
			}
			ui.Text(c, r.name).FontWeight(500).TextColor(color).SingleLine().Shrink(1)
			if f.problem != "" {
				ui.Text(c, f.problem).FontSize(12).TextColor(p.danger).SingleLine().Shrink(4).Tooltip(f.problem)
				return
			}
			if was := d.opened[kind][r.id]; was != n {
				badge(pill(c.Key("changed"), "alterado · era "+number(was), ui.Transparent, p.goldText))
			}
			if n == 0 {
				missing := ui.Row(c.Key("missing")).Height(22).Shrink(0).Padding(0, 8).Radius(11).Background(p.hover)
				missing.Children(func() { ui.Text(c, "não possui").FontSize(12).TextColor(p.secondary).SingleLine() })
				badge(missing)
			}
		})
		if desc > 0 {
			ui.Row(c).Width(desc).Padding(0, 8).Children(func() {
				ui.Text(c, d.descriptions[kind][r.id]).FontSize(12).TextColor(p.secondary).SingleLine().Shrink(1)
			})
		}
		ui.Row(c).Width(qtyColumn).Padding(0, 8).Children(func() { a.stepper(c, p, k, f, r.name) })
	})
}

func (a *app) stepper(c *ui.Context, p palette, k itemKey, f *field, name string) {
	d := a.doc
	push := float32(0)
	if f.bumped {
		f.bumped, f.bumpedAt = false, c.Now()
	}
	if age := c.Now().Sub(f.bumpedAt); !f.bumpedAt.IsZero() && age < bumpHold {
		push = -4
		c.After(bumpHold - age)
	}
	border := p.borderStrong
	switch {
	case f.problem != "":
		border = p.danger
	case f.text != f.base:
		border = p.goldText
	}
	arrow := func(label string, icon *ui.SVG, delta int, on bool) ui.Element {
		b := button(c.Key(label), label, p.raised, p.hover).Width(28).Height(26).Disabled(!on)
		b.Children(func() {
			fg := p.text
			if !on {
				fg = p.muted
			}
			ui.Icon(c, icon).FontSize(14).TextColor(fg)
		})
		if b.Clicked() {
			a.step(k, delta)
		}
		return b
	}
	ui.Row(c).Width(102).Height(28).Shrink(0).Radius(6).Background(p.raised).Border(1, border).Children(func() {
		arrow("Menos "+name, iconMinus, -1, d.owned[k.kind][k.id] > 0 || f.text != f.base).Radius(5, 0, 0, 5)
		ui.Box(c.Key("amount")).Width(44).Height(26).Shrink(0).AnimatePose(ui.Pose{Y: push}, bite).Children(func() {
			// A chave nova a cada edição tira o foco e o histórico de digitação do
			// campo, para Ctrl+Z voltar a valer para o save.
			in := ui.TextInputBase(c.Key(d.rev), &f.text).Label("Quantidade de " + name).Absolute().Left(0).Top(4).Width(44).
				Font(mono).FontSize(13).TextAlign(ui.Center)
			if in.Changed() {
				f.problem = ""
			}
			if in.Submitted() {
				if n, err := parseAmount(f.text, itemLimit(d.engine)); err != nil {
					f.problem = err.Error()
				} else {
					a.setItem(k, n)
				}
			}
			// Sem edição, o número é um texto por cima do campo, que rola ao mudar.
			typing := in.Focused() || f.text != f.base
			shown := float32(1)
			if typing {
				shown = 0
			} else {
				in.TextColor(ui.Transparent)
			}
			n, _ := strconv.Atoi(f.base)
			ui.Row(c.Key("shown")).Absolute().Left(0).Top(0).Width(44).Height(26).Center().PassThrough().Opacity(shown).Children(func() {
				ui.Text(c, number(n)).Font(mono).FontSize(13).SingleLine().PassThrough().
					ContentTransition(ui.ContentTransition{Numeric: true, Down: f.down})
			})
		})
		arrow("Mais "+name, iconPlus, 1, true).Radius(0, 5, 5, 0)
	})
}

func (a *app) invFooter(c *ui.Context, p palette, shown int, selected []string) {
	d := a.doc
	v := &d.inv
	ui.Row(c).Height(footHeight).Shrink(0).Padding(0, 16).Gap(8).Radius(0, 0, 11, 11).Background(p.raised).
		BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
		count := len(selected)
		width, _ := c.Size()
		summary := ui.Row(c).Grow(1).Shrink(1).Gap(8)
		showing := "· mostrando "
		// Sem largura, as duas contagens ficam uma sobre a outra.
		if width < compactBelow {
			summary.Column().Gap(0)
			showing = "mostrando "
		}
		summary.Children(func() {
			ui.Text(c, number(count)+plural(count, " selecionado", " selecionados")).FontWeight(500).SingleLine()
			ui.Text(c, showing+number(shown)+" de "+number(v.total)+plural(v.total, " item", " itens")).
				FontSize(12).TextColor(p.muted).SingleLine()
		})
		if count == 0 {
			v.bulk = false
			return
		}
		// text é o que se vê; label, o nome para leitores de tela.
		ask := "Definir quantidade…"
		if width < compactBelow {
			ask = "Quantidade…"
		}
		action := func(label, text string, icon *ui.SVG, bg, fg ui.Color) ui.Element {
			b := button(c.Key(label), label, bg, over(bg, p.text.Alpha(0.08))).Height(28).Shrink(0).Padding(0, 10).Gap(6).
				Radius(6).Border(1, p.borderStrong).TextColor(fg)
			b.Children(func() {
				if icon != nil {
					mark := ui.Icon(c, icon).FontSize(14)
					if icon == iconStar {
						mark.TextColor(p.goldText)
					}
				}
				ui.Text(c, text).FontSize(12).FontWeight(500).SingleLine()
			})
			return b
		}
		if action("Definir ×99", "Definir ×99", iconStar, p.raised, p.text).Clicked() {
			a.setSelected(c, 99, "Definido ×99")
		}
		custom := action("Definir quantidade…", ask, nil, p.raised, p.text)
		if custom.Clicked() {
			v.bulk, v.bulkAmount, v.panelErr = !v.bulk, "", ""
		}
		ui.PopoverBase(c, custom, &v.bulk, func(panel ui.Element) {
			panelStyle(panel, p)
			submit := panelInput(c, p, "Nova quantidade", &v.bulkAmount, true)
			panelError(c, p, v.panelErr)
			if outlineButton(c, p, "Aplicar", nil).Clicked() || submit {
				if n, err := parseAmount(v.bulkAmount, itemLimit(d.engine)); err != nil {
					v.panelErr = err.Error()
				} else {
					v.bulk = false
					a.setSelected(c, n, "Definido ×"+number(n))
				}
			}
		})
		if action("Remover", "Remover", iconClose, over(p.raised, p.dangerSubtle), p.danger).Clicked() {
			a.setSelected(c, 0, "Removido")
		}
	})
}

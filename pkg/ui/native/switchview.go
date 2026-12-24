package native

import (
	"slices"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

const (
	switchRow      = 44
	switchIDColumn = 80
	categoryColumn = 148
	stateColumn    = 144
	valueColumn    = 208
	// oneToolbar é a largura da janela a partir da qual a barra cabe numa linha.
	oneToolbar = 1400
)

func (a *app) switches(c *ui.Context, p palette) {
	d := a.doc
	if !d.hasSwitches() {
		return
	}
	v := &d.switches
	width, _ := c.Size()
	pad, side, gap := float32(24), float32(28), float32(16)
	if width < compactBelow {
		pad, side, gap = 16, 16, 12
	}
	ui.Column(c).Grow(1).Basis(0).Padding(pad, side).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		a.switchToolbar(c, p)
		rows := d.switchRows()
		a.switchKeys(c, rows)
		if v.reveal {
			if i := slices.Index(rows, v.current); i >= 0 {
				v.list.ScrollTo(i, ui.Center)
			}
			v.reveal = false
		}
		a.switchTable(c, p, rows)
	})
}

// switchKeys move a linha atual e age nela. Um campo ou botão em foco fica antes
// com as teclas que usa.
func (a *app) switchKeys(c *ui.Context, rows []int) {
	d := a.doc
	v := &d.switches
	move := func(delta int) {
		if len(rows) == 0 {
			return
		}
		i := slices.Index(rows, v.current)
		if i < 0 {
			i, _ = v.list.Visible()
			delta = 0
		}
		i = max(0, min(i+delta, len(rows)-1))
		v.current = rows[i]
		v.list.ScrollIntoView(i)
		// Um switch que ficasse com o foco responderia pela linha errada.
		v.toList = true
	}
	if c.Shortcut(0, ui.KeyDown) {
		move(1)
	}
	if c.Shortcut(0, ui.KeyUp) {
		move(-1)
	}
	current := slices.Contains(rows, v.current)
	if v.key.section == save.SectionSwitches {
		if c.Shortcut(0, ui.KeySpace) && current {
			a.toggleSwitch(c, v.current)
		}
		return
	}
	if c.Shortcut(0, ui.KeyEnter) && current {
		if d.variableList()[v.varAt[v.current]].Fixed {
			c.Toast(d.fixedHint())
			return
		}
		v.edit = true
		v.list.ScrollIntoView(slices.Index(rows, v.current))
	}
}

func (d *openSave) fixedHint() string {
	if d.engine == "Pixel Game Maker MV" {
		return "O jogo recalcula este valor: ele só pode ser visto."
	}
	if d.hasTree() {
		return "Este valor só se edita na Árvore de dados."
	}
	return "Este valor só pode ser visto."
}

func (a *app) switchToolbar(c *ui.Context, p palette) {
	d := a.doc
	v := &d.switches
	width, _ := c.Size()
	if width >= oneToolbar {
		ui.Row(c).Shrink(0).Gap(12).Children(func() {
			a.switchTabsControl(c, p)
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Children(func() { a.switchFilter(c, p) })
			a.switchModes(c, p)
			a.switchBatch(c, p, false)
		})
		return
	}
	ui.Row(c).Shrink(0).Gap(12).Children(func() {
		a.switchTabsControl(c, p)
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Children(func() { a.switchFilter(c, p) })
	})
	ui.Row(c.Key(v.tab)).Shrink(0).Gap(12).Children(func() {
		a.switchModes(c, p)
		ui.Box(c).Grow(1)
		a.switchBatch(c, p, width < compactBelow)
	})
}

// segments é um segmentado com a contagem de cada opção.
// pointed roda num clique do ponteiro, para o teclado voltar à tabela.
func segments(c *ui.Context, p palette, label string, value *int, mark *slidingMark, names []string, counts []int, pointed *bool) {
	seg := ui.SegmentedBase(c, value, len(names))
	seg.Track.Height(36).Shrink(0).Padding(3).Gap(2).Radius(8).Background(p.surface).Border(1, p.border).Label(label)
	seg.Track.Children(func() {
		for i, name := range names {
			s := seg.Segment(i).Height(28).Padding(0, 12).Gap(6).Radius(6).Cursor(ui.CursorPointer).Label(name)
			if s.Clicked() && !s.FocusVisible() {
				*pointed = true
			}
			fg := p.secondary
			if i == *value {
				fg = p.text
				slide := !c.Preferences().ReduceMotion
				s.Draw(func(pt *ui.Painter, r ui.Rect) { mark.paint(pt, r, name, p.hover, 6, slide) })
			}
			s.Children(func() {
				ui.Text(c, name).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
				ui.Text(c, number(counts[i])).Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
			})
		}
	})
}

func (a *app) switchTabsControl(c *ui.Context, p palette) {
	d := a.doc
	v := &d.switches
	d.switchTab()
	var names []string
	var counts []int
	for _, s := range d.switchTabs() {
		if s == save.SectionSwitches {
			names, counts = append(names, "Switches"), append(counts, len(d.switchList()))
		} else {
			names, counts = append(names, "Variáveis"), append(counts, len(d.variableList()))
		}
	}
	segments(c, p, "Tipo", &v.tab, &v.tabMark, names, counts, &v.toList)
}

func (a *app) switchModes(c *ui.Context, p palette) {
	d := a.doc
	v := &d.switches
	names := []string{"Todos", "Ligados", "Com nome"}
	var total int
	var stats listStats
	if d.switchTab() == save.SectionSwitches {
		total, stats = len(d.switchList()), v.switchStats
	} else {
		names = []string{"Todas", "Diferentes de zero", "Com nome"}
		total, stats = len(d.variableList()), v.varStats
	}
	segments(c, p, "Mostrar", &v.mode[v.tab], &v.modeMark, names, []int{total, stats.active, stats.named}, &v.toList)
}

func (a *app) switchFilter(c *ui.Context, p palette) {
	v := &a.doc.switches
	ui.Row(c).Grow(1).MaxWidth(320).Height(36).Padding(0, 12).Gap(8).Radius(8).Background(p.raised).Border(1, p.border).Children(func() {
		ui.Icon(c, iconSearch).FontSize(16).TextColor(p.muted)
		hint := "Nome, ID ou categoria…"
		if width, _ := c.Size(); width < compactBelow {
			hint = "Nome ou ID…"
		}
		ui.TextInputBase(c, &v.filter).Label("Filtro").Placeholder(hint).Grow(1).Shrink(1)
	})
}

// switchBatch liga e desliga o que o filtro mostra. short tira "visíveis" do
// texto, não do nome para leitores de tela.
func (a *app) switchBatch(c *ui.Context, p palette, short bool) {
	d := a.doc
	if d.switchTab() != save.SectionSwitches {
		return
	}
	// As linhas deste quadro ainda não foram montadas quando a barra é desenhada.
	n := len(d.switchRows())
	action := func(label, text string, on bool) {
		b := button(c.Key(label), label, p.raised, p.hover).Height(36).Shrink(0).Padding(0, 12).Radius(8).
			Border(1, p.borderStrong).Disabled(n == 0)
		if !short {
			text = label
		}
		b.Children(func() {
			fg := p.text
			if n == 0 {
				fg = p.muted
			}
			ui.Text(c, text+" ("+number(n)+")").FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
		})
		if b.Clicked() {
			v := &d.switches
			v.toList = v.toList || !b.FocusVisible()
			a.setVisible(c, on)
		}
	}
	action("Ligar visíveis", "Ligar", true)
	action("Desligar visíveis", "Desligar", false)
}

// switchColumns são as larguras que dependem da janela e do save; categoria zero
// esconde a coluna.
func (a *app) switchColumns(c *ui.Context) (category, value float32) {
	d := a.doc
	v := &d.switches
	width, _ := c.Size()
	stats := v.switchStats
	value = stateColumn
	if v.key.section == save.SectionVariables {
		stats, value = v.varStats, valueColumn
		if width < compactBelow {
			value = 160
		}
	}
	if stats.categories && width >= compactBelow {
		category = categoryColumn
	}
	return category, value
}

func (a *app) switchTable(c *ui.Context, p palette, rows []int) {
	d := a.doc
	v := &d.switches
	section := v.key.section
	category, value := a.switchColumns(c)
	ui.Column(c).Grow(1).Basis(0).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Height(40).Shrink(0).Radius(11, 11, 0, 0).Background(p.raised).Children(func() {
			head := func(label string, width float32, justify ui.Align) ui.Element {
				cell := ui.Row(c).Padding(0, 16).Justify(justify)
				if width > 0 {
					cell.Width(width).Shrink(0)
				}
				cell.Children(func() {
					ui.Text(c, label).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted).SingleLine()
				})
				return cell
			}
			head("ID", switchIDColumn, ui.Start)
			if category > 0 {
				head("CATEGORIA", category, ui.Start)
			}
			head("NOME", 0, ui.Start).Grow(1).Basis(0)
			if section == save.SectionSwitches {
				head("ESTADO", value, ui.End)
			} else {
				head("VALOR", value, ui.End)
			}
		})
		total := len(v.switches)
		if section == save.SectionVariables {
			total = len(v.vars)
		}
		if len(rows) == 0 {
			// Um pedido de foco guardado o tiraria do filtro quando as linhas voltassem.
			v.toList = false
			ui.Column(c).Grow(1).Basis(0).Center().Padding(16).Gap(6).Children(func() {
				title, hint := "Nada bate com o filtro.", "Procure por parte do nome ou pelo número do ID."
				if total == 0 {
					title, hint = "O save não tem nada aqui.", ""
				}
				ui.Text(c, title).FontWeight(500).TextAlign(ui.Center)
				ui.Text(c, hint).FontSize(12).TextColor(p.muted).TextAlign(ui.Center)
			})
		} else {
			v.list.Key = func(i int) any { return string(section) + "/" + switchID(rows[i]) }
			v.list.KeepOffset = true
			ui.List(c, &v.list, len(rows), func(i int) {
				if section == save.SectionSwitches {
					a.switchLine(c, p, v.switches[v.switchAt[rows[i]]], category, value)
				} else {
					a.variableLine(c, p, v.vars[v.varAt[rows[i]]], category, value)
				}
			}).Grow(1).Basis(0)
			// A tabela só aceita o foco depois de montada.
			if v.toList && v.list.Focus(c) {
				v.toList = false
			}
		}
		a.switchFooter(c, p, rows, total)
	})
}

// switchCells desenha o que as duas abas têm em comum: id, categoria e nome.
// note aparece sob o nome.
func (a *app) switchCells(c *ui.Context, p palette, id int, name string, category float32, changed bool, note string) {
	ui.Row(c).Width(switchIDColumn).Shrink(0).Padding(0, 16).Children(func() {
		ui.Text(c, switchID(id)).Font(mono).FontSize(13).TextColor(p.muted).SingleLine()
	})
	if category > 0 {
		group, rest := splitCategory(name)
		name = rest
		ui.Row(c).Width(category).Shrink(0).Padding(0, 16).Children(func() {
			if group == "" {
				ui.Text(c, "—").TextColor(p.muted)
				return
			}
			tag := ui.Row(c).Height(22).Shrink(1).MinWidth(0).Padding(0, 8).Radius(11).Background(p.hover)
			tag.Children(func() {
				ui.Text(c, group).FontSize(12).TextColor(p.secondary).SingleLine().Shrink(1).Tooltip(group)
			})
		})
	}
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 16).Justify(ui.Center).Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			color := p.text
			if unnamed(id, name) {
				name, color = "(sem nome)", p.muted
			}
			ui.Text(c, name).FontWeight(500).TextColor(color).SingleLine().Shrink(1).Tooltip(name)
			if changed {
				badge(pill(c.Key("changed"), "alterado", p.goldSubtle, p.goldText))
			}
		})
		if note != "" {
			ui.Text(c, note).FontSize(12).TextColor(p.danger).SingleLine().Shrink(1).Tooltip(note)
		}
	})
}

// switchLineBox é a linha, destacada se é a atual; um clique a torna atual.
func (a *app) switchLineBox(c *ui.Context, p palette, id int) ui.Element {
	v := &a.doc.switches
	row := ui.Row(c).Height(switchRow).BorderWidth(0, 0, 1, 0).BorderColor(p.border)
	if row.Clicked() {
		v.current, v.toList = id, true
	}
	switch {
	case v.current == id:
		row.Background(p.hover)
	case row.Hovered():
		row.Background(p.raised)
	}
	return row
}

func (a *app) switchLine(c *ui.Context, p palette, s save.Switch, category, width float32) {
	d := a.doc
	v := &d.switches
	a.switchLineBox(c, p, s.ID).Children(func() {
		a.switchCells(c, p, s.ID, s.Name, category, s.Value != v.wasSwitches[s.ID], "")
		ui.Row(c).Width(width).Shrink(0).Padding(0, 16).Gap(10).Justify(ui.End).Children(func() {
			state, color := "Desligado", p.muted
			if s.Value {
				state, color = "Ligado", p.goldText
			}
			ui.Text(c, state).Font(mono).FontSize(12).TextColor(color).SingleLine()
			on := s.Value
			sw := ui.SwitchBase(c, &on).Label("Switch "+switchID(s.ID)+" "+s.Name).Size(36, 20).Radius(10).Cursor(ui.CursorPointer)
			target := float32(0)
			if s.Value {
				target = 1
			}
			at := min(max(sw.AnimateTo("thumb", target, snap), 0), 1)
			// A bolinha é clara nos temas claros e nos escuros.
			thumb := p.text
			if luma(p.surface) > luma(p.text) {
				thumb = p.surface
			}
			sw.Background(p.borderStrong.Mix(p.gold, at)).Children(func() {
				ui.Box(c).Absolute().Left(2+16*at).Top(2).Size(16, 16).Radius(8).Background(thumb).PassThrough()
			})
			if sw.FocusVisible() {
				v.current = s.ID
			}
			if sw.Changed() {
				v.current = s.ID
				a.toggleSwitch(c, s.ID)
			}
		})
	})
}

func (a *app) variableLine(c *ui.Context, p palette, x save.Variable, category, width float32) {
	d := a.doc
	v := &d.switches
	var f *varField
	note := ""
	if !x.Fixed {
		f = v.field(x.ID, x.Value)
		note = f.problem
	}
	a.switchLineBox(c, p, x.ID).Children(func() {
		a.switchCells(c, p, x.ID, x.Name, category, x.Value != v.wasVars[x.ID], note)
		ui.Row(c).Width(width).Shrink(0).Padding(0, 16).Justify(ui.End).Children(func() {
			if f == nil {
				ui.Text(c, x.Value).Font(mono).FontSize(13).TextColor(p.muted).SingleLine().Shrink(1).Tooltip(d.fixedHint())
				return
			}
			border := p.borderStrong
			switch {
			case f.problem != "":
				border = p.danger
			case f.text != f.base:
				border = p.goldText
			}
			box := ui.Row(c).Grow(1).Height(30).Padding(0, 8).Radius(6).Background(p.raised).Border(1, border)
			box.Children(func() {
				// A chave nova a cada edição tira o foco e o histórico de digitação do
				// campo, para Ctrl+Z voltar a valer para o save.
				in := ui.TextInputBase(c.Key(d.rev), &f.text).Label("Valor de " + switchID(x.ID) + " " + x.Name).
					Placeholder("vazio").Grow(1).Shrink(1).Font(mono).FontSize(13).TextAlign(ui.End)
				if v.edit && v.current == x.ID {
					v.edit = false
					in.Focus()
				}
				if in.Focused() {
					v.current = x.ID
				}
				if in.Changed() {
					f.problem = ""
				}
				if in.Submitted() {
					a.applyVariable(x.ID)
					if f.problem == "" {
						v.toList = true
					}
				}
			})
		})
	})
}

func (a *app) switchFooter(c *ui.Context, p palette, rows []int, total int) {
	d := a.doc
	v := &d.switches
	ui.Row(c).Height(footHeight).Shrink(0).Padding(0, 16).Gap(16).Radius(0, 0, 11, 11).Background(p.raised).
		BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
		what := plural(total, " switch", " switches")
		hint := "↑ ↓ navega   Espaço alterna"
		if v.key.section == save.SectionVariables {
			what = plural(total, " variável", " variáveis")
			hint = "↑ ↓ navega   Enter edita"
			if i, ok := v.varAt[v.current]; ok && v.vars[i].Fixed && slices.Contains(rows, v.current) {
				hint = d.fixedHint()
			}
		}
		ui.Text(c, number(len(rows))+" de "+number(total)+what).FontSize(12).TextColor(p.muted).
			SingleLine().Grow(1).Shrink(1)
		ui.Text(c, hint).Font(mono).FontSize(11).TextColor(p.muted).SingleLine().Shrink(1)
	})
}

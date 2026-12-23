package native

import (
	"cmp"
	"time"

	"github.com/egoist/mygo/ui"
)

const sidebarWidth, topbarHeight, statusHeight = 272, 64, 30

func swatch(c *ui.Context, t palette) {
	ui.Row(c).Size(28, 22).Shrink(0).Radius(5).Center().Gap(2).Background(t.app).Border(1, t.borderStrong).Children(func() {
		ui.Box(c).Size(6, 12).Radius(1).Background(t.gold)
		ui.Box(c).Size(6, 12).Radius(1).Background(t.text)
	})
}

func (a *app) themePicker(c *ui.Context, p palette, dark bool) {
	current := a.settings.current(dark)
	label := "Tema: " + current.name
	b := button(c, label, p.raised, p.hover).Height(40).Padding(0, 10).Gap(10).Radius(8).
		Border(1, p.border).Justify(ui.Start).Expanded(a.menu)
	b.Children(func() {
		swatch(c, current.palette)
		ui.Text(c, label).FontSize(13).FontWeight(500).Grow(1)
		ui.Icon(c, iconChevron).FontSize(16).TextColor(p.secondary)
	})
	if b.Clicked() {
		a.menu = !a.menu
	}
	ui.PopoverBase(c, b, &a.menu, func(panel ui.Element) {
		panel.Width(296).Margin(8, 0).Padding(8).Radius(12).Background(p.raised).Border(1, p.borderStrong).
			Shadow(0, 12, 30, 0, ui.RGBA(0, 0, 0, 0.35)).
			Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.94}})
		for i := range themes {
			t := &themes[i]
			bg := p.raised
			if t.id == current.id {
				bg = p.hover
			}
			row := button(c.Key(t.id), t.name, bg, p.hover).Height(44).Padding(0, 10).Gap(12).Radius(8).
				Justify(ui.Start).Checked(t.id == current.id)
			if t.id == current.id {
				row.AutoFocus()
			}
			row.Children(func() {
				swatch(c, t.palette)
				ui.Text(c, t.name).FontWeight(500).Grow(1)
				if t.id == current.id {
					ui.Icon(c, iconCheck).FontSize(16).TextColor(p.goldText)
				}
			})
			if row.Clicked() {
				a.setTheme(t.id)
				a.menu = false
			}
		}
		ui.Box(c).Height(1).Margin(8, 4).Background(p.borderStrong)
		follow := a.settings.Theme == followSystem
		sw := ui.SwitchBase(c.Key("follow"), &follow).Label("Seguir o sistema").Padding(8, 10).Gap(12).Radius(8).Cursor(ui.CursorPointer)
		sw.Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				ui.Text(c, "Seguir o sistema").FontWeight(500)
				ui.Text(c, "Alterna entre Mimic e Osso").FontSize(12).TextColor(p.secondary)
			})
			track, x := p.borderStrong, float32(0)
			if follow {
				track, x = p.gold, 16
			}
			t := ui.Box(c).Size(36, 20).Radius(10)
			t.Background(t.AnimateColor("on", track, ui.Animation{Duration: snap.Spring.Duration}))
			t.Children(func() {
				knob := p.text
				if follow {
					knob = p.onGold
				}
				ui.Box(c).Absolute().Left(3).Top(3).Size(14, 14).Radius(7).Background(knob).
					AnimatePose(ui.Pose{X: x}, snap)
			})
		})
		if sw.Changed() {
			if follow {
				a.setTheme(followSystem)
			} else {
				a.setTheme(current.id)
			}
		}
	})
}

func (a *app) topbar(c *ui.Context, p palette) {
	ui.Row(c).Height(topbarHeight).Shrink(0).Padding(0, 20, 0, 28).Gap(topbarGap).
		BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		title := "Abrir um jogo"
		switch a.screen {
		case gameView:
			title = a.info.Title
		case saveView:
			title = "Visão geral"
		case charactersView:
			title = "Personagens"
		case inventoryView:
			title = "Inventário"
		case switchesView:
			title = "Switches & variáveis"
		case treeView:
			title = "Árvore de dados"
		case libraryView:
			title = "Biblioteca"
		case slotsView:
			title = "Saves do jogo"
		}
		h := heading(c, title, 20).SingleLine()
		if !a.editing() {
			h.Grow(1).Shrink(1)
			return
		}
		// O que não cabe sai do resto do topo, e não do título.
		h.Shrink(0)
		a.saveButtons(c, p, title)
	})
}

// compactBelow é a largura da janela abaixo da qual os botões das telas ficam só
// com o ícone.
const compactBelow = 1100

const (
	topbarGap              = 8
	moreWidth              = 28
	searchFull, searchSlim = 232, 168 // o campo com e sem o atalho ao lado
)

// topbarFit é o que cabe no topo das telas do save.
type topbarFit struct {
	search                    float32 // largura mínima do campo; zero é só o ícone
	export, labels, pillLabel bool
}

// fitTopbar tira do topo, nesta ordem, o que não cabe: o atalho ao lado da
// busca, o campo, o botão de exportar (que continua no menu), os rótulos e o
// texto das alterações. O selo conta mesmo ausente, para que gravar ou desfazer
// não mude os botões de lugar.
func fitTopbar(c *ui.Context, title string) topbarFit {
	width, _ := c.Size()
	room := width - sidebarWidth - 28 - 20
	text := func(s, font string, size float32, weight int) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Font: font, Size: size, Weight: weight})
		return w
	}
	tool := func(label string, labels bool) float32 {
		if !labels {
			return 40
		}
		return 12 + 16 + 8 + text(label, sans, 14, 500) + 12
	}
	f := topbarFit{search: searchFull, export: true, labels: true, pillLabel: true}
	for _, drop := range []func(){
		func() { f.search = searchSlim },
		func() { f.search = 0 },
		func() { f.export = false },
		func() { f.labels = false },
		func() { f.pillLabel = false },
		nil,
	} {
		need := text(title, display, 20, 400) + cmp.Or(f.search, 40) + 8 + tool("Desfazer", f.labels) +
			tool("Refazer", f.labels) + tool("Salvar", f.labels) + moreWidth + 6*topbarGap
		if f.export {
			need += tool("Exportar JSON", f.labels) + topbarGap
		}
		if f.pillLabel {
			need += text("Alterações não salvas", sans, 12, 500) + 28 - 8
		}
		if need <= room || drop == nil {
			break
		}
		drop()
	}
	return f
}

// saveHold é quanto o botão de salvar mostra o visto.
const saveHold = 1400 * time.Millisecond

func (a *app) searchButton(c *ui.Context, p palette, width float32) {
	b := button(c.Key("search"), "Buscar no save", p.raised, p.hover).Height(36).Radius(8).Border(1, p.border).
		Padding(0, 12).Gap(8).Tooltip("Buscar no save (Ctrl K)")
	if width == 0 {
		b.Width(40).Shrink(0)
	} else {
		// Encolhe muito antes do título: a sobra é dele.
		b.Basis(300).MinWidth(width).Shrink(1000).Justify(ui.Start).Margin(0, 0, 0, 8)
	}
	b.Children(func() {
		ui.Icon(c, iconSearch).FontSize(16).TextColor(p.muted)
		if width == 0 {
			return
		}
		ui.Text(c, "Buscar no save…").TextColor(p.muted).SingleLine().Grow(1).Shrink(1)
		if width == searchFull {
			ui.Row(c).Height(20).Shrink(0).Padding(0, 6).Radius(4).Border(1, p.borderStrong).Children(func() {
				ui.Text(c, "Ctrl K").Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
			})
		}
	})
	if b.Clicked() {
		a.openSearch(c)
	}
}

func (a *app) saveButtons(c *ui.Context, p palette, title string) {
	d := a.doc
	fit := fitTopbar(c, title)
	a.searchButton(c, p, fit.search)
	ui.Box(c).Grow(1)
	// tool é um botão do topo; sem espaço, o rótulo só existe para leitores de tela.
	tool := func(label string, icon *ui.SVG, bg, hover, fg ui.Color, on bool) ui.Element {
		b := button(c.Key(label), label, bg, hover).Height(36).Shrink(0).Padding(0, 12).Gap(8).Radius(8).TextColor(fg).Disabled(!on)
		b.Children(func() {
			ui.Icon(c, icon).FontSize(16).ContentTransition(ui.ContentTransition{})
			if fit.labels {
				ui.Text(c, label).FontWeight(500).SingleLine()
			}
		})
		return b
	}
	dim := func(on bool) ui.Color {
		if on {
			return p.text
		}
		return p.muted
	}
	dirty := d.unsaved()
	if dirty {
		var badged ui.Element
		if fit.pillLabel {
			badged = pill(c, "Alterações não salvas", p.goldSubtle, p.goldText)
		} else {
			badged = ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(p.goldText).
				Label("Alterações não salvas").Tooltip("Alterações não salvas")
		}
		badged.Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Scale: 0.8}, Exit: &ui.Motion{Scale: 0.8}})
	}
	if tool("Desfazer", iconUndo, p.app, p.hover, dim(d.f.CanUndo()), d.f.CanUndo()).Clicked() {
		a.undo()
	}
	if tool("Refazer", iconRedo, p.app, p.hover, dim(d.f.CanRedo()), d.f.CanRedo()).Clicked() {
		a.redo()
	}
	if fit.export && tool("Exportar JSON", iconExport, p.raised, p.hover, p.text, true).Border(1, p.borderStrong).Clicked() {
		a.export()
	}
	now := c.Now()
	if d.justSaved {
		d.justSaved, d.savedAt, a.logoBite = false, now, now
	}
	icon, saved := iconSave, false
	if age := now.Sub(d.savedAt); !d.savedAt.IsZero() && age < saveHold {
		icon, saved = iconCheck, true
		c.After(saveHold - age)
	}
	bg, fg := p.gold, p.onGold
	if !dirty && !saved {
		bg, fg = p.raised, p.muted
	}
	ui.Row(c).Shrink(0).Gap(1).Children(func() {
		if tool("Salvar", icon, bg, bg, fg, dirty).Radius(8, 0, 0, 8).Clicked() {
			a.saveDoc()
		}
		more := button(c.Key("more"), "Mais formas de salvar", bg, over(bg, p.text.Alpha(0.12))).
			Size(moreWidth, 36).Shrink(0).Justify(ui.Center).Radius(0, 8, 8, 0)
		more.Children(func() {
			mark := p.text
			if dirty || saved {
				mark = fg
			}
			ui.Icon(c, iconChevron).FontSize(16).TextColor(mark)
		})
		more.PopoverMenuButton(func(m *ui.Menu) {
			if m.Item("Salvar como…").Shortcut(ui.Cmd|ui.Shift, ui.KeyS).Chosen() {
				a.saveAs()
			}
			if m.Item("Exportar JSON…").Chosen() {
				a.export()
			}
		})
	})
}

func (a *app) statusBar(c *ui.Context, p palette) {
	dot, text, hint := p.muted, "Com fome: solte um jogo em qualquer lugar da janela", "Ctrl K buscar"
	switch {
	case a.job.state == working:
		dot, text = p.success, a.job.status()
	case a.screen == gameView:
		dot = p.success
		switch n := a.stepsLeft(); n {
		case 0:
			text = "Jogo farejado: nada a fazer"
		case 1:
			text = "Jogo farejado: 1 ferramenta recomendada"
		default:
			text = "Jogo farejado: " + number(n) + " ferramentas recomendadas"
		}
	case a.screen == slotsView:
		dot, text = p.success, number(len(a.slots))+plural(len(a.slots), " save encontrado", " saves encontrados")
	case a.screen == libraryView && len(a.lib.Games) > 0:
		dot, text = p.success, number(len(a.lib.Games))+plural(len(a.lib.Games), " jogo", " jogos")+" na biblioteca"
	case a.editing():
		dot, text, hint = p.success, "Save digerido: "+a.doc.engine, "Ctrl S salvar   Ctrl Z desfazer   Ctrl K buscar"
	}
	ui.Row(c).Height(statusHeight).Shrink(0).Padding(0, 20, 0, 28).Gap(16).Background(p.surface).
		BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(12).TextColor(p.secondary).SingleLine().Grow(1).Shrink(1)
		ui.Text(c, hint).Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
	})
}

// toasts mostra os avisos acima da barra de status, que os do tema cobririam.
func toasts(c *ui.Context, p palette, lift float32) {
	ui.ToastViewportBase(c, func(viewport ui.Element, list []ui.Toast) {
		viewport.Padding(0, 16, statusHeight+16+lift, sidebarWidth+16).AlignItems(ui.Center).Gap(8)
		for _, t := range list {
			toast := ui.ToastBase(c, t)
			toast.Root.Row().AlignItems(ui.Center).Gap(16).Padding(8, 10, 8, 16).Radius(8).Background(p.raised).Border(1, p.borderStrong).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25)).
				Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Y: 12}, Exit: &ui.Motion{Y: 12}}).
				Children(func() {
					ui.Text(c, t.Title).Padding(2, 0).Shrink(1)
					if t.Action == "" {
						return
					}
					b := toast.ActionButton().Label(t.Action+" esta ação").Padding(4, 10).Radius(6).Background(p.hover).
						TextColor(p.goldText).Cursor(ui.CursorPointer)
					b.Children(func() { ui.Text(c, t.Action).FontWeight(600) })
				})
		}
	})
}

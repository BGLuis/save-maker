package native

import (
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

const markSlide = 280 * time.Millisecond

// slidingMark é a marca do item atual de uma lista ou de um segmentado. Ela é
// pintada pelo próprio item, por baixo do texto dele, partindo de onde estava.
type slidingMark struct {
	item           string
	from, to, last ui.Rect
	start          time.Time
}

func (m *slidingMark) paint(pt *ui.Painter, r ui.Rect, item string, color ui.Color, radius float32, slide bool) {
	now := pt.Now()
	if item != m.item {
		m.from, m.start = m.last, now
		if m.item == "" || !slide {
			m.start = time.Time{}
		}
		m.item = item
	}
	m.to = r
	t := float32(1)
	if !m.start.IsZero() {
		t = min(float32(now.Sub(m.start))/float32(markSlide), 1)
	}
	if t < 1 {
		e := ui.EaseOut(t)
		mix := func(a, b float32) float32 { return a + (b-a)*e }
		m.last = ui.Rect{X: mix(m.from.X, r.X), Y: mix(m.from.Y, r.Y), W: mix(m.from.W, r.W), H: r.H}
		// Translúcida enquanto passa por cima dos outros itens.
		color = color.Alpha(0.6)
		pt.AnimationFrame()
	} else {
		m.last = m.to
	}
	pt.Fill(m.last, color, radius)
}

func (a *app) sidebar(c *ui.Context, p palette, dark bool) {
	ui.Column(c).Width(sidebarWidth).Shrink(0).Padding(20, 16, 16, 16).Gap(16).Background(p.surface).
		BorderWidth(0, 1, 0, 0).BorderColor(p.border).Children(func() {
		ui.Row(c).Gap(10).Shrink(0).Children(func() {
			at := a.logoBite
			if c.Preferences().ReduceMotion {
				at = time.Time{}
			}
			ui.Box(c).Size(40, 40).Draw(func(pt *ui.Painter, r ui.Rect) { drawLogo(pt, r, p.gold, p.surface, at) })
			ui.Column(c).Children(func() {
				heading(c, "Mimic RPG", 16)
				ui.Text(c, "Ferramentas para RPG").FontSize(12).TextColor(p.muted)
			})
		})
		ui.Scroll(c).Grow(1).Basis(0).Children(func() {
			ui.Column(c).Shrink(0).AlignItems(ui.Stretch).Gap(4).Children(func() {
				if a.navItem(c, p, "Biblioteca", iconHome, "Ctrl 0", a.screen == startView || a.screen == libraryView) {
					a.home()
				}
				if a.info != nil {
					a.gameNav(c, p)
				}
				if a.doc != nil {
					navLabel(c, p, "SAVE ABERTO")
					ui.Row(c).Height(44).Shrink(0).Margin(0, 0, 4, 0).Padding(0, 12).Gap(10).Radius(8).
						Background(p.raised).Border(1, p.border).Children(func() {
						ui.Icon(c, iconFile).FontSize(16).TextColor(p.secondary)
						ui.Text(c, a.doc.name).Font(mono).FontSize(13).SingleLine().Shrink(1)
					})
					if a.navItem(c, p, "Visão geral", iconGrid, "Ctrl 1", a.screen == saveView) {
						a.screen = saveView
					}
					if a.doc.has(save.SectionParty) && a.navItem(c, p, "Personagens", iconUsers, "Ctrl 2", a.screen == charactersView) {
						a.screen = charactersView
					}
					if a.doc.hasInventory() && a.navItem(c, p, "Inventário", iconPackage, "Ctrl 3", a.screen == inventoryView) {
						a.screen = inventoryView
					}
					if a.doc.hasSwitches() && a.navItem(c, p, "Switches & variáveis", iconToggle, "Ctrl 4", a.screen == switchesView) {
						a.screen = switchesView
					}
					if a.doc.hasTree() && a.navItem(c, p, "Árvore de dados", iconBraces, "Ctrl 5", a.screen == treeView) {
						a.screen = treeView
					}
				}
			})
		})
		a.themePicker(c, p, dark)
	})
}

func (a *app) gameNav(c *ui.Context, p palette) {
	ui.Column(c).Shrink(0).Margin(12, 0, 0, 0).Padding(12).Gap(8).AlignItems(ui.Start).Radius(8).
		Background(p.raised).Border(1, p.border).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Icon(c, iconGamepad).FontSize(16).TextColor(p.secondary)
			ui.Text(c, library.Printable(a.info.Title)).FontWeight(600).FontSize(13).SingleLine().Shrink(1)
		})
		if a.info.Engine != "" {
			pill(c, library.Printable(a.info.Engine), p.goldSubtle, p.goldText)
		}
	})
	navLabel(c, p, "JOGO")
	if a.navItem(c, p, "Resumo", iconPackage, "", a.screen == gameView) {
		a.screen = gameView
	}
	if len(a.slots) > 0 && a.navItem(c, p, "Saves", iconSave, number(len(a.slots)), a.screen == slotsView) {
		a.screen = slotsView
	}
}

func navLabel(c *ui.Context, p palette, s string) {
	ui.Text(c, s).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted).Margin(12, 0, 4, 0)
}

// navItem é um item da navegação; devolve true quando é escolhido.
func (a *app) navItem(c *ui.Context, p palette, label string, icon *ui.SVG, keys string, current bool) bool {
	b := button(c.Key(label), label, p.surface, p.raised).Height(36).Shrink(0).Padding(0, 12).Gap(10).Radius(8).
		Justify(ui.Start).Checked(current)
	clicked := b.Clicked()
	if clicked {
		a.byKey = b.FocusVisible()
	}
	if current {
		slide := !a.byKey && !c.Preferences().ReduceMotion
		b.Draw(func(pt *ui.Painter, r ui.Rect) { a.mark.paint(pt, r, label, p.hover, 8, slide) })
	}
	b.Children(func() {
		fg := p.secondary
		if current {
			fg = p.text
			ui.Icon(c, icon).FontSize(16).TextColor(p.goldText)
		} else {
			ui.Icon(c, icon).FontSize(16).TextColor(fg)
		}
		ui.Text(c, label).FontWeight(500).Grow(1).TextColor(fg).SingleLine()
		ui.Text(c, keys).Font(mono).FontSize(11).TextColor(p.muted)
	})
	return clicked
}

package native

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const sidebarWidth, topbarHeight, statusHeight = 272, 64, 30

func (a *app) sidebar(c *ui.Context, p palette, dark bool) {
	ui.Column(c).Width(sidebarWidth).Shrink(0).Padding(20, 16, 16, 16).Gap(20).Background(p.surface).
		BorderWidth(0, 1, 0, 0).BorderColor(p.border).Children(func() {
		ui.Row(c).Gap(10).Children(func() {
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
		ui.Spacer(c)
		a.themePicker(c, p, dark)
	})
}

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
	ui.Row(c).Height(topbarHeight).Shrink(0).Padding(0, 20, 0, 28).Gap(16).
		BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		title := "Abrir um jogo"
		if a.info != nil {
			title = a.info.Title
		}
		heading(c, title, 20).SingleLine().Grow(1)
		if a.info != nil && a.job.state != working && outlineButton(c, p, "Abrir outro jogo", iconFolder).Clicked() {
			a.home()
		}
	})
}

func (a *app) statusBar(c *ui.Context, p palette) {
	dot, text := p.muted, "Com fome: solte um jogo em qualquer lugar da janela"
	if a.info != nil {
		dot = p.success
		switch n := a.stepsLeft(); {
		case a.job.state == working:
			text = a.job.status()
		case n == 0:
			text = "Jogo farejado: nada a fazer"
		case n == 1:
			text = "Jogo farejado: 1 ferramenta recomendada"
		default:
			text = "Jogo farejado: " + number(n) + " ferramentas recomendadas"
		}
	}
	ui.Row(c).Height(statusHeight).Shrink(0).Padding(0, 20, 0, 28).Gap(16).Background(p.surface).
		BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(12).TextColor(p.secondary).SingleLine().Grow(1)
	})
}

// toasts mostra os avisos acima da barra de status, que os do tema cobririam.
func toasts(c *ui.Context, p palette) {
	ui.ToastViewportBase(c, func(viewport ui.Element, list []ui.Toast) {
		viewport.Padding(0, 16, statusHeight+16, sidebarWidth+16).AlignItems(ui.Center).Gap(8)
		for _, t := range list {
			ui.ToastBase(c, t).Root.Padding(10, 16).Radius(8).Background(p.raised).Border(1, p.borderStrong).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25)).
				Transition(ui.ElementTransition{Animation: &snap, Enter: &ui.Motion{Y: 12}, Exit: &ui.Motion{Y: 12}}).
				Children(func() { ui.Text(c, t.Title) })
		}
	})
}

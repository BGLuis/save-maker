package native

import (
	"github.com/egoist/mygo/ui"
)

type jawMatch struct{}

// jawCard é o cartão dourado com a boca; content monta o que vai dentro dele.
func (a *app) jawCard(c *ui.Context, p palette, shape jawShape, over bool, content func()) ui.Element {
	lift, gap, shown := a.jawPose(c.Now().Sub(a.since), over)
	move := snap
	if a.mouth != resting && a.mouth != tasting || a.job.state == working {
		move = bite
	}
	if c.Preferences().ReduceMotion {
		lift, gap = 0, 16 // só a arcada de baixo aparece e some
	}
	host := ui.Box(c).Shrink(0).
		Transition(ui.ElementTransition{Animation: &ui.Animation{Spring: ui.SpringOptions{Duration: 380e6, Bounce: 0.15}}, Match: jawMatch{}})
	host.Children(func() {
		fadeOut := float32(1)
		if shown {
			fadeOut = 0
		}
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(shape.teeth-lowerJawSize).Height(lowerJawSize).PassThrough().
			AnimatePose(ui.Pose{Fade: fadeOut}, ui.Animation{Duration: 140e6}).Children(func() {
			ui.Box(c).Fill().AnimatePose(ui.Pose{Y: gap}, move).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.FillPath(shape.lower(r), p.gold)
			})
		})
		// O foco e o texto sobre o dourado usam a cor de contraste dele.
		t := p.theme()
		t.Text, t.Focus, t.Selection = p.onGold, p.onGold, p.onGold.Alpha(0.25)
		ui.Themed(c, t).Background(ui.Transparent).Grow(1).AnimatePose(ui.Pose{Y: lift}, move).
			Draw(func(pt *ui.Painter, r ui.Rect) { pt.FillPath(shape.upper(r), p.gold) }).
			Children(content)
	})
	return host
}

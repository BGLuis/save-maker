package native

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

var (
	touch = ui.Animation{Spring: ui.SpringOptions{Duration: 160 * time.Millisecond}}
	snap  = ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.15}}
	bite  = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.3}}
)

// button cria um botão sem aparência que troca de cor ao passar o mouse e
// encolhe ao ser apertado.
func button(c *ui.Context, label string, bg, hover ui.Color) ui.Element {
	b := ui.ButtonBase(c).Label(label).Cursor(ui.CursorPointer)
	var over float32
	if b.Hovered() {
		over = 1
	}
	// A quantidade viaja como uma cor porque só as cores continuam suaves quando o
	// sistema pede menos movimento.
	mix := b.AnimateColor("hover", ui.RGBA(0, 0, 0, over), ui.Animation{Duration: 120 * time.Millisecond})
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.97
	}
	return b.Background(bg.Mix(hover, float32(mix.A)/255)).AnimatePose(pose, touch)
}

func outlineButton(c *ui.Context, p palette, label string, icon *ui.SVG) ui.Element {
	b := button(c, label, p.raised, p.hover).Height(36).Padding(0, 14).Gap(8).Radius(8).
		Border(1, p.borderStrong).TextColor(p.text)
	b.Children(func() {
		ui.Icon(c, icon).FontSize(16)
		ui.Text(c, label).FontWeight(500)
	})
	return b
}

func heading(c *ui.Context, s string, size float32) ui.Element {
	return ui.Text(c, s).Font(display).FontSize(size)
}

// number escreve n com o separador de milhar do português.
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

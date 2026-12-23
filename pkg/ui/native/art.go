package native

import (
	_ "embed"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/mimic.svg
var mimicSVG []byte

func svg(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` + body + `</svg>`))
}

func lineIcon(d string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="` + d + `"/></svg>`))
}

var (
	logo = ui.MustParseSVG(mimicSVG)
	// O disquete de mimic.svg em três partes, para os dentes de baixo se moverem.
	logoBody  = svg(`<path fill-rule="evenodd" d="M9 4H14V19a3 3 0 0 0 3 3H39a3 3 0 0 0 3-3V4H44L60 20V55a5 5 0 0 1-5 5H9a5 5 0 0 1-5-5V9a5 5 0 0 1 5-5ZM21.5 13a6.5 6.5 0 1 0 13 0a6.5 6.5 0 1 0-13 0ZM26.5 10.5a1.5 1.5 0 0 1 3 0V15.5a1.5 1.5 0 0 1-3 0Z"/>`)
	logoUpper = svg(`<path d="M10.5 27.5H53.5L46 37 39 28 32 37 25 28 18 37Z"/>`)
	logoLower = svg(`<path d="M11 53 18 44 25 53 32 44 39 53 46 44 53 53V58H11Z"/>`)

	iconFolder  = lineIcon("M3 19V6a2 2 0 0 1 2-2h4l2 3h7a2 2 0 0 1 2 2v2M3 19l3-8h16l-3 8Z")
	iconFile    = lineIcon("M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8ZM14 3v5h5")
	iconGamepad = lineIcon("M7 7h10a5 5 0 0 1 5 5v2a3 3 0 0 1-5 2l-1-1H8l-1 1a3 3 0 0 1-5-2v-2a5 5 0 0 1 5-5ZM7 11h4M9 9v4M16 11h.01M18 13h.01")
	iconPackage = lineIcon("M21 8 12 3 3 8v8l9 5 9-5ZM3 8l9 5 9-5M12 13v8")
	iconEye     = lineIcon("M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12ZM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6")
	iconSave    = lineIcon("M5 3h11l5 5v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5a2 2 0 0 1 2-2ZM7 3v5h8V3M7 21v-7h10v7")
	iconCheck   = lineIcon("M5 13l4 4L19 7")
	iconChevron = lineIcon("M6 9l6 6 6-6")
)

const biteUp, biteTime = 170 * time.Millisecond, 370 * time.Millisecond

// bitten devolve quanto os dentes de baixo do logo subiram, em unidades dos 64
// do desenho, passado t do começo da mordida.
func bitten(t time.Duration) float32 {
	switch {
	case t <= 0 || t >= biteTime:
		return 0
	case t < biteUp:
		return 7 * ui.CubicBezier(0.3, 1.5, 0.6, 1)(float32(t)/float32(biteUp))
	}
	return 7 * (1 - ui.EaseInOut(float32(t-biteUp)/float32(biteTime-biteUp)))
}

// drawLogo desenha o mimic mordendo desde at; hole é o fundo atrás dele.
func drawLogo(p *ui.Painter, r ui.Rect, body, hole ui.Color, at time.Time) {
	var up float32
	if d := p.Now().Sub(at); !at.IsZero() && d < biteTime {
		up = bitten(d)
		p.AnimationFrame()
	}
	if up == 0 {
		p.Icon(logo, r, body)
		return
	}
	s := r.W / 64
	p.Icon(logoBody, r, body)
	p.Fill(ui.Rect{X: r.X + 11*s, Y: r.Y + 28*s, W: 42 * s, H: 25 * s}, hole, 0)
	p.Icon(logoUpper, r, body)
	p.Icon(logoLower, ui.Rect{X: r.X, Y: r.Y - up*s, W: r.W, H: r.H}, body)
}

const (
	jawRadius    = 14
	lowerJawSize = 44
)

// jawShape é o desenho do cartão mandíbula: o canto cortado, a largura que um
// dente tende a ter e a altura deles.
type jawShape struct{ cut, pitch, teeth float32 }

var (
	startJaw = jawShape{cut: 48, pitch: 40, teeth: 22}
	gameJaw  = jawShape{cut: 32, pitch: 38, teeth: 18}
)

func (s jawShape) count(w float32) (int, float32) {
	n := max(8, int(math.Round(float64(w/s.pitch))))
	return n, w / float32(n)
}

func (s jawShape) upper(r ui.Rect) *ui.Path {
	n, w := s.count(r.W)
	right, bottom := r.X+r.W, r.Y+r.H
	base := bottom - s.teeth
	p := (&ui.Path{}).MoveTo(r.X+jawRadius, r.Y).LineTo(right-s.cut, r.Y).LineTo(right, r.Y+s.cut).LineTo(right, base)
	for i := range n {
		p.LineTo(right-(float32(i)+0.5)*w, bottom).LineTo(right-float32(i+1)*w, base)
	}
	return p.LineTo(r.X, r.Y+jawRadius).QuadTo(r.X, r.Y, r.X+jawRadius, r.Y).Close()
}

// lower encaixa exatamente nos dentes de upper.
func (s jawShape) lower(r ui.Rect) *ui.Path {
	n, w := s.count(r.W)
	right, bottom := r.X+r.W, r.Y+r.H
	p := (&ui.Path{}).MoveTo(r.X, r.Y)
	for i := range n {
		p.LineTo(r.X+(float32(i)+0.5)*w, r.Y+s.teeth).LineTo(r.X+float32(i+1)*w, r.Y)
	}
	return p.LineTo(right, bottom-jawRadius).QuadTo(right, bottom, right-jawRadius, bottom).
		LineTo(r.X+jawRadius, bottom).QuadTo(r.X, bottom, r.X, bottom-jawRadius).Close()
}

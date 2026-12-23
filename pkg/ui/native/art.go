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
	iconUp      = lineIcon("M6 15l6-6 6 6")
	iconSearch  = lineIcon("M11 4a7 7 0 1 0 0 14a7 7 0 0 0 0-14M16 16l4 4")
	iconMinus   = lineIcon("M5 12h14")
	iconRight   = lineIcon("M9 6l6 6-6 6")
	iconCoins   = lineIcon("M9 3a6 6 0 1 0 0 12a6 6 0 0 0 0-12M18 10a6 6 0 1 1-8 8M9 7v4")
	iconPlus    = lineIcon("M12 5v14M5 12h14")
	iconClose   = lineIcon("M6 6l12 12M18 6 6 18")
	iconStar    = lineIcon("M12 3l2.800000 5.700000 6.200000.900000-4.500000 4.400000 1.100000 6.200000L12 17.300000l-5.600000 2.900000 1.100000-6.200000L3 9.600000l6.200000-.9Z")
	iconClock   = lineIcon("M12 3a9 9 0 1 0 0 18a9 9 0 0 0 0-18M12 7v5l3 2")
	iconSteps   = lineIcon("M3 11 21 3l-8 18-2-8Z")
	iconUsers   = lineIcon("M9 4a4 4 0 1 0 0 8a4 4 0 0 0 0-8M2 20a7 7 0 0 1 14 0M16 4a4 4 0 0 1 0 8M18 14a7 7 0 0 1 4 6")
	iconHeart   = lineIcon("M12 20 4 12a5 5 0 0 1 8-6 5 5 0 0 1 8 6Z")
	iconTrend   = lineIcon("M3 17l6-6 4 4 8-8M15 7h6v6")
	iconBolt    = lineIcon("M13 2 4 14h7l-1 8 9-12h-7Z")
	iconGift    = lineIcon("M4 11h16v10H4ZM3 7h18v4H3ZM12 7v14M12 7C9 2 4 4 8 7M12 7c3-5 8-3 4 0")
	iconSword   = lineIcon("M14 4h6v6L9 21l-6-6ZM6 12l6 6M16 16l4 4")
	iconShield  = lineIcon("M12 3 4 6v6c0 5 4 8 8 9 4-1 8-4 8-9V6Z")
	iconUndo    = lineIcon("M9 14 4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3")
	iconRedo    = lineIcon("M15 14l5-5-5-5M20 9H10a6 6 0 0 0 0 12h3")
	iconExport  = lineIcon("M12 3v12M7 10l5 5 5-5M4 17v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3")
	iconGrid    = lineIcon("M4 4h7v9H4ZM13 4h7v5h-7ZM4 15h7v5H4ZM13 11h7v9h-7Z")
	iconToggle  = lineIcon("M8 6h8a6 6 0 0 1 0 12H8A6 6 0 0 1 8 6ZM16 10a2 2 0 1 0 0 4a2 2 0 0 0 0-4")
	iconBraces  = lineIcon("M9 4H8a3 3 0 0 0-3 3v2a3 3 0 0 1-2 3 3 3 0 0 1 2 3v2a3 3 0 0 0 3 3h1M15 4h1a3 3 0 0 1 3 3v2a3 3 0 0 0 2 3 3 3 0 0 0-2 3v2a3 3 0 0 1-3 3h-1")
	iconCopy    = lineIcon("M9 8h11v13H9ZM15 8V3H4v13h5")
	iconImport  = lineIcon("M12 15V3M7 8l5-5 5 5M4 17v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3")
	iconRefresh = lineIcon("M20 11a8 8 0 0 0-14-5L3 9M3 4v5h5M4 13a8 8 0 0 0 14 5l3-3M21 20v-5h-5")
	iconHome    = lineIcon("M4 4v16M9 4v16M14 5l5 15")
	iconPencil  = lineIcon("M16 4l4 4L8 20H4v-4ZM14 6l4 4")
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

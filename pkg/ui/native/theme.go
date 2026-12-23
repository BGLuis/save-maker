package native

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/egoist/mygo/ui"
)

// palette são as cores de um tema.
type palette struct {
	app, surface, raised, hover        ui.Color
	border, borderStrong               ui.Color
	text, secondary, muted             ui.Color
	gold, goldText, goldSubtle, onGold ui.Color
	success, successSubtle, danger     ui.Color
	dangerSubtle, hp, mp               ui.Color
}

type theme struct {
	id, name string
	palette
}

func colors(c ...string) (p palette) {
	for i, f := range p.fields() {
		*f = ui.Hex(c[i])
	}
	return p
}

func (p *palette) fields() []*ui.Color {
	return []*ui.Color{
		&p.app, &p.surface, &p.raised, &p.hover, &p.border, &p.borderStrong,
		&p.text, &p.secondary, &p.muted, &p.gold, &p.goldText, &p.goldSubtle, &p.onGold,
		&p.success, &p.successSubtle, &p.danger,
		&p.dangerSubtle, &p.hp, &p.mp,
	}
}

var themes = []theme{
	{"mimic", "Mimic", colors(
		"#160b11", "#21121a", "#2e1a24", "#3d2430", "#3f2833", "#6b4757",
		"#fbefdd", "#cbb2ae", "#a88d92", "#f0b541", "#f0b541", "#4a2f14", "#1e0f08",
		"#7bd6a0", "#1c3528", "#ff7a6b",
		"#4a1a1f", "#ff6b5e", "#7c9bff")},
	{"osso", "Osso", colors(
		"#f6ead8", "#fff8ec", "#f3e3cc", "#e9d3b6", "#dfc9ab", "#a58a72",
		"#2a1420", "#6b4a52", "#7a5a60", "#f0b541", "#7a4f00", "#f8dfa9", "#1e0f08",
		"#1c6b43", "#d5ebd9", "#b3322a",
		"#fbdad3", "#d94a3d", "#3f5fd0")},
	{"escuro", "Clássico escuro", colors(
		"#0b0c10", "#14161c", "#1b1e26", "#232733", "#262a35", "#353a48",
		"#eceef3", "#9aa0ae", "#6b7180", "#e9b44c", "#e9b44c", "#e9b44c1f", "#1a1408",
		"#3fcf8e", "#3fcf8e1f", "#f26d6d",
		"#f26d6d1f", "#f2706b", "#6e8bff")},
	{"claro", "Clássico claro", colors(
		"#f4f2ee", "#ffffff", "#faf8f4", "#efece6", "#e4e0d8", "#d3cec4",
		"#16171c", "#5b606c", "#8a8f99", "#b7801a", "#8f6413", "#b7801a1a", "#ffffff",
		"#1e9e66", "#1e9e661a", "#d64545",
		"#d645451a", "#d94b45", "#4361e0")},
}

const followSystem = "system"

type settings struct {
	Theme string `json:"theme"`
}

// loadSettings nunca falha: a preferência de tema não vale a janela.
func loadSettings(path string) settings {
	var s settings
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &s) != nil || themeByID(s.Theme) == nil {
		return settings{Theme: followSystem}
	}
	return s
}

func (s settings) save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteAtomic(path, data)
}

func themeByID(id string) *theme {
	for i := range themes {
		if themes[i].id == id {
			return &themes[i]
		}
	}
	return nil
}

// current é o tema em uso; dark é a preferência do sistema.
func (s settings) current(dark bool) *theme {
	if t := themeByID(s.Theme); t != nil {
		return t
	}
	if dark {
		return themeByID("mimic")
	}
	return themeByID("osso")
}

const themeFade = 240 * time.Millisecond

// fade leva todas as cores de uma paleta a outra. É calculado aqui, e não por
// elemento, para que o desenho e os widgets mudem juntos, mesmo com o
// movimento reduzido.
type fade struct {
	from, to, shown palette
	start           time.Time
	started         bool
}

func (f *fade) step(c *ui.Context, to palette) palette {
	now := c.Now()
	switch {
	case !f.started:
		f.started, f.from, f.to = true, to, to
	case to != f.to:
		f.from, f.to, f.start = f.shown, to, now
	}
	t := float32(now.Sub(f.start)) / float32(themeFade)
	if t >= 1 {
		f.shown = f.to
		return f.shown
	}
	c.AnimationFrame()
	t = ui.EaseInOut(max(t, 0))
	p, from, dst := f.to, f.from, f.to
	a, b, d := p.fields(), from.fields(), dst.fields()
	for i := range a {
		*a[i] = b[i].Mix(*d[i], t)
	}
	f.shown = p
	return p
}

func luma(c ui.Color) int { return 299*int(c.R) + 587*int(c.G) + 114*int(c.B) }

func (p palette) theme() *ui.Theme {
	t := ui.LightTheme()
	if luma(p.app) < luma(p.text) {
		t = ui.DarkTheme()
	}
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = p.app, p.raised, p.hover, p.hover
	t.Border, t.Text, t.TextMuted = p.border, p.text, p.muted
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = p.gold, p.gold, p.gold, p.onGold
	t.Danger, t.Success = p.danger, p.success
	t.Selection, t.Focus, t.Scrollbar = p.gold.Alpha(0.35), p.goldText, p.borderStrong
	t.Inverse, t.InverseText = p.raised, p.text
	t.Font, t.FontSize, t.Radius = sans, 14, 8
	return t
}

package native

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

// jawRoom é o que a arcada de baixo passa do cartão com a boca aberta.
const jawRoom = 16 + lowerJawSize - 22

var formats = []string{".rpgsave", ".rmmzsave", ".rvdata2", ".rgss3a", ".wolf", ".exe", ".sav", ".json"}

func (a *app) startScreen(c *ui.Context, p palette, over bool) {
	_, height := c.Size()
	// A altura da janela menos a barra do topo e a de status: centraliza quando
	// sobra espaço e rola quando falta.
	ui.Column(c).Shrink(0).MinHeight(height - topbarHeight - statusHeight).Padding(24).Justify(ui.Center).AlignItems(ui.Center).Gap(28).Children(func() {
		a.jawCard(c, p, startJaw, over, func() {
			ui.Column(c).MinHeight(370).Padding(20, 20).Margin(0, 0, startJaw.teeth, 0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(88, 88).Draw(func(pt *ui.Painter, r ui.Rect) { pt.Icon(logo, r, p.onGold) })
				heading(c, "Solte um jogo aqui", 28).Margin(14, 0, 0, 0).TextAlign(ui.Center)
				ui.Text(c, "Pode ser a pasta do jogo, um pacote ou um save. O Mimic descobre o motor e mostra o próximo passo.").
					MaxWidth(560).Margin(12, 0, 0, 0).LineHeight(1.43).TextAlign(ui.Center)
				ui.Row(c).Wrap().Justify(ui.Center).Gap(10).Margin(16, 0, 0, 0).Children(func() {
					if outlineButton(c, p, "Escolher pasta do jogo", iconFolder).Clicked() {
						a.pick(a.svc.PickFolder)
					}
					if outlineButton(c, p, "Escolher arquivo", iconFile).Clicked() {
						a.pick(a.svc.PickFile)
					}
				})
				ui.Row(c).Wrap().Justify(ui.Center).Gap(6).Margin(24, 0, 0, 0).Children(func() {
					for _, f := range formats {
						ui.Row(c).Height(22).Padding(0, 8).Radius(11).Background(p.raised).Children(func() {
							ui.Text(c, f).FontSize(12).TextColor(p.text)
						})
					}
				})
			})
		}).Width(640).MaxWidthPercent(100).Margin(0, 0, jawRoom, 0)
		a.recentList(c, p)
	})
}

func (a *app) recentList(c *ui.Context, p palette) {
	recent := a.lib.Recent[:min(len(a.lib.Recent), 3)]
	if len(recent) == 0 {
		return
	}
	home, _ := os.UserHomeDir()
	ui.Column(c).Width(640).MaxWidthPercent(100).Shrink(0).Radius(12).Background(p.surface).Border(1, p.border).Children(func() {
		ui.Row(c).Height(38).Padding(0, 16).Children(func() {
			ui.Text(c, "ABERTOS RECENTEMENTE").FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted)
		})
		for i, r := range recent {
			name := library.Printable(r.Filename)
			row := button(c.Key(r.Path), name, p.surface, p.hover).Height(57).Padding(0, 16).Gap(12).Justify(ui.Start).
				BorderWidth(1, 0, 0, 0).BorderColor(p.border)
			if i == len(recent)-1 {
				row.Radius(0, 0, 11, 11)
			}
			row.Children(func() {
				ui.Icon(c, iconFile).FontSize(16).TextColor(p.secondary)
				ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
					ui.Text(c, name).Font(mono).FontSize(13).SingleLine()
					ui.Text(c, library.Printable(tilde(filepath.Dir(r.Path), home))).FontSize(12).TextColor(p.muted).SingleLine()
				})
				if r.Engine != "" {
					ui.Row(c).Height(22).Shrink(0).Padding(0, 8).Radius(11).Background(p.goldSubtle).Children(func() {
						ui.Text(c, strings.Replace(library.Printable(r.Engine), "RPG Maker VX", "VX", 1)).
							FontSize(12).FontWeight(500).TextColor(p.goldText)
					})
				}
				ui.Text(c, ago(c.Now(), time.UnixMilli(int64(r.LastOpened*1000)))).FontSize(12).TextColor(p.muted)
			})
			if row.Clicked() {
				a.open(r.Path)
			}
		}
	})
}

// tilde encurta a pasta pessoal para ~.
func tilde(path, home string) string {
	if rest, ok := strings.CutPrefix(path, home); ok && home != "" && (rest == "" || rest[0] == filepath.Separator) {
		return "~" + rest
	}
	return path
}

var months = [...]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

// ago descreve há quanto tempo then aconteceu.
func ago(now, then time.Time) string {
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	days := int(day(now).Sub(day(then)).Hours() / 24)
	switch d := now.Sub(then); {
	case d < time.Minute:
		return "agora"
	case d < time.Hour:
		return fmt.Sprintf("há %d min", int(d.Minutes()))
	case days == 0:
		return fmt.Sprintf("há %d h", int(d.Hours()))
	case days == 1:
		return "ontem"
	case then.Year() == now.Year():
		return fmt.Sprintf("%d %s", then.Day(), months[then.Month()-1])
	}
	return fmt.Sprintf("%d %s %d", then.Day(), months[then.Month()-1], then.Year())
}

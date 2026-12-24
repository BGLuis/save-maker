package native

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

const slotCardWidth, slotCardHeight = 184, 180

type slotStatus int

const (
	seenSlot slotStatus = iota // aberto antes, sem edições
	openSlot
	editedSlot
	newSlot
)

func (a *app) slotStatus(s library.Slot) slotStatus {
	switch {
	case a.doc != nil && a.doc.f.Path == s.Path:
		return openSlot
	case s.Backup:
		return editedSlot
	case slices.ContainsFunc(a.lib.Recent, func(r library.Recent) bool { return r.Path == s.Path }):
		return seenSlot
	}
	return newSlot
}

// statusPills mostra o estado do save; o aberto antes e não editado não tem selo.
func statusPills(c *ui.Context, p palette, status slotStatus, backup bool) {
	if status == openSlot {
		pill(c, "Aberto agora", p.successSubtle, p.success)
	}
	if backup {
		pill(c, "Editado · .bak", p.goldSubtle, p.goldText)
	}
	if status == newSlot {
		ui.Row(c).Height(22).Shrink(0).Padding(0, 8).Radius(11).Background(p.hover).Children(func() {
			ui.Text(c, "Nunca aberto").FontSize(12).TextColor(p.secondary).SingleLine()
		})
	}
}

// slotTitle nomeia o save pelo número do slot.
func slotTitle(s library.Slot) string {
	title := "Slot " + strconv.Itoa(s.Number)
	stem := strings.ToLower(strings.TrimSuffix(s.Filename, filepath.Ext(s.Filename)))
	switch {
	// Sem número no nome, o save veio dos recentes.
	case s.Number == 0 && !strings.ContainsRune(stem, '0'):
		return library.Printable(s.Filename)
	case s.Number == 0 && stem == "file0" && strings.EqualFold(filepath.Ext(s.Filename), ".rmmzsave"):
		return "Autosave"
	}
	if library.IsCopy(s.Filename) {
		title += " · cópia"
	}
	return title
}

// shortDate é a data do arquivo sem o ano, se for o de agora.
func shortDate(now, t time.Time) string {
	if t.Year() == now.Year() {
		return t.Format("02/01 · 15:04")
	}
	return t.Format("02/01/2006")
}

// slotCard é o cartão de um save, com a prévia; clicar abre.
func (a *app) slotCard(c *ui.Context, p palette, s library.Slot, label string) {
	data := a.preview(s)
	status := a.slotStatus(s)
	bg, border := p.surface, p.borderStrong
	switch status {
	case openSlot:
		bg = p.hover
	case editedSlot:
		border = p.gold
	}
	b := button(c.Key(s.Path), label, bg, p.hover).Grow(1).MinHeight(slotCardHeight).Padding(12, 14).Gap(6).Radius(12).
		Column().AlignItems(ui.Stretch).Justify(ui.Start)
	if status == newSlot {
		b.Draw(func(pt *ui.Painter, r ui.Rect) { pt.StrokeDashed(r, border, 12, 1) })
	} else {
		b.Border(1, border)
	}
	if b.Clicked() {
		a.open(s.Path)
	}
	b.Children(func() {
		ui.Row(c).Shrink(0).MinHeight(22).Wrap().Gap(4).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, strings.ToUpper(slotTitle(s))).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.secondary).
				SingleLine().Shrink(0)
			statusPills(c, p, status, s.Backup)
		})
		time, names, gold := "…", "Lendo…", ""
		switch {
		case data == nil:
		case data.failed:
			time, names = "—", data.failure()
		default:
			time, names, gold = data.time(), data.names(), data.money()
		}
		ui.Text(c, time).Font(mono).FontSize(20).SingleLine()
		color := p.text
		if data != nil && data.failed && !data.locked {
			color = p.danger
		}
		ui.Text(c, names).FontSize(12).TextColor(color).SingleLine()
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, shortDate(c.Now(), s.Modified)).FontSize(12).TextColor(p.muted).SingleLine().Grow(1).Shrink(1)
			ui.Text(c, gold).Font(mono).FontSize(12).TextColor(p.goldText).SingleLine().Shrink(1)
		})
		ui.Spacer(c)
		ui.Row(c).Shrink(0).Gap(6).Padding(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
			ui.Icon(c, iconFile).FontSize(14).TextColor(p.muted)
			ui.Text(c, library.Printable(s.Filename)).Font(mono).FontSize(12).TextColor(p.muted).SingleLine().Grow(1).Shrink(1)
			if status == newSlot {
				ui.Icon(c, iconEye).FontSize(14).TextColor(p.goldText)
			} else {
				ui.Icon(c, iconRight).FontSize(14).TextColor(p.secondary)
			}
		})
	})
}

// slotColumns é quantos cartões cabem numa fileira da largura dada.
func slotColumns(width float32) int {
	return max(1, int((width+12)/(slotCardWidth+12)))
}

// slotList mostra no resumo os saves mexidos por último.
func (a *app) slotList(c *ui.Context, p palette) {
	a.visit()
	if len(a.slots) == 0 {
		return
	}
	width, _ := c.Size()
	cols := min(4, slotColumns(width-sidebarWidth-2*28))
	recent := slices.Clone(a.slots)
	slices.SortStableFunc(recent, func(x, y library.Slot) int { return y.Modified.Compare(x.Modified) })
	recent = recent[:min(len(recent), 4)]
	ui.Column(c).Shrink(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(12).Children(func() {
			heading(c, "Saves deste jogo", 15).Grow(1)
			all := button(c, "Ver todos os saves", p.app, p.hover).Height(28).Shrink(0).Padding(0, 10).Gap(6).Radius(6)
			all.Children(func() {
				ui.Text(c, "Ver todos").FontSize(13).FontWeight(500).TextColor(p.goldText)
				ui.Icon(c, iconRight).FontSize(14).TextColor(p.goldText)
			})
			if all.Clicked() {
				a.screen = slotsView
			}
		})
		grid(c, len(recent), cols, func(i int) {
			a.slotCard(c, p, recent[i], library.Printable(recent[i].Filename))
		})
	})
}

package native

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

// bumpHold é quanto o número fica empurrado antes de voltar.
const bumpHold = 90 * time.Millisecond

const campaignWidth = 400

func (a *app) overview(c *ui.Context, p palette, fileOver bool) {
	d := a.doc
	width, _ := c.Size()
	content := width - sidebarWidth - 2*28
	ui.Column(c).Padding(24, 28).Gap(20).AlignItems(ui.Stretch).Children(func() {
		top := ui.Column(c).Shrink(0).Gap(20).AlignItems(ui.Stretch)
		if width >= sideBySide {
			top.Row().AlignItems(ui.Start)
		}
		top.Children(func() {
			card := a.jawCard(c.Key(d.f.Path), p, gameJaw, fileOver, func() {
				body := ui.Column(c).MinHeight(240-gameJaw.teeth).Margin(0, 0, gameJaw.teeth, 0).Padding(20).Gap(12)
				body.Opacity(body.Keyframes("in", []ui.Keyframe{{}, {At: 60e6}, {At: 320e6, Value: 1}}))
				inner := content - 40
				if width >= sideBySide {
					inner -= campaignWidth + 20
				}
				body.Children(func() { a.goldCard(c, p, inner) })
			})
			if width >= sideBySide {
				card.Grow(1).Basis(0)
			} else {
				card.Margin(0, 0, 12, 0)
			}
			panel := a.campaign(c, p)
			if width >= sideBySide {
				panel.Width(campaignWidth).MinHeight(240)
			}
		})
		a.actions(c, p, content)
		a.partyCards(c, p, content)
	})
}

// chip é o quadrado colorido com um ícone.
func chip(c *ui.Context, icon *ui.SVG, size float32, bg, fg ui.Color) {
	ui.Row(c).Size(size, size).Shrink(0).Radius(8).Center().Background(bg).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(fg)
	})
}

func (a *app) goldCard(c *ui.Context, p palette, width float32) {
	d := a.doc
	ui.Row(c).Gap(10).Children(func() {
		chip(c, iconCoins, 32, p.onGold, p.gold)
		title := "Ouro do grupo"
		if !d.hasGold {
			title = d.name
		}
		heading(c, title, 15).SingleLine().Shrink(1)
	})
	if !d.hasGold {
		ui.Text(c, "Este formato não mostra o ouro do grupo.")
		return
	}
	ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(10).Children(func() {
		push := float32(0)
		if d.bumped {
			d.bumped, d.bumpedAt = false, c.Now()
		}
		if age := c.Now().Sub(d.bumpedAt); !d.bumpedAt.IsZero() && age < bumpHold {
			push = -4
			c.After(bumpHold - age)
		}
		ui.Box(c.Key("gold")).AnimatePose(ui.Pose{Y: push}, bite).Children(func() {
			heading(c, number(d.gold), 34).
				ContentTransition(ui.ContentTransition{Numeric: true, Down: d.down, Animation: &ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond}}})
		})
		if unit := library.Printable(d.f.DB.Currency); unit != "" {
			ui.Text(c, unit)
		}
		if width >= 600 {
			a.goldDelta(c, p)
		}
	})
	if width < 600 {
		// A linha existe mesmo vazia: se surgisse no primeiro clique, os botões
		// fugiriam do ponteiro.
		ui.Row(c).Height(22).Children(func() { a.goldDelta(c, p) })
	}
	// Os controles não são dourados: voltam às cores do tema.
	ui.Themed(c, p.theme()).Background(ui.Transparent).Gap(12).Children(func() { a.goldControls(c, p) })
}

// goldDelta mostra quanto o ouro mudou desde que o save foi aberto.
func (a *app) goldDelta(c *ui.Context, p palette) {
	delta := a.doc.gold - a.doc.loaded
	if delta == 0 {
		return
	}
	sign := "+"
	if delta < 0 {
		sign, delta = "−", -delta
	}
	ui.Row(c).Height(22).Padding(0, 8).Radius(11).Background(over(p.raised, p.successSubtle)).Children(func() {
		ui.Text(c, sign+number(delta)+" desde o carregamento").FontSize(12).FontWeight(500).TextColor(p.success)
	})
}

func (a *app) goldControls(c *ui.Context, p palette) {
	d := a.doc
	limit := formatLimit(d.engine)
	apply := false
	ui.Row(c).Gap(8).Children(func() {
		border := p.borderStrong
		if d.problem != "" {
			border = p.danger
		}
		ui.Row(c).Height(36).Grow(1).Shrink(1).Padding(0, 12).Gap(8).Radius(8).Background(p.raised).Border(1, border).Children(func() {
			ui.Icon(c, iconCoins).FontSize(16).TextColor(p.muted)
			// A chave nova a cada edição tira o foco e o histórico de digitação do
			// campo, para Ctrl+Z voltar a valer para o save.
			input := ui.TextInputBase(c.Key(d.rev), &d.draft).Label("Ouro").Grow(1).Shrink(1).TextColor(p.text)
			if input.Changed() {
				d.problem = ""
			}
			apply = input.Submitted()
		})
		if outlineButton(c, p, "Aplicar", nil).Clicked() {
			apply = true
		}
	})
	if d.problem != "" {
		ui.Row(c).Padding(4, 8).Radius(6).Background(over(p.raised, p.dangerSubtle)).Children(func() {
			ui.Text(c, d.problem).FontSize(12).TextColor(p.danger).Shrink(1)
		})
	}
	if apply {
		a.applyGold()
	}
	small := func(label string, icon *ui.SVG, bg, fg, mark ui.Color) bool {
		b := button(c, label, bg, over(bg, p.text.Alpha(0.08))).Height(28).Padding(0, 10).Gap(6).Radius(6).
			Border(1, p.borderStrong).TextColor(fg)
		b.Children(func() {
			ui.Icon(c, icon).FontSize(14).TextColor(mark)
			ui.Text(c, label).FontSize(12).FontWeight(500).SingleLine()
		})
		return b.Clicked()
	}
	ui.Row(c).Wrap().Gap(8).Children(func() {
		top := maxGold(d.engine)
		for _, step := range []struct {
			label string
			value int
		}{{"+10 mil", 10_000}, {"+100 mil", 100_000}, {"+1 milhão", 1_000_000}} {
			if !small(step.label, iconPlus, p.raised, p.text, p.secondary) {
				continue
			}
			ceiling := limit
			if top > 0 {
				ceiling = top
			}
			if d.gold >= ceiling {
				d.bumped = true
			} else {
				a.setGold(d.gold + min(step.value, ceiling-d.gold))
			}
		}
		if top > 0 && small("Máximo · "+number(top), iconStar, p.raised, p.text, p.goldText) {
			if d.gold == top {
				d.bumped = true
			} else {
				a.setGold(top)
			}
		}
		if small("Zerar", iconClose, over(p.raised, p.dangerSubtle), p.danger, p.danger) {
			a.setGold(0)
		}
	})
}

// playtime escreve "14:32:07" como "14h 32m 07s".
func playtime(clock string) string {
	parts := strings.Split(clock, ":")
	if len(parts) != 3 {
		return clock
	}
	h := strings.TrimLeft(parts[0], "0")
	if h == "" {
		h = "0"
	}
	return h + "h " + parts[1] + "m " + parts[2] + "s"
}

func (a *app) campaign(c *ui.Context, p palette) ui.Element {
	d := a.doc
	panel := ui.Column(c).Shrink(0).Padding(20, 20, 8, 20).Radius(12).Background(p.surface).Border(1, p.border)
	panel.Children(func() {
		heading(c, "Campanha", 15).Margin(0, 0, 10, 0)
		row := func(icon *ui.SVG, label, value string) {
			if value == "" {
				return
			}
			ui.Row(c).Height(41).Gap(10).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
				ui.Icon(c, icon).FontSize(16).TextColor(p.muted)
				ui.Text(c, label).TextColor(p.secondary).Grow(1)
				ui.Text(c, value).Font(mono).FontSize(13).SingleLine().Shrink(1)
			})
		}
		row(iconClock, "Tempo de jogo", playtime(d.playtime))
		if d.steps > 0 {
			row(iconSteps, "Passos dados", number(d.steps))
		}
		if len(d.party) > 0 {
			row(iconUsers, "Heróis no grupo", number(len(d.party))+" de "+number(d.heroes))
		}
		if !d.modified.IsZero() {
			row(iconSave, "Salvo em", dateTime(d.modified))
		}
	})
	return panel
}

type quickCard struct {
	title, text string
	icon        *ui.SVG
	bg, fg      ui.Color
	done        string
	run         func(*save.File) error
}

// statNames lista os atributos que "no máximo" altera nestes heróis.
func statNames(actors []save.Actor) string {
	var names []string
	for _, a := range actors {
		for _, s := range a.Stats {
			key, _, _ := strings.Cut(s.Key, "_")
			if !s.ReadOnly && slices.Contains([]string{"atk", "def", "mat", "mdf", "agi", "luk", "spi", "str", "dex", "int"}, key) {
				if name := strings.ToUpper(key); !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
	}
	switch n := len(names); n {
	case 0:
		return "Atributos de combate em 999"
	case 1:
		return names[0] + " em 999"
	default:
		return strings.Join(names[:n-1], ", ") + " e " + names[n-1] + " em 999"
	}
}

func (a *app) quickCards(p palette) []quickCard {
	d := a.doc
	var out []quickCard
	tint := func(c ui.Color) ui.Color { return over(p.raised, c) }
	if d.has(save.SectionParty) {
		who := "todos os heróis"
		switch n := len(d.party); {
		case n == 1:
			who = "o herói"
		case n > 1:
			who = "os " + number(n) + " heróis"
		}
		targets := d.party
		if len(targets) == 0 {
			targets = d.f.Doc.Actors()
		}
		quick := func(q save.Quick) func(*save.File) error {
			return func(f *save.File) error { return f.Quick(q) }
		}
		out = append(out,
			quickCard{"Curar o grupo", "HP e MP no máximo para " + who, iconHeart, tint(p.dangerSubtle), p.danger,
				"Grupo curado", quick(save.Heal)},
			quickCard{"Subir de nível", "+5 níveis para " + who, iconTrend, tint(p.goldSubtle), p.goldText,
				"Níveis somados", quick(save.LevelUp)},
			quickCard{"Atributos no máximo", statNames(targets), iconBolt, p.raised, p.mp,
				"Atributos no máximo", quick(save.MaxStats)})
	}
	for _, k := range []struct {
		kind            gamedb.Kind
		title, one      string
		article, plural string
		quantity        int
		icon            *ui.SVG
		bg, fg          ui.Color
	}{
		{gamedb.Items, "Todos os itens", "item", "os", "itens", 99, iconGift, tint(p.successSubtle), p.success},
		{gamedb.Weapons, "Todas as armas", "arma", "as", "armas", 1, iconSword, p.raised, p.secondary},
		{gamedb.Armors, "Todas as armaduras", "armadura", "as", "armaduras", 1, iconShield, p.raised, p.secondary},
	} {
		if !d.has(save.Section(k.kind)) {
			continue
		}
		text := "Adiciona " + k.article + " " + k.plural + " conhecid" + k.article[:1] + "s × " + number(k.quantity)
		if n := d.catalog[k.kind]; n > 0 {
			count := plural(n, "1 "+k.one, k.article+" "+number(n)+" "+k.plural)
			text = "Adiciona " + count + " do banco × " + number(k.quantity)
		}
		out = append(out, quickCard{k.title, text, k.icon, k.bg, k.fg, k.title + " × " + number(k.quantity),
			func(f *save.File) error {
				_, err := f.UnlockAll(k.kind, k.quantity)
				return err
			}})
	}
	return out
}

// grid distribui n células em linhas de cols colunas iguais.
func grid(c *ui.Context, n, cols int, cell func(i int)) {
	ui.Column(c).Shrink(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		for from := 0; from < n; from += cols {
			ui.Row(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
				for i := from; i < from+cols; i++ {
					ui.Column(c).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
						if i < n {
							cell(i)
						}
					})
				}
			})
		}
	})
}

// actionCard é o cartão clicável com ícone, título e uma linha de explicação.
// off é o cartão desativado. O MyGo o pinta pela metade, por isso a explicação,
// que diz o motivo, usa a tinta mais forte.
func actionCard(c *ui.Context, p palette, title, text string, icon *ui.SVG, bg, fg ui.Color, off bool) ui.Element {
	b := button(c.Key(title), title, p.surface, p.hover).Grow(1).MinHeight(72).Padding(12, 16, 12, 20).Gap(14).
		Radius(12).Border(1, p.border).Justify(ui.Start)
	b.Children(func() {
		chip(c, icon, 36, bg, fg)
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			name, note := p.text, p.secondary
			if off {
				name, note = note, name
			}
			ui.Text(c, title).FontWeight(500).TextColor(name)
			ui.Text(c, text).FontSize(12).TextColor(note).MaxLines(3)
		})
		arrow := p.muted
		if off {
			arrow = ui.Transparent
		}
		ui.Icon(c, iconRight).FontSize(16).TextColor(arrow)
	})
	return b
}

func (a *app) actions(c *ui.Context, p palette, width float32) {
	cards := a.quickCards(p)
	if len(cards) == 0 {
		return
	}
	cols := 2
	if width >= 760 {
		cols = 3
	}
	ui.Row(c).Shrink(0).Gap(12).Children(func() {
		heading(c, "Ações rápidas", 15).Grow(1)
		ui.Text(c, "Cada ação gera um ponto de desfazer · Ctrl Z").FontSize(12).TextColor(p.muted).SingleLine().Shrink(1)
	})
	grid(c, len(cards), cols, func(i int) {
		q := cards[i]
		if actionCard(c, p, q.title, q.text, q.icon, q.bg, q.fg, false).Clicked() {
			a.quickly(c, q.done, q.run)
		}
	})
}

func initials(name string) string {
	var out []rune
	for _, word := range strings.Fields(name) {
		for _, r := range word {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
		if len(out) == 2 {
			return string(out)
		}
	}
	if len(out) == 0 {
		return "?"
	}
	// Um nome de uma palavra mostra as duas primeiras letras.
	runes := []rune(strings.TrimSpace(name))
	if len(runes) > 1 && unicode.IsLetter(runes[1]) {
		out = append(out, unicode.ToUpper(runes[1]))
	}
	return string(out)
}

// first devolve o primeiro atributo presente entre keys.
func first(actor save.Actor, keys ...string) (int, bool) {
	for _, k := range keys {
		if v, ok := actor.Stat(k); ok {
			return v, true
		}
	}
	return 0, false
}

func (a *app) partyCards(c *ui.Context, p palette, width float32) {
	d := a.doc
	if len(d.party) == 0 {
		return
	}
	cols := 2
	if width >= 900 {
		cols = 4
	}
	heading(c, "Grupo atual", 15)
	grid(c, min(len(d.party), 4), cols, func(i int) {
		hero := d.party[i]
		name := library.Printable(hero.Name)
		card := ui.Column(c.Key(d.f.Path+"/"+hero.ID)).Grow(1).Padding(16).Gap(8).Radius(12).Background(p.surface).Border(1, p.border)
		card.Children(func() {
			ui.Row(c).Gap(10).Margin(0, 0, 4, 0).Children(func() {
				ui.Row(c).Size(32, 32).Shrink(0).Radius(16).Center().Background(p.raised).Children(func() {
					ui.Text(c, initials(name)).FontSize(12).FontWeight(600)
				})
				ui.Column(c).Grow(1).Shrink(1).Children(func() {
					ui.Text(c, name).FontWeight(500).SingleLine()
					if level, ok := hero.Stat("level"); ok {
						ui.Text(c, "Nível "+number(level)).FontSize(12).TextColor(p.secondary)
					}
				})
			})
			statBar(c, p, "HP", p.hp, hero, []string{"hp"}, []string{"mhp", "maxhp", "max_hp"})
			statBar(c, p, "MP", p.mp, hero, []string{"mp", "sp"}, []string{"mmp", "maxmp", "max_mp"})
		})
	})
}

// statBar mostra um atributo que gasta; sem máximo conhecido, só o número.
func statBar(c *ui.Context, p palette, label string, color ui.Color, hero save.Actor, current, most []string) {
	value, ok := first(hero, current...)
	if !ok {
		return
	}
	full, known := first(hero, most...)
	known = known && full > 0
	text := number(value)
	if known {
		text += " / " + number(full)
	}
	ui.Row(c.Key(label)).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(p.muted).Grow(1)
		ui.Text(c, text).Font(mono).FontSize(12)
	})
	if !known {
		return
	}
	part := min(max(float32(value)/float32(full), 0), 1)
	ui.Box(c.Key(label+"bar")).Height(4).Shrink(0).Radius(2).Background(p.raised).
		Role(ui.RoleProgress).Label(label).Range(0, 1, float64(part)).Children(func() {
		fill := ui.Box(c).Height(4).Radius(2).Background(color)
		shown := fill.AnimateTo("bar", part, ui.Animation{Spring: ui.SpringOptions{Duration: snap.Spring.Duration}})
		fill.WidthPercent(100 * min(max(shown, 0), 1))
	})
}

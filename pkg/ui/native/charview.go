package native

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

const (
	heroList  = 300
	levelCard = 240
)

func (a *app) characters(c *ui.Context, p palette) {
	d := a.doc
	if !d.has(save.SectionParty) {
		return
	}
	width, _ := c.Size()
	pad, side, gap, list := float32(24), float32(28), float32(20), float32(heroList)
	if width < compactBelow {
		pad, side, gap, list = 16, 16, 12, 220
	}
	detail := width - sidebarWidth - 2*side - list - gap
	ui.Row(c).Grow(1).Basis(0).Padding(0, side).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(list).Shrink(0).Padding(pad, 0).AlignItems(ui.Stretch).Children(func() {
			a.heroPanel(c, p)
		})
		hero, ok := d.hero()
		if !ok {
			ui.Column(c).Grow(1).Basis(0).Center().Children(func() {
				ui.Text(c, "O save não tem heróis.").TextColor(p.secondary)
			})
			return
		}
		// A chave por herói troca de um para outro sem rolar números nem barras.
		ui.Scroll(c.Key("hero/" + hero.ID)).Grow(1).Basis(0).Children(func() {
			// A sobra embaixo deixa rolar os botões para longe de um aviso.
			ui.Column(c).Shrink(0).Padding(pad, 0, pad+56, 0).Gap(16).AlignItems(ui.Stretch).Children(func() {
				a.heroHeader(c, p, hero, detail)
				a.heroPools(c, p, hero, detail)
				a.heroStats(c, p, hero, detail)
			})
		})
	})
}

func (a *app) heroPanel(c *ui.Context, p palette) {
	d := a.doc
	v := &d.chars
	ui.Column(c).Grow(1).Basis(0).Radius(12).Background(p.surface).Border(1, p.border).Padding(12, 8, 8, 8).Gap(8).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Shrink(0).Padding(0, 8).Gap(8).Children(func() {
			heading(c, "Heróis", 15).Grow(1)
			count := number(len(d.actors)) + " no save"
			if len(d.party) > 0 {
				count = number(len(d.party)) + " no grupo · " + count
			}
			ui.Text(c, count).FontSize(11).TextColor(p.muted).SingleLine().Shrink(1)
		})
		ui.Row(c).Height(36).Shrink(0).Padding(0, 12).Gap(8).Radius(8).Background(p.raised).Border(1, p.border).Children(func() {
			ui.Icon(c, iconSearch).FontSize(16).TextColor(p.muted)
			ui.TextInputBase(c, &v.filter).Label("Filtrar heróis").Placeholder("Filtrar heróis…").Grow(1).Shrink(1)
		})
		rows := d.charRows()
		if len(rows) == 0 {
			ui.Column(c).Grow(1).Basis(0).Center().Padding(16).Children(func() {
				message := "Nenhum herói bate com o filtro."
				if len(d.actors) == 0 {
					message = "O save não tem heróis."
				}
				ui.Text(c, message).FontSize(13).TextColor(p.secondary).TextAlign(ui.Center)
			})
			return
		}
		if v.follow {
			v.follow = false
			if i := slices.IndexFunc(rows, func(r charRow) bool { return r.title == "" && d.actors[r.actor].ID == v.hero }); i >= 0 {
				v.list.ScrollIntoView(i)
			}
		}
		v.list.Key = func(i int) any {
			if rows[i].title != "" {
				return rows[i].title
			}
			return "hero/" + d.actors[rows[i].actor].ID
		}
		v.list.KeepOffset = true
		ui.List(c, &v.list, len(rows), func(i int) {
			if rows[i].title != "" {
				ui.Row(c).Height(30).Padding(6, 8, 0, 8).Children(func() {
					ui.Text(c, rows[i].title).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted)
				})
				return
			}
			a.heroRow(c, p, d.actors[rows[i].actor])
		}).Grow(1).Basis(0)
	})
}

func avatar(c *ui.Context, name string, size, font float32, bg, fg ui.Color) {
	ui.Row(c).Size(size, size).Shrink(0).Radius(size / 2).Center().Background(bg).Children(func() {
		ui.Text(c, initials(name)).FontSize(font).FontWeight(600).TextColor(fg)
	})
}

func (a *app) heroRow(c *ui.Context, p palette, hero save.Actor) {
	v := &a.doc.chars
	current := hero.ID == v.hero
	b := button(c.Key(hero.ID), "Herói "+hero.Name, p.surface, p.raised).Height(48).Padding(0, 8).Gap(10).Radius(8).
		Justify(ui.Start).Checked(current)
	if b.Clicked() {
		v.hero, a.byKey = hero.ID, b.FocusVisible()
	}
	if current {
		slide := !a.byKey && !c.Preferences().ReduceMotion
		b.Draw(func(pt *ui.Painter, r ui.Rect) { v.mark.paint(pt, r, hero.ID, p.hover, 8, slide) })
	}
	b.Children(func() {
		bg, fg := p.raised, p.text
		if current {
			bg, fg = p.gold, p.onGold
		}
		avatar(c, hero.Name, 32, 12, bg, fg)
		ui.Column(c).Grow(1).Shrink(1).Gap(6).Children(func() {
			ui.Text(c, hero.Name).FontWeight(500).SingleLine()
			value, ok := first(hero, "hp")
			if full, known := first(hero, "mhp", "maxhp", "max_hp"); ok && known && full > 0 {
				bar(c, p, "HP de "+hero.Name, p.hp, 3, value, full)
			}
		})
		if level, ok := hero.Stat("level"); ok {
			ui.Text(c, "Nv "+number(level)).Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
		}
	})
}

// bar é a barra de uma reserva; anda no mesmo tempo das da visão geral.
func bar(c *ui.Context, p palette, label string, color ui.Color, height float32, value, full int) {
	part := float32(0)
	if full > 0 {
		part = min(max(float32(value)/float32(full), 0), 1)
	}
	ui.Box(c).Height(height).Shrink(0).Radius(height/2).Background(p.raised).
		Role(ui.RoleProgress).Label(label).Range(0, 1, float64(part)).Children(func() {
		fill := ui.Box(c).Height(height).Radius(height / 2).Background(color)
		shown := fill.AnimateTo("bar", part, ui.Animation{Spring: ui.SpringOptions{Duration: snap.Spring.Duration}})
		fill.WidthPercent(100 * min(max(shown, 0), 1))
	})
}

func card(c *ui.Context, p palette) ui.Element {
	return ui.Column(c).Shrink(0).Padding(16, 20).Gap(12).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch)
}

func (a *app) heroHeader(c *ui.Context, p palette, hero save.Actor, width float32) {
	d := a.doc
	id := hero.ID
	box := card(c, p).MinHeight(98).Justify(ui.Center)
	wide := width >= 620
	if wide {
		box.Row().AlignItems(ui.Center)
	}
	box.Children(func() {
		who := ui.Row(c).Gap(16)
		if wide {
			who.Grow(1).Basis(0)
		}
		who.Children(func() {
			avatar(c, hero.Name, 56, 18, p.gold, p.onGold)
			ui.Column(c).Grow(1).Shrink(1).Gap(6).Children(func() {
				heading(c, hero.Name, 20).SingleLine()
				ui.Row(c).Wrap().Gap(6).Children(func() {
					tag := ui.Row(c).Height(22).Padding(0, 8).Radius(11).Background(p.raised)
					tag.Children(func() { ui.Text(c, "ID #"+paddedHero(id)).FontSize(12).TextColor(p.secondary).SingleLine() })
					switch {
					case hero.InParty:
						pill(c, "No grupo", p.successSubtle, p.success)
					case len(d.party) > 0:
						pill(c, "Fora do grupo", p.raised, p.secondary)
					}
				})
			})
		})
		heal, most := save.Applies(hero, save.Heal), save.Applies(hero, save.MaxStats)
		if !heal && !most {
			return
		}
		ui.Row(c).Shrink(0).Wrap().Gap(8).Children(func() {
			action := func(label string, icon *ui.SVG, mark ui.Color) bool {
				b := button(c.Key(label), label, p.raised, p.hover).Height(36).Padding(0, 14).Gap(8).Radius(8).Border(1, p.borderStrong)
				b.Children(func() {
					ui.Icon(c, icon).FontSize(16).TextColor(mark)
					ui.Text(c, label).FontWeight(500).SingleLine()
				})
				return b.Clicked()
			}
			quick := func(q save.Quick) func(*save.File) error {
				return func(f *save.File) error { return f.QuickFor(q, id) }
			}
			if heal && action("Curar", iconHeart, p.danger) {
				a.quickly(c, "Cura aplicada em "+hero.Name, quick(save.Heal))
			}
			if most && action("Maximizar atributos", iconBolt, p.mp) {
				a.quickly(c, "Atributos de "+hero.Name+" no máximo", quick(save.MaxStats))
			}
		})
	})
}

// paddedHero escreve o id como o jogo o conhece, sem zeros à esquerda.
func paddedHero(id string) string { return strings.TrimLeft(paddedID(id), "0") }

func stat(hero save.Actor, keys ...string) (save.Stat, bool) {
	for _, k := range keys {
		if i := slices.IndexFunc(hero.Stats, func(s save.Stat) bool { return s.Key == k }); i >= 0 {
			return hero.Stats[i], true
		}
	}
	return save.Stat{}, false
}

type pool struct {
	label         string
	color         ui.Color
	current, most save.Stat
	has, hasMost  bool
}

func heroPoolList(p palette, hero save.Actor) []pool {
	var out []pool
	for _, k := range []struct {
		key, label string
		color      ui.Color
		most       []string
	}{
		{"hp", "HP", p.hp, []string{"maxhp", "max_hp", "mhp"}},
		{"mp", "MP", p.mp, []string{"maxmp", "max_mp", "mmp"}},
		{"sp", "SP", p.mp, []string{"maxsp", "max_sp"}},
		{"tp", "TP", p.success, nil},
	} {
		x := pool{label: k.label, color: k.color}
		x.current, x.has = stat(hero, k.key)
		x.most, x.hasMost = stat(hero, k.most...)
		if x.has || x.hasMost {
			out = append(out, x)
		}
	}
	return out
}

// changedFrom devolve o valor ao abrir, se o atributo mudou.
func (a *app) changedFrom(k fieldKey) (int, bool) {
	was, ok := a.doc.openedStats[k]
	return was, ok && was != a.doc.value(k)
}

func (a *app) heroPools(c *ui.Context, p palette, hero save.Actor, width float32) {
	pools := heroPoolList(p, hero)
	if len(pools) == 0 {
		return
	}
	card(c, p).Children(func() {
		ui.Row(c).Gap(12).Children(func() {
			heading(c, "Recursos", 15).Grow(1)
			if slices.ContainsFunc(pools, func(x pool) bool { return x.has && x.hasMost && !x.most.ReadOnly }) {
				ui.Text(c, "Valores atuais não podem exceder o máximo").FontSize(12).TextColor(p.muted).SingleLine().Shrink(1)
			}
		})
		inner := width - 40
		cols := len(pools)
		for cols > 1 && (inner-float32(cols-1)*12)/float32(cols) < 170 {
			cols--
		}
		grid(c, len(pools), cols, func(i int) { a.poolColumn(c.Key(pools[i].label), p, hero, pools[i]) })
	})
}

func (a *app) poolColumn(c *ui.Context, p palette, hero save.Actor, x pool) {
	d := a.doc
	cur, most := fieldKey{hero: hero.ID, id: x.current.Key}, fieldKey{hero: hero.ID, id: x.most.Key}
	stored := x.hasMost && !x.most.ReadOnly
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		var was []string
		if x.has {
			if n, ok := a.changedFrom(cur); ok {
				was = append(was, "era "+number(n))
			}
		}
		if stored {
			if n, ok := a.changedFrom(most); ok {
				was = append(was, "máx. era "+number(n))
			}
		}
		ui.Row(c).Height(18).Gap(6).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(x.color)
			ui.Text(c, x.label).FontSize(12).FontWeight(600).TextColor(p.secondary).Grow(1)
			ui.Text(c, strings.Join(was, " · ")).FontSize(12).TextColor(p.goldText).SingleLine().Shrink(1)
		})
		ui.Row(c).Height(32).Gap(8).Children(func() {
			if x.has {
				a.statField(c, p, cur, x.label+" atual")
			}
			if !x.hasMost {
				return
			}
			if x.has {
				ui.Text(c, "/").TextColor(p.muted)
			}
			if stored {
				a.statField(c, p, most, x.label+" máximo")
				return
			}
			ui.Row(c).Grow(1).Basis(0).Padding(0, 10).Children(func() {
				ui.Text(c, number(x.most.Value)).Font(mono).FontSize(13).TextColor(p.secondary).SingleLine()
			})
		})
		if x.has && x.hasMost && x.most.Value > 0 {
			bar(c, p, x.label, x.color, 6, x.current.Value, x.most.Value)
		}
		if x.hasMost && !stored {
			ui.Text(c, "máximo sem equipamento").FontSize(11).TextColor(p.muted).SingleLine()
		}
		for _, k := range []fieldKey{cur, most} {
			if f := d.fields[k]; f != nil && f.problem != "" {
				ui.Text(c, f.problem).FontSize(12).TextColor(p.danger)
			}
		}
	})
}

// statField é o campo de um atributo que não anda de um em um.
func (a *app) statField(c *ui.Context, p palette, k fieldKey, label string) {
	f := a.doc.field(k)
	_, changed := a.changedFrom(k)
	box := ui.Row(c.Key(label)).Grow(1).Basis(0).Height(32).Radius(6).Background(p.raised).Border(1, fieldBorder(p, f, changed))
	box.Children(func() {
		ui.Box(c).Grow(1).Basis(0).Height(30).Children(func() { a.numberInput(c, p, k, f, "Campo "+label, ui.Start, 30) })
	})
	a.revealField(k, box)
}

func (a *app) revealField(k fieldKey, e ui.Element) {
	if v := &a.doc.chars; v.reveal == k {
		v.reveal = fieldKey{}
		e.ScrollIntoView()
	}
}

func fieldBorder(p palette, f *field, changed bool) ui.Color {
	switch {
	case f.problem != "":
		return p.danger
	case f.text != f.base || changed:
		return p.goldText
	}
	return p.borderStrong
}

// numberInput ocupa o elemento pai, de altura height. Enter aplica.
func (a *app) numberInput(c *ui.Context, p palette, k fieldKey, f *field, label string, align ui.Align, height float32) {
	d := a.doc
	// A chave nova a cada edição tira o foco e o histórico de digitação do campo,
	// para Ctrl+Z voltar a valer para o save.
	in := ui.TextInputBase(c.Key(d.rev), &f.text).Label(label).Absolute().Left(0).Right(0).Top((height-18)/2).Padding(0, 8).
		Font(mono).FontSize(13).TextAlign(align)
	if in.Changed() {
		f.problem = ""
	}
	if in.Submitted() {
		if n, err := d.parse(k, f.text); err != nil {
			f.problem = err.Error()
		} else {
			a.setValue(k, n)
		}
	}
	// Sem edição, o número é um texto por cima do campo, que rola ao mudar.
	typing := in.Focused() || f.text != f.base
	shown := float32(1)
	if typing {
		shown = 0
	} else {
		in.TextColor(ui.Transparent)
	}
	n, _ := strconv.Atoi(f.base)
	over := ui.Row(c.Key("shown")).Absolute().Left(0).Right(0).Top(0).Height(height).Padding(0, 8).Justify(align).PassThrough().Opacity(shown)
	over.Children(func() {
		ui.Text(c, number(n)).Font(mono).FontSize(13).SingleLine().PassThrough().
			ContentTransition(ui.ContentTransition{Numeric: true, Down: f.down})
	})
}

// stepper é um número com botões de menos e mais; changed o marca como alterado.
func (a *app) stepper(c *ui.Context, p palette, k fieldKey, f *field, name string, changed bool) ui.Element {
	d := a.doc
	push := float32(0)
	if f.bumped {
		f.bumped, f.bumpedAt = false, c.Now()
	}
	if age := c.Now().Sub(f.bumpedAt); !f.bumpedAt.IsZero() && age < bumpHold {
		push = -4
		c.After(bumpHold - age)
	}
	lo, _ := d.limits(k)
	arrow := func(label string, icon *ui.SVG, delta int, on bool) ui.Element {
		b := button(c.Key(label), label, p.raised, p.hover).Width(28).Height(26).Disabled(!on)
		b.Children(func() {
			fg := p.text
			if !on {
				fg = p.muted
			}
			ui.Icon(c, icon).FontSize(14).TextColor(fg)
		})
		if b.Clicked() {
			a.step(k, delta)
		}
		return b
	}
	box := ui.Row(c).Width(102).Height(28).Shrink(0).Radius(6).Background(p.raised).Border(1, fieldBorder(p, f, changed))
	box.Children(func() {
		arrow("Menos "+name, iconMinus, -1, d.value(k) > lo || f.text != f.base).Radius(5, 0, 0, 5)
		ui.Box(c.Key("amount")).Width(44).Height(26).Shrink(0).AnimatePose(ui.Pose{Y: push}, bite).Children(func() {
			label := "Quantidade de " + name
			if k.hero != "" {
				label = "Campo " + name
			}
			a.numberInput(c, p, k, f, label, ui.Center, 26)
		})
		arrow("Mais "+name, iconPlus, 1, true).Radius(0, 5, 5, 0)
	})
	return box
}

// pooled são os atributos que os recursos e o cartão do nível já mostram.
var pooled = []string{"level", "exp", "hp", "mp", "sp", "tp", "mhp", "mmp", "maxhp", "max_hp", "maxmp", "max_mp", "maxsp", "max_sp"}

var shortNames = map[string]string{
	"mhp": "HP máx.", "maxhp": "HP máx.", "mmp": "MP máx.", "maxmp": "MP máx.", "maxsp": "SP máx.",
	"atk": "Ataque", "def": "Defesa", "mat": "Atq. mágico", "mdf": "Def. mágica", "agi": "Agilidade",
	"luk": "Sorte", "spi": "Espírito", "str": "Força", "dex": "Destreza", "int": "Inteligência",
}

var codes = map[string]string{"maxhp": "MHP", "maxmp": "MMP", "maxsp": "MSP"}

// attributeName devolve a sigla e o nome de um atributo.
func attributeName(s save.Stat) (code, name string) {
	key := strings.TrimSuffix(s.Key, "_plus")
	code, name = codes[key], shortNames[key]
	if code == "" {
		code = strings.ToUpper(key)
	}
	if name == "" {
		name = strings.TrimPrefix(s.Label, "Bônus ")
		r, size := utf8.DecodeRuneInString(name)
		name = string(unicode.ToUpper(r)) + name[size:]
	}
	return code, name
}

func (a *app) heroStats(c *ui.Context, p palette, hero save.Actor, width float32) {
	level, hasLevel := stat(hero, "level")
	exp, hasExp := stat(hero, "exp")
	var rest []save.Stat
	for _, s := range hero.Stats {
		if !slices.Contains(pooled, s.Key) {
			rest = append(rest, s)
		}
	}
	side := width >= 720 && (hasLevel || hasExp) && len(rest) > 0
	box := ui.Column(c).Shrink(0).Gap(16).AlignItems(ui.Stretch)
	if side {
		box.Row().AlignItems(ui.Start)
	}
	box.Children(func() {
		if hasLevel || hasExp {
			panel := card(c, p)
			if side {
				panel.Width(levelCard)
			}
			panel.Children(func() {
				heading(c, "Nível", 15)
				if hasLevel {
					a.levelRow(c, p, hero, level)
				}
				if hasExp {
					a.expRow(c, p, hero, exp)
				}
				if hasLevel {
					ui.Text(c, a.levelNote(hero, hasExp)).FontSize(12).TextColor(p.secondary)
				}
			})
		}
		if len(rest) == 0 {
			return
		}
		inner := width - 40
		if side {
			inner -= levelCard + 16
		}
		panel := card(c, p)
		if side {
			panel.Grow(1).Basis(0)
		}
		panel.Children(func() {
			plus := 0
			for _, s := range rest {
				if strings.HasSuffix(s.Key, "_plus") {
					plus++
				}
			}
			subtitle := "Valor gravado no save"
			switch {
			case plus == len(rest):
				subtitle = "Bônus gravado no save"
			case plus > 0:
				subtitle = "Bônus e valores gravados no save"
			}
			if slices.ContainsFunc(rest, func(s save.Stat) bool { return s.Base != nil }) {
				subtitle += " · total sem equipamento"
			}
			ui.Row(c).Gap(12).Children(func() {
				heading(c, "Atributos", 15).Grow(1)
				ui.Text(c, subtitle).FontSize(12).TextColor(p.muted).SingleLine().Shrink(1)
			})
			cols := 1
			if inner >= 440 {
				cols = 2
			}
			grid(c, len(rest), cols, func(i int) { a.attributeCard(c.Key(rest[i].Key), p, hero, rest[i]) })
		})
	})
}

func (a *app) levelRow(c *ui.Context, p palette, hero save.Actor, level save.Stat) {
	k := fieldKey{hero: hero.ID, id: level.Key}
	f := a.doc.field(k)
	was, changed := a.changedFrom(k)
	ui.Row(c).Height(28).Gap(10).Children(func() {
		a.revealField(k, a.stepper(c, p, k, f, "Nível", changed))
		if changed {
			ui.Text(c, "era "+number(was)).FontSize(12).TextColor(p.goldText).SingleLine()
		}
	})
	if f.problem != "" {
		ui.Text(c, f.problem).FontSize(12).TextColor(p.danger)
	}
}

func (a *app) expRow(c *ui.Context, p palette, hero save.Actor, exp save.Stat) {
	k := fieldKey{hero: hero.ID, id: exp.Key}
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Height(18).Children(func() {
			ui.Text(c, "EXP").FontSize(12).FontWeight(600).TextColor(p.secondary).Grow(1)
			if was, changed := a.changedFrom(k); changed {
				ui.Text(c, "era "+number(was)).FontSize(12).TextColor(p.goldText).SingleLine()
			}
		})
		ui.Row(c).Height(32).Children(func() { a.statField(c, p, k, "EXP") })
		if f := a.doc.fields[k]; f != nil && f.problem != "" {
			ui.Text(c, f.problem).FontSize(12).TextColor(p.danger)
		}
	})
}

// levelNote diz o que mudar o nível faz com a EXP neste save.
func (a *app) levelNote(hero save.Actor, hasExp bool) string {
	if !hasExp {
		return "O save não guarda a EXP deste herói: só o nível muda."
	}
	switch a.doc.engine {
	case "RPG Maker MV", "RPG Maker MZ", "RPG Maker MV/MZ", "RPG Maker VX Ace":
		// O máximo calculado só existe quando o banco conhece a classe.
		if _, ok := stat(hero, "mhp"); ok {
			return "Mudar o nível leva a EXP ao mínimo dele na curva da classe."
		}
		return "Sem a classe no banco do jogo, mudar o nível grava a EXP da curva padrão do editor, que pode não ser a do jogo."
	case "RPG Maker XP", "RPG Maker VX":
		if a.doc.expFollows {
			return "Mudar o nível leva a EXP ao mínimo dele na tabela do próprio save."
		}
	}
	return "Mudar o nível não altera a EXP."
}

func (a *app) attributeCard(c *ui.Context, p palette, hero save.Actor, s save.Stat) {
	k := fieldKey{hero: hero.ID, id: s.Key}
	f := a.doc.field(k)
	was, changed := a.changedFrom(k)
	code, name := attributeName(s)
	var notes []string
	color := p.muted
	if changed {
		notes, color = append(notes, "era "+number(was)), p.goldText
	}
	if s.Base != nil {
		notes = append(notes, "total "+number(*s.Base+s.Value))
	}
	note := strings.Join(notes, " · ")
	if f.problem != "" {
		note, color = f.problem, p.danger
	}
	border := p.border
	if changed {
		border = p.goldText
	}
	box := ui.Row(c).Height(56).Padding(0, 10, 0, 12).Gap(8).Radius(8).Background(p.raised).Border(1, border)
	box.Children(func() {
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, code).FontSize(12).FontWeight(600)
				ui.Text(c, name).FontSize(12).TextColor(p.secondary).SingleLine().Shrink(1).Tooltip(s.Label)
			})
			if note == "" {
				return
			}
			line := ui.Text(c, note).FontSize(11).LineHeight(1.2).TextColor(color).MaxLines(2)
			if f.problem != "" {
				line.Tooltip(note)
			}
		})
		a.stepper(c, p, k, f, s.Label, changed)
	})
	a.revealField(k, box)
}

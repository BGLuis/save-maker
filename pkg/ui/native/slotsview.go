package native

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

const (
	slotRow  = 57
	slotHead = 40
	// sidePanel é a largura da janela a partir da qual a prévia cabe ao lado.
	sidePanel = 1000
	// widePanel é a largura do conteúdo a partir da qual o painel é o largo.
	widePanel = 1000
)

type slotsState struct {
	selected string // o save cuja prévia está na tela
	list     ui.ListState
	focus    bool // levar o foco à linha selecionada
	copying  bool
	wanted   string // o jogo que se pediu para abrir direto nos saves
}

// scanSlots relê os saves do jogo aberto.
func (a *app) scanSlots() {
	if a.info == nil {
		return
	}
	root := a.info.Root
	a.later(func() func() {
		slots := library.Slots(root)
		return func() {
			if a.info != nil && a.info.Root == root {
				a.slots, a.info.Saves = slots, len(slots)
			}
		}
	})
}

// selectedSlot é a linha da prévia; sem escolha, o save aberto ou o mais novo.
func (a *app) selectedSlot() int {
	if i := slices.IndexFunc(a.slots, func(s library.Slot) bool { return s.Path == a.saves.selected }); i >= 0 {
		return i
	}
	best := 0
	for i, s := range a.slots {
		if a.doc != nil && s.Path == a.doc.f.Path {
			best = i
			break
		}
		if s.Modified.After(a.slots[best].Modified) {
			best = i
		}
	}
	a.saves.selected = a.slots[best].Path
	return best
}

// slotsScreen mostra os saves do jogo aberto e a prévia de um deles.
func (a *app) slotsScreen(c *ui.Context, p palette) {
	a.visit()
	if a.info == nil || len(a.slots) == 0 {
		ui.Column(c).Grow(1).Basis(0).Center().Padding(24).Children(func() {
			ui.Text(c, "Este jogo não tem saves na pasta.").TextColor(p.secondary).TextAlign(ui.Center)
		})
		return
	}
	a.slotKeys(c)
	width, _ := c.Size()
	if width < sidePanel {
		ui.Scroll(c).Grow(1).Basis(0).Children(func() {
			ui.Column(c).Shrink(0).Padding(16).Gap(12).AlignItems(ui.Stretch).Children(func() {
				content := width - sidebarWidth - 32
				a.slotsHeader(c, p, content)
				a.slotTable(c, p, content).Height(float32(slotHead + min(len(a.slots), 3)*slotRow + 2)).Shrink(0)
				a.slotPanel(c, p, false)
			})
		})
		return
	}
	content := width - sidebarWidth - 2*28
	panel := float32(300)
	if content >= widePanel {
		panel = 380
	}
	ui.Row(c).Grow(1).Basis(0).Padding(24, 28).Gap(16).AlignItems(ui.Stretch).Children(func() {
		table := content - panel - 16
		ui.Column(c).Grow(1).Basis(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
			a.slotsHeader(c, p, table)
			a.slotTable(c, p, table).Grow(1).Basis(0)
		})
		ui.Column(c).Width(panel).Shrink(0).AlignItems(ui.Stretch).Children(func() { a.slotPanel(c, p, true) })
	})
}

// slotKeys move a seleção com as setas. Enter abre; com o foco numa linha, o
// próprio botão o recebe.
func (a *app) slotKeys(c *ui.Context) {
	v := &a.saves
	i := a.selectedSlot()
	to := i
	if c.Shortcut(0, ui.KeyDown) {
		to = min(i+1, len(a.slots)-1)
	}
	if c.Shortcut(0, ui.KeyUp) {
		to = max(i-1, 0)
	}
	if to != i {
		v.selected, v.focus = a.slots[to].Path, true
		v.list.ScrollIntoView(to)
	}
	if c.Shortcut(0, ui.KeyEnter) {
		a.open(v.selected)
	}
}

func (a *app) slotsHeader(c *ui.Context, p palette, width float32) {
	g, known := a.lib.Games[a.info.Root]
	title := a.info.Title
	if known {
		title = g.Title
	}
	dir := filepath.Dir(a.slots[0].Path)
	home, _ := os.UserHomeDir()
	total, items, loading, never := 0, 0, false, 0
	for _, s := range a.slots {
		if a.slotStatus(s) == newSlot {
			never++
		}
		data := a.preview(s)
		if data == nil {
			loading = true
			continue
		}
		items = max(items, data.catalog)
		n, _ := seconds(data.playtime)
		total += n
	}
	count := number(len(a.slots)) + plural(len(a.slots), " save", " saves")
	if never > 0 {
		count += " · " + number(never) + plural(never, " nunca aberto", " nunca abertos")
	}
	card(c, p).Children(func() {
		ui.Row(c).Gap(12).Children(func() {
			chip(c, iconGamepad, 40, over(p.raised, p.goldSubtle), p.goldText)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					heading(c, library.Printable(title), 15).SingleLine().Shrink(1)
					if a.info.Engine != "" {
						pill(c, shortEngine(a.info.Engine), p.goldSubtle, p.goldText)
					}
				})
				ui.Text(c, library.Printable(tilde(dir, home))).Font(mono).FontSize(11).TextColor(p.muted).SingleLine().
					Tooltip(library.Printable(dir))
			})
			if width >= 620 {
				ui.Text(c, count).FontSize(12).TextColor(p.secondary).SingleLine()
			}
			var open ui.Element
			if width >= 620 {
				open = outlineButton(c, p, "Abrir pasta", iconFolder).Shrink(0)
			} else {
				open = iconButton(c, p, "Abrir pasta", "Abrir pasta", iconFolder)
			}
			if open.Clicked() {
				a.openFolder(dir)
			}
		})
		banco, aberto := "BANCO DE DADOS", "ÚLTIMO ABERTO"
		if width < 620 {
			banco, aberto = "BANCO", "ABERTO"
		}
		spent, database, opened := hours(total), "não encontrado", "—"
		if loading {
			spent, database = "…", "…"
		}
		if items > 0 {
			database = number(items) + plural(items, " item", " itens")
		}
		if g.LastOpened > 0 {
			opened = ago(c.Now(), time.UnixMilli(int64(g.LastOpened*1000)))
		}
		ui.Row(c).Gap(12).Children(func() {
			for _, stat := range [][2]string{{"SAVES", number(len(a.slots))}, {"TEMPO TOTAL", spent}, {banco, database}, {aberto, opened}} {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(0, 0, 0, 10).Gap(4).BorderWidth(0, 0, 0, 1).BorderColor(p.border).Children(func() {
					ui.Text(c, stat[0]).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted).SingleLine()
					ui.Text(c, stat[1]).Font(mono).FontSize(13).SingleLine()
				})
			}
		})
	})
}

// slotCols diz quais colunas cabem na tabela.
type slotCols struct{ heroes, gold, date bool }

func (a *app) slotTable(c *ui.Context, p palette, width float32) ui.Element {
	v := &a.saves
	cols := slotCols{heroes: width >= 560, gold: width >= 390, date: width >= 660}
	table := ui.Column(c).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch)
	table.Children(func() {
		ui.Row(c).Height(slotHead).Shrink(0).Padding(0, 16).Gap(12).Radius(11, 11, 0, 0).Background(p.raised).Children(func() {
			slotCells(c, cols, func(label string, column ui.Element) {
				column.Children(func() {
					ui.Text(c, label).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted).SingleLine()
				})
			})
		})
		v.list.Key = func(i int) any { return a.slots[i].Path }
		v.list.KeepOffset = true
		ui.List(c, &v.list, len(a.slots), func(i int) { a.slotLine(c, p, a.slots[i], cols) }).Grow(1).Basis(0)
	})
	return table
}

// slotCells monta as colunas, iguais no cabeçalho e nas linhas.
func slotCells(c *ui.Context, cols slotCols, fill func(label string, column ui.Element)) {
	column := func(width float32) ui.Element {
		e := ui.Column(c.Key(width)).Shrink(0).Gap(1)
		if width == 0 {
			return e.Grow(1).Basis(0).MinWidth(0)
		}
		return e.Width(width)
	}
	if cols.heroes {
		fill("SLOT", column(124))
		fill("HERÓIS", column(0))
	} else {
		fill("SLOT", column(0))
	}
	fill("TEMPO", column(64))
	if cols.gold {
		fill("OURO", column(84))
	}
	if cols.date {
		fill("SALVO EM", column(88))
	}
	fill("STATUS", column(116))
}

func (a *app) slotLine(c *ui.Context, p palette, s library.Slot, cols slotCols) {
	v := &a.saves
	data := a.preview(s)
	status := a.slotStatus(s)
	selected := s.Path == v.selected
	bg := p.surface
	switch {
	case selected:
		bg = over(p.surface, p.goldSubtle)
	case status == openSlot:
		bg = p.raised
	}
	name := library.Printable(s.Filename)
	row := button(c.Key(s.Path), name+", "+slotTitle(s), bg, over(bg, p.text.Alpha(0.06))).Height(slotRow).Padding(0, 16).Gap(12).
		Justify(ui.Start).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Checked(selected)
	if selected && v.focus {
		v.focus = false
		row.Focus()
	}
	switch {
	case row.DoubleClicked():
		a.open(s.Path)
	case row.Clicked():
		v.selected = s.Path
		// Enter ou Espaço na linha.
		if row.FocusVisible() {
			a.open(s.Path)
		}
	}
	heroes, spent, gold := "Lendo…", "…", "…"
	switch {
	case data == nil:
	case data.failed:
		heroes, spent, gold = data.failure(), "—", "—"
	default:
		heroes, spent, gold = data.names(), data.time(), data.money()
	}
	row.Children(func() {
		slotCells(c, cols, func(label string, column ui.Element) {
			column.Children(func() {
				switch label {
				case "SLOT":
					ui.Text(c, slotTitle(s)).FontWeight(500).SingleLine()
					line := name
					if !cols.heroes && data != nil && data.failed {
						line = heroes
					}
					ui.Text(c, line).Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
				case "HERÓIS":
					color := p.secondary
					if data != nil && data.failed && !data.locked {
						color = p.danger
					}
					ui.Text(c, heroes).FontSize(13).TextColor(color).SingleLine().Tooltip(heroes)
				case "TEMPO":
					ui.Text(c, spent).Font(mono).FontSize(13).SingleLine()
				case "OURO":
					ui.Text(c, gold).Font(mono).FontSize(13).TextColor(p.goldText).SingleLine()
				case "SALVO EM":
					ui.Text(c, shortDate(c.Now(), s.Modified)).FontSize(12).TextColor(p.secondary).SingleLine()
				case "STATUS":
					ui.Column(c).Gap(2).AlignItems(ui.Start).Children(func() {
						if status == seenSlot {
							ui.Text(c, "—").TextColor(p.muted)
						}
						statusPills(c, p, status, s.Backup)
					})
				}
			})
		})
	})
}

func inventoryLine(owned map[gamedb.Kind]int) string {
	words := map[gamedb.Kind][2]string{
		gamedb.Items: {" item", " itens"}, gamedb.Weapons: {" arma", " armas"}, gamedb.Armors: {" armadura", " armaduras"},
	}
	var parts []string
	for _, kind := range gamedb.Kinds {
		if n, ok := owned[kind]; ok {
			parts = append(parts, number(n)+plural(n, words[kind][0], words[kind][1]))
		}
	}
	return strings.Join(parts, " · ")
}

// slotPanel é a prévia do save selecionado; com fill, ocupa a altura da tela e
// rola por dentro, com os botões sempre à vista.
func (a *app) slotPanel(c *ui.Context, p palette, fill bool) {
	s := a.slots[a.selectedSlot()]
	data := a.preview(s)
	panel := ui.Column(c).Shrink(0).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch)
	if fill {
		panel.Grow(1).Basis(0)
	}
	panel.Children(func() {
		info := func() {
			ui.Column(c).Shrink(0).Padding(16, 16, 8, 16).Gap(10).AlignItems(ui.Stretch).Children(func() { a.slotDetail(c, p, s, data) })
		}
		if fill {
			// A chave faz a rolagem voltar ao topo em outro save.
			ui.Scroll(c.Key(s.Path)).Grow(1).Basis(0).Children(info)
		} else {
			info()
		}
		a.slotActions(c, p, s)
	})
}

func (a *app) slotDetail(c *ui.Context, p palette, s library.Slot, data *summary) {
	ui.Row(c).Wrap().Gap(8).Children(func() {
		ui.Icon(c, iconEye).FontSize(16).TextColor(p.goldText)
		ui.Text(c, "PRÉ-VISUALIZAÇÃO").FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.goldText).SingleLine().Grow(1)
		statusPills(c, p, a.slotStatus(s), s.Backup)
	})
	heading(c, slotTitle(s), 20).SingleLine()
	ui.Text(c, library.Printable(s.Filename)+" · salvo "+s.Modified.Format("02/01 às 15:04")).Font(mono).FontSize(11).TextColor(p.muted).MaxLines(2)
	switch {
	case data == nil:
		ui.Text(c, "Lendo o save…").FontSize(13).TextColor(p.muted)
		return
	case data.locked:
		ui.Text(c, "Este save tem senha. Abra-o para informá-la.").FontSize(13).TextColor(p.secondary)
		return
	case data.failed:
		ui.Text(c, "Não consegui ler este save. O arquivo continua como estava.").FontSize(13).TextColor(p.danger)
		return
	}
	steps, gold := "—", "—"
	if data.hasGold {
		gold = number(data.gold)
	}
	if data.playtime != "" || data.steps > 0 {
		steps = number(data.steps)
	}
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Stretch).Children(func() {
		for _, tile := range []struct {
			label, value string
			color        ui.Color
		}{{"TEMPO", data.time(), p.text}, {"OURO", gold, p.goldText}, {"PASSOS", steps, p.text}} {
			ui.Column(c).Grow(1).Shrink(0).Padding(8, 8).Gap(4).Radius(8).Background(p.raised).Children(func() {
				ui.Text(c, tile.label).FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted).SingleLine()
				ui.Text(c, tile.value).Font(mono).FontSize(13).TextColor(tile.color).SingleLine()
			})
		}
	})
	if len(data.party) > 0 {
		ui.Text(c, "GRUPO").FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted)
	}
	for _, m := range data.party {
		ui.Row(c).Gap(10).Children(func() {
			avatar(c, m.name, 28, 11, p.raised, p.text)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
				ui.Text(c, m.name).FontSize(13).FontWeight(500).SingleLine()
				if m.hasHP && m.hasMax && m.maxHP > 0 {
					bar(c, p, "HP de "+m.name, p.hp, 3, m.hp, m.maxHP)
				}
			})
			if m.hasLevel {
				ui.Text(c, "Nv "+number(m.level)).Font(mono).FontSize(11).TextColor(p.muted).SingleLine()
			}
		})
	}
	if len(data.owned) > 0 {
		ui.Row(c).Gap(8).Wrap().Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "Inventário").FontSize(12).TextColor(p.muted)
			ui.Text(c, inventoryLine(data.owned)).FontSize(12)
		})
	}
	message, color := "Banco do jogo não encontrado: os nomes podem ser genéricos.", p.muted
	if data.catalog > 0 {
		message, color = "Nomes tirados do banco de dados deste jogo.", p.success
	}
	ui.Text(c, message).FontSize(12).TextColor(color)
}

func (a *app) slotActions(c *ui.Context, p palette, s library.Slot) {
	ui.Column(c).Shrink(0).Padding(8, 16, 16, 16).Gap(8).AlignItems(ui.Stretch).Children(func() {
		if d := a.doc; d != nil && d.unsaved() {
			warning := d.name + " tem alterações não salvas. Ao abrir outro save você poderá salvar, descartar ou cancelar."
			if d.f.Path == s.Path {
				warning = "Há alterações não salvas: a prévia mostra o que está gravado no disco."
			}
			ui.Row(c).Padding(8, 10).Gap(8).Radius(8).Background(over(p.surface, p.goldSubtle)).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, iconSave).FontSize(14).TextColor(p.goldText)
				ui.Text(c, warning).FontSize(12).TextColor(p.goldText).Grow(1).Shrink(1)
			})
		}
		edit := button(c, "Abrir no editor", p.gold, p.gold).Height(36).Gap(8).Radius(8).Justify(ui.Center).TextColor(p.onGold)
		edit.Children(func() {
			ui.Icon(c, iconFolder).FontSize(16)
			ui.Text(c, "Abrir no editor").FontWeight(600)
		})
		if edit.Clicked() {
			a.open(s.Path)
		}
		duplicate := "Criar cópia"
		if library.DuplicatesAsSlot(s.Filename) {
			duplicate = "Duplicar slot"
		}
		pair := ui.Row(c).Gap(8).AlignItems(ui.Stretch)
		// No painel estreito os dois rótulos não cabem lado a lado.
		if width, _ := c.Size(); width >= sidePanel && width-sidebarWidth-2*28 < widePanel {
			pair.Column()
		}
		pair.Children(func() {
			if outlineButton(c, p, duplicate, iconCopy).Grow(1).Justify(ui.Center).Clicked() {
				a.duplicate(s)
			}
			if outlineButton(c, p, "Mostrar na pasta", iconFolder).Grow(1).Justify(ui.Center).Clicked() {
				a.openFolder(filepath.Dir(s.Path))
			}
		})
		if !library.DuplicatesAsSlot(s.Filename) {
			ui.Text(c, "A cópia é uma reserva: o jogo não a mostra como um slot.").FontSize(11).TextColor(p.muted)
		}
	})
}

// duplicate copia o save para um nome livre; o original não é tocado.
func (a *app) duplicate(s library.Slot) {
	if a.saves.copying {
		return
	}
	a.saves.copying = true
	a.later(func() func() {
		dst, slot, err := library.Duplicate(s.Path)
		return func() {
			a.saves.copying = false
			name := library.Printable(filepath.Base(dst))
			switch {
			case err != nil:
				a.notice = "Não consegui copiar: " + library.Printable(err.Error())
				return
			case slot:
				a.notice = "Slot duplicado em " + name + "."
			default:
				a.notice = "Cópia criada: " + name + ". O jogo não a mostra como um slot."
			}
			a.scanSlots()
		}
	})
}

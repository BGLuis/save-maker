package native

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	byRecent = iota
	byTitle
	byEngine
)

const (
	moreTile = 88
	// maxNeighbors é quantas sugestões aparecem de uma vez.
	maxNeighbors = 3
)

// gameFiles é o que a última varredura achou na pasta de um jogo.
type gameFiles struct {
	missing bool
	slots   []library.Slot
}

type neighbor struct {
	library.Game
	saves int
}

// shelfOrder guarda a ordem dos jogos na tela. Renomear ou abrir um jogo não a
// refaz: nada muda de lugar sob o ponteiro.
type shelfOrder struct {
	built  bool
	by     int
	filter string
	games  int
	paths  []string
}

type libraryState struct {
	filter    string
	by        int
	mark      slidingMark
	order     shelfOrder
	open      map[string]bool
	files     map[string]gameFiles
	neighbors []neighbor
	ignored   map[string]bool
	scan      uint64
	scanning  bool

	renaming, title, problem string // o jogo sendo renomeado
}

// scanLibrary procura no disco os saves de cada jogo e os jogos vizinhos. O que
// está na tela fica até a resposta chegar.
func (a *app) scanLibrary() {
	v := &a.shelf
	v.scan++
	v.scanning = true
	id := v.scan
	// Cópias: a biblioteca só é tocada na thread da janela.
	games, recent := maps.Clone(a.lib.Games), slices.Clone(a.lib.Recent)
	a.later(func() func() {
		files := map[string]gameFiles{}
		for path := range games {
			files[path] = scanGame(path, recent)
		}
		var found []neighbor
		for _, g := range (&library.Library{Games: games}).Neighbors() {
			found = append(found, neighbor{g, len(library.Slots(g.Path))})
		}
		return func() {
			if id == v.scan {
				v.files, v.neighbors, v.scanning = files, found, false
			}
		}
	})
}

func scanGame(path string, recent []library.Recent) gameFiles {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return gameFiles{missing: true}
	}
	out := gameFiles{slots: library.Slots(path)}
	// Um save sem número no nome só é conhecido por já ter sido aberto.
	for _, r := range recent {
		if library.GameDir(filepath.Dir(r.Path)) != path ||
			slices.ContainsFunc(out.slots, func(s library.Slot) bool { return s.Path == r.Path }) {
			continue
		}
		if info, err := os.Stat(r.Path); err == nil && !info.IsDir() {
			_, err = os.Stat(r.Path + ".bak")
			out.slots = append(out.slots, library.Slot{Path: r.Path, Filename: filepath.Base(r.Path), Modified: info.ModTime(), Backup: err == nil})
		}
	}
	return out
}

// shelfPaths devolve os jogos que o filtro deixa passar, na ordem escolhida.
func (a *app) shelfPaths() []string {
	v := &a.shelf
	o := &v.order
	if o.built && o.by == v.by && o.filter == v.filter && o.games == len(a.lib.Games) {
		return o.paths
	}
	games := a.lib.Sorted()
	if v.open == nil {
		v.open = map[string]bool{}
		if len(games) > 0 {
			v.open[games[0].Path] = true
		}
	}
	switch v.by {
	case byTitle:
		slices.SortStableFunc(games, func(x, y library.Game) int { return strings.Compare(fold(x.Title), fold(y.Title)) })
	case byEngine:
		slices.SortStableFunc(games, func(x, y library.Game) int {
			return cmp.Or(strings.Compare(x.Engine, y.Engine), strings.Compare(fold(x.Title), fold(y.Title)))
		})
	}
	want := fold(strings.TrimSpace(v.filter))
	*o = shelfOrder{built: true, by: v.by, filter: v.filter, games: len(a.lib.Games)}
	for _, g := range games {
		if want == "" || strings.Contains(fold(g.Title+"\n"+g.Engine+"\n"+g.Path), want) {
			o.paths = append(o.paths, g.Path)
		}
	}
	return o.paths
}

func (a *app) libraryScreen(c *ui.Context, p palette) {
	a.visit()
	v := &a.shelf
	width, _ := c.Size()
	content := width - sidebarWidth - 2*28
	paths := a.shelfPaths()
	// Um jogo registrado depois da varredura ainda não tem os saves dele.
	for _, path := range paths {
		if _, ok := v.files[path]; !ok && !v.scanning {
			a.scanLibrary()
		}
	}
	ui.Column(c).Shrink(0).Padding(24, 28).Gap(16).AlignItems(ui.Stretch).Children(func() {
		a.shelfToolbar(c, p, content)
		home, _ := os.UserHomeDir()
		for i, path := range paths {
			g, ok := a.lib.Games[path]
			if !ok {
				continue
			}
			a.gameEntry(c.Key(path), p, g, home, content, i)
		}
		switch {
		case len(a.lib.Games) == 0:
			shelfEmpty(c, p, "A biblioteca está vazia.", "Solte um jogo na janela ou use “Adicionar jogo”. Jogos com saves aparecem aqui.")
		case len(paths) == 0:
			shelfEmpty(c, p, "Nenhum jogo bate com o filtro.", "Procure por parte do nome, do motor ou da pasta.")
		}
		a.neighborCards(c, p, home)
	})
}

func shelfEmpty(c *ui.Context, p palette, title, hint string) {
	ui.Column(c).Shrink(0).Padding(40, 24).Gap(6).AlignItems(ui.Center).Radius(12).Background(p.surface).Border(1, p.border).Children(func() {
		ui.Text(c, title).FontWeight(500).TextAlign(ui.Center)
		ui.Text(c, hint).FontSize(12).TextColor(p.muted).TextAlign(ui.Center)
	})
}

// counts resume a biblioteca, com os saves da última varredura.
func (a *app) counts() string {
	saves := 0
	for path := range a.lib.Games {
		saves += len(a.shelf.files[path].slots)
	}
	games := len(a.lib.Games)
	return number(games) + plural(games, " jogo", " jogos") + " · " + number(saves) + plural(saves, " save", " saves")
}

func (a *app) shelfToolbar(c *ui.Context, p palette, width float32) {
	v := &a.shelf
	summary := func() {
		ui.Text(c, a.counts()).FontSize(13).TextColor(p.secondary).SingleLine().Shrink(1)
	}
	find := func() {
		ui.Row(c).Grow(1).Shrink(1).MaxWidth(260).Height(36).Padding(0, 12).Gap(8).Radius(8).Background(p.raised).Border(1, p.border).Children(func() {
			ui.Icon(c, iconSearch).FontSize(16).TextColor(p.muted)
			ui.TextInputBase(c, &v.filter).Label("Filtrar jogos").Placeholder("Filtrar jogos…").Grow(1).Shrink(1)
		})
		names := []string{"Recentes", "Nome", "Motor"}
		seg := ui.SegmentedBase(c, &v.by, len(names))
		seg.Track.Height(36).Shrink(0).Padding(3).Gap(2).Radius(8).Background(p.surface).Border(1, p.border).Label("Ordem")
		seg.Track.Children(func() {
			for i, name := range names {
				s := seg.Segment(i).Height(28).Padding(0, 12).Radius(6).Cursor(ui.CursorPointer).Label(name)
				fg := p.secondary
				if i == v.by {
					fg = p.text
					slide := !c.Preferences().ReduceMotion
					s.Draw(func(pt *ui.Painter, r ui.Rect) { v.mark.paint(pt, r, name, p.hover, 6, slide) })
				}
				s.Children(func() { ui.Text(c, name).FontSize(13).FontWeight(500).TextColor(fg) })
			}
		})
	}
	buttons := func() {
		if outlineButton(c, p, "Atualizar", iconRefresh).Shrink(0).Clicked() {
			a.forgetPreviews()
			a.scanLibrary()
		}
		if outlineButton(c, p, "Adicionar jogo", iconPlus).Shrink(0).Clicked() {
			a.pick(a.svc.PickFolder)
		}
	}
	if width >= 820 {
		ui.Row(c).Shrink(0).Gap(12).Children(func() {
			summary()
			ui.Spacer(c)
			find()
			buttons()
		})
		return
	}
	ui.Row(c).Shrink(0).Gap(12).Children(func() {
		summary()
		ui.Spacer(c)
		buttons()
	})
	ui.Row(c).Shrink(0).Gap(12).Children(find)
}

func shortEngine(engine string) string {
	return strings.Replace(library.Printable(engine), "RPG Maker VX", "VX", 1)
}

// openedAgo diz quando o jogo foi aberto pela última vez.
func openedAgo(now time.Time, g library.Game) string {
	if g.LastOpened == 0 {
		return "nunca aberto"
	}
	return "aberto " + ago(now, time.UnixMilli(int64(g.LastOpened*1000)))
}

func iconButton(c *ui.Context, p palette, label, tip string, icon *ui.SVG) ui.Element {
	b := button(c.Key(label), label, p.surface, p.hover).Size(32, 32).Shrink(0).Radius(8).Justify(ui.Center).Tooltip(tip)
	b.Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(p.secondary) })
	return b
}

// gameEntry é o cartão de um jogo, com os saves dele quando aberto.
func (a *app) gameEntry(c *ui.Context, p palette, g library.Game, home string, width float32, index int) {
	v := &a.shelf
	files, scanned := v.files[g.Path]
	name := library.Printable(g.Title)
	open := v.open[g.Path]
	wide := width >= 700
	where := g.SaveDir
	if where == "" {
		where = g.Path
	}
	count := "procurando saves…"
	switch {
	case files.missing:
		count = "pasta não encontrada"
	case scanned:
		count = number(len(files.slots)) + plural(len(files.slots), " save", " saves") + " · " + openedAgo(c.Now(), g)
	}
	ui.Column(c).Shrink(0).Padding(14, 16).Gap(12).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			label, icon := "Mostrar os saves de "+name, iconRight
			if open {
				label, icon = "Recolher "+name, iconChevron
			}
			chevron := button(c.Key("toggle"), label, p.surface, p.hover).Size(28, 28).Shrink(0).Radius(6).Justify(ui.Center).Expanded(open)
			chevron.Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(p.secondary) })
			if chevron.Clicked() {
				v.open[g.Path] = !open
			}
			if wide {
				chip(c, iconGamepad, 40, over(p.raised, p.goldSubtle), p.goldText)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				title := func() { heading(c, name, 15).SingleLine().Shrink(1) }
				engine := func() {
					if g.Engine != "" {
						pill(c, shortEngine(g.Engine), p.goldSubtle, p.goldText)
					}
				}
				line := library.Printable(tilde(where, home))
				if wide {
					ui.Row(c).Gap(8).Children(func() {
						title()
						engine()
					})
				} else {
					// Sem largura, o nome fica com a linha toda.
					title()
					ui.Row(c).Gap(8).Children(func() {
						engine()
						ui.Text(c, count).FontSize(12).TextColor(p.secondary).SingleLine().Shrink(1)
					})
				}
				ui.Text(c, line).Font(mono).FontSize(11).TextColor(p.muted).SingleLine().Tooltip(library.Printable(where))
			})
			if wide {
				ui.Text(c, count).FontSize(12).TextColor(p.secondary).SingleLine().Shrink(0)
			}
			rename := iconButton(c, p, "Renomear "+name, "Renomear", iconPencil)
			if rename.Clicked() {
				v.renaming, v.title, v.problem = g.Path, g.Title, ""
			}
			a.renamePanel(c, p, rename, g.Path)
			if iconButton(c, p, "Tirar "+name+" da biblioteca", "Tirar da biblioteca", iconClose).Clicked() {
				a.removeGame(g)
			}
			action := "Abrir jogo"
			if !wide {
				action = "Abrir"
			}
			if outlineButton(c, p, action, iconGamepad).Shrink(0).Label("Abrir o jogo " + name).Disabled(files.missing).Clicked() {
				a.open(g.Path)
			}
		})
		switch {
		case !open:
		case files.missing:
			ui.Text(c, "A pasta deste jogo não está mais aqui: foi movida, apagada ou o disco não está conectado.").
				FontSize(13).TextColor(p.danger)
		case !scanned:
			// A altura dos cartões, para nada pular quando eles chegarem.
			ui.Column(c).Height(slotCardHeight).Center().Children(func() {
				ui.Text(c, "Procurando saves…").FontSize(12).TextColor(p.muted)
			})
		case len(files.slots) == 0:
			ui.Text(c, "Nenhum save encontrado na pasta do jogo.").FontSize(13).TextColor(p.secondary)
		default:
			a.shelfSlots(c, p, g, files.slots, width-32)
		}
	})
}

// shelfSlots é a fileira de cartões; o que não cabe fica em "ver todos".
func (a *app) shelfSlots(c *ui.Context, p palette, g library.Game, slots []library.Slot, width float32) {
	cols := slotColumns(width)
	rest := 0
	if len(slots) > cols {
		cols = slotColumns(width - moreTile - 12)
		rest = len(slots) - cols
	}
	ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		for i := range cols {
			ui.Column(c.Key(i)).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				if i < len(slots) {
					s := slots[i]
					a.slotCard(c, p, s, library.Printable(s.Filename)+", "+slotTitle(s)+" de "+library.Printable(g.Title))
				}
			})
		}
		if rest == 0 {
			return
		}
		all := button(c.Key("all"), "Ver todos os saves de "+library.Printable(g.Title), p.raised, p.hover).Width(moreTile).Shrink(0).
			Column().Justify(ui.Center).Gap(4).Radius(12)
		all.Children(func() {
			heading(c, "+"+number(rest), 20)
			ui.Text(c, "ver todos").FontSize(12).TextColor(p.secondary).SingleLine()
		})
		if all.Clicked() {
			a.showSaves(g.Path)
		}
	})
}

// showSaves abre o jogo direto na lista de saves dele.
func (a *app) showSaves(path string) {
	if a.info != nil && a.info.Root == path {
		a.screen = slotsView
		return
	}
	a.saves.wanted = path
	a.open(path)
}

func (a *app) renamePanel(c *ui.Context, p palette, anchor ui.Element, path string) {
	v := &a.shelf
	open := v.renaming == path
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		panelStyle(panel, p)
		submit := panelInput(c, p, "Nome do jogo", &v.title, true)
		panelError(c, p, v.problem)
		if outlineButton(c, p, "Renomear", nil).Clicked() || submit {
			a.renameGame(path, v.title)
		}
	})
	if !open && v.renaming == path {
		v.renaming = ""
	}
}

func (a *app) renameGame(path, title string) {
	v := &a.shelf
	if strings.TrimSpace(title) == "" {
		v.problem = "Digite um nome."
		return
	}
	v.renaming = ""
	if err := a.lib.Rename(path, title); err != nil {
		a.notice = "Não consegui renomear: " + library.Printable(err.Error())
	}
}

func (a *app) removeGame(g library.Game) {
	if a.asking {
		return
	}
	a.ask(mygo.MessageOptions{
		Message: "Tirar “" + library.Printable(g.Title) + "” da biblioteca? Nenhum arquivo do jogo é apagado.",
		Buttons: []string{"Tirar da biblioteca", "Cancelar"}, CancelButton: 1,
	}, func(choice int) {
		if choice != 0 {
			return
		}
		if err := a.lib.Remove(g.Path); err != nil {
			a.notice = "Não consegui tirar da biblioteca: " + library.Printable(err.Error())
		}
	})
}

func (a *app) neighborCards(c *ui.Context, p palette, home string) {
	v := &a.shelf
	games := a.lib.Sorted()
	shown := 0
	for _, n := range v.neighbors {
		if _, known := a.lib.Games[n.Path]; known || v.ignored[n.Path] || shown == maxNeighbors {
			continue
		}
		i := slices.IndexFunc(games, func(g library.Game) bool { return filepath.Dir(g.Path) == filepath.Dir(n.Path) })
		if i < 0 {
			continue
		}
		shown++
		name := library.Printable(n.Title)
		ui.Row(c.Key("near/"+n.Path)).Shrink(0).Padding(14, 16).Gap(12).Radius(12).Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.StrokeDashed(r, p.borderStrong, 12, 1)
		}).Children(func() {
			chip(c, iconStar, 32, over(p.raised, p.goldSubtle), p.goldText)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, "Outro jogo encontrado ao lado de "+library.Printable(games[i].Title)).FontWeight(500).MaxLines(2)
				line := name + " · " + number(n.saves) + plural(n.saves, " save", " saves") + " · " + library.Printable(tilde(n.Path, home))
				ui.Text(c, line).Font(mono).FontSize(11).TextColor(p.muted).SingleLine().Tooltip(library.Printable(n.Path))
			})
			if outlineButton(c, p, "Ignorar", nil).Shrink(0).Label("Ignorar " + name).Clicked() {
				if v.ignored == nil {
					v.ignored = map[string]bool{}
				}
				v.ignored[n.Path] = true
			}
			if outlineButton(c, p, "Abrir", iconFolder).Shrink(0).Label("Abrir " + name).Clicked() {
				a.open(n.Path)
			}
		})
	}
}

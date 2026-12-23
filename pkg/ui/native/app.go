// Package native é a janela do Save Maker desenhada pelo próprio MyGo, sem
// webview. Ainda é experimental: do save, edita o que a visão geral, os personagens e o inventário mostram.
package native

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/BGLuis/save-maker/pkg/ui/desktop"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// screen é a tela em exibição. Trocar de tela não fecha o jogo nem o save.
type screen int

const (
	startView screen = iota
	libraryView
	gameView
	slotsView
	saveView
	charactersView
	inventoryView
	switchesView
	treeView
)

// mouth é o que a boca faz depois de receber um arquivo.
type mouth int

const (
	resting   mouth = iota
	tasting         // aberta, até saber o que é o arquivo
	biting          // fechou num jogo ou save, que vai para a tela
	swallowed       // a tela nova apareceu
	spitting        // não é de jogo
	chomping        // mordida de um trabalho que terminou
)

const (
	biteHold    = 230 * time.Millisecond
	swallowHold = 300 * time.Millisecond
	spitBite    = 200 * time.Millisecond
	spitOpen    = 320 * time.Millisecond
)

type app struct {
	lib          *library.Library
	svc          *desktop.Service
	settingsPath string
	settings     settings
	colors       fade

	// post roda fn na thread da janela.
	post func(fn func())
	// quiet faz o mesmo para as leituras de later.
	quiet    func(fn func())
	openPath func(path string) error
	// message e saveDialog bloqueiam até a resposta: chame fora da thread da janela.
	message    func(mygo.MessageOptions) (button int, err error)
	saveDialog func(title, path string) (string, error)
	// jsonDialog escolhe o JSON a importar; bloqueia como os acima.
	jsonDialog func() (string, error)

	job job

	screen   screen
	info     *gameinfo.Info // o jogo aberto
	slots    []library.Slot // os saves dele
	doc      *openSave      // o save aberto
	next     func()         // põe na tela o que a boca está mordendo
	asking   bool           // há uma pergunta sobre alterações esperando resposta
	mouth    mouth
	since    time.Time // começo de mouth; zero até o próximo quadro
	logoBite time.Time
	spat     string // nome do arquivo recusado, até o aviso sair
	notice   string // aviso a mostrar no próximo quadro
	request  uint64 // só o último pedido vale
	menu     bool
	byKey    bool // a última navegação veio do teclado
	mark     slidingMark
	picking  bool
	search   searchState

	seen     screen // a tela do quadro anterior
	reading  int    // leituras em andamento
	previews previewCache
	shelf    libraryState
	saves    slotsState
}

func newApp(lib *library.Library, settingsPath string) *app {
	registerFonts()
	a := &app{
		lib: lib, svc: desktop.NewService(lib, ""),
		settingsPath: settingsPath, settings: loadSettings(settingsPath),
		openPath: mygo.Shell.OpenPath,
		message: func(o mygo.MessageOptions) (int, error) {
			r, err := mygo.Dialog.Message(o)
			return r.Button, err
		},
		saveDialog: func(title, path string) (string, error) {
			return mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: path})
		},
		jsonDialog: pickJSON,
	}
	a.quiet = func(fn func()) { a.post(fn) }
	return a
}

// Run abre a janela. path pode ser um save, uma pasta de jogo ou vazio.
func Run(lib *library.Library, path string) error {
	libPath, err := library.DefaultPath()
	if err != nil {
		return err
	}
	a := newApp(lib, filepath.Join(filepath.Dir(libPath), "settings.json"))
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Mimic RPG", Width: 1120, Height: 740, MinWidth: 860, MinHeight: 560,
			Content: ui.View(a.view),
		})
		a.post = win.Update
		a.message = func(o mygo.MessageOptions) (int, error) {
			o.Parent = win
			r, err := mygo.Dialog.Message(o)
			return r.Button, err
		}
		win.OnClose(func(e *mygo.CloseEvent) {
			if !a.mayClose(win.Destroy) {
				e.PreventDefault()
			}
		})
		if path != "" {
			a.open(path)
		}
	})
	return mygo.App.Run()
}

func (a *app) chew(m mouth) { a.mouth, a.since = m, time.Time{} }

// pick abre um dos diálogos do sistema, que bloqueiam até a resposta.
func (a *app) pick(dialog func() (string, error)) {
	if a.picking {
		return
	}
	a.picking = true
	go func() {
		path, err := dialog()
		a.post(func() {
			a.picking = false
			switch {
			case err != nil:
				a.notice = "Não consegui abrir o diálogo: " + err.Error()
			case path != "":
				a.open(path)
			}
		})
	}()
}

// home volta à biblioteca, ou à tela inicial se ela está vazia, e desiste do
// arquivo ainda em exame.
func (a *app) home() {
	a.giveUp()
	a.screen = startView
	if len(a.lib.Games) > 0 {
		a.screen = libraryView
	}
	a.chew(resting)
}

// editing informa se a tela mostra o save para editar.
func (a *app) editing() bool {
	return a.screen >= saveView && a.screen <= treeView
}

// chewing informa se a boca na tela é a do trabalho em andamento.
func (a *app) chewing() bool { return a.job.state == working && a.screen == gameView }

func (a *app) setTheme(id string) {
	a.settings.Theme = id
	if err := a.settings.save(a.settingsPath); err != nil {
		a.notice = fmt.Sprintf("O tema mudou, mas não foi gravado: %v", err)
	}
}

// visit relê do disco o que a tela mostra quando se entra nela.
func (a *app) visit() {
	if a.screen == gameView && a.saves.wanted != "" {
		if a.info.Root == a.saves.wanted {
			a.screen = slotsView
		}
		a.saves.wanted = ""
	}
	if a.screen == a.seen {
		return
	}
	a.seen = a.screen
	switch a.screen {
	case libraryView:
		a.previews.generation++
		a.shelf.order.built = false
		a.scanLibrary()
	case gameView, slotsView:
		a.previews.generation++
		a.scanSlots()
	}
}

// advance move a boca conforme o tempo desde o último acontecimento.
func (a *app) advance(c *ui.Context) {
	now := c.Now()
	if a.since.IsZero() {
		a.since = now
		if a.mouth == biting || a.mouth == chomping {
			a.logoBite = now
		}
	}
	age := now.Sub(a.since)
	// wait pede um quadro quando a fase atual acabar.
	wait := func(until time.Duration) bool {
		if age < until {
			c.After(until - age)
			return true
		}
		return false
	}
	switch a.mouth {
	case biting:
		if !wait(biteHold) && a.next != nil {
			a.next()
			a.next = nil
			a.mouth, a.since = swallowed, now
			c.After(swallowHold)
		}
	case swallowed, chomping:
		if !wait(swallowHold) {
			a.mouth = resting
		}
	case spitting:
		if wait(spitBite) {
			return
		}
		if a.spat != "" {
			c.Toast("Não reconheço " + a.spat + ". Solte um jogo, um pacote ou um save.")
			a.spat = ""
		}
		if !wait(spitBite + spitOpen) {
			a.mouth = resting
		}
	}
}

// jawPose diz quanto a arcada de cima sobe, a distância entre as duas e se a de
// baixo aparece. over indica um arquivo sobre a janela.
func (a *app) jawPose(age time.Duration, over bool) (lift, gap float32, shown bool) {
	open := func() (float32, float32, bool) { return -8, 16, true }
	switch {
	case a.chewing() && a.job.shut:
		return 0, 5, true
	case a.chewing():
		return open()
	case a.mouth == biting || a.mouth == swallowed || a.mouth == chomping:
		return 0, 3, true
	case a.mouth == spitting && age < spitBite:
		return 0, 9, true
	case a.mouth == spitting || a.mouth == tasting || over:
		return open()
	}
	return 0, 34, false
}

func (a *app) view(c *ui.Context) {
	dark := c.Theme().Dark // antes de SetTheme, é a preferência do sistema
	p := a.colors.step(c, a.settings.current(dark).palette)
	c.SetTheme(p.theme())

	root := ui.Row(c).Fill().AlignItems(ui.Stretch)
	over := root.FileDragOver()
	if files := root.DroppedFiles(); len(files) > 0 {
		a.open(files[0])
	}
	a.advance(c)
	a.job.chew(c)
	a.shortcuts(c)
	a.visit()
	if a.notice != "" {
		c.Toast(a.notice)
		a.notice = ""
	}
	root.Children(func() {
		a.sidebar(c, p, dark)
		ui.Column(c).Grow(1).Children(func() {
			a.topbar(c, p)
			switch a.screen {
			case inventoryView:
				// A tabela rola sozinha, com o cabeçalho e o rodapé parados.
				ui.Column(c).Grow(1).Basis(0).Children(func() { a.inventory(c, p) })
			case charactersView:
				// A lista e o detalhe rolam cada um por si.
				ui.Column(c).Grow(1).Basis(0).Children(func() { a.characters(c, p) })
			case switchesView:
				ui.Column(c).Grow(1).Basis(0).Children(func() { a.switches(c, p) })
			case treeView:
				ui.Column(c).Grow(1).Basis(0).Children(func() { a.tree(c, p) })
			case slotsView:
				ui.Column(c).Grow(1).Basis(0).Children(func() { a.slotsScreen(c, p) })
			default:
				// A chave separa a rolagem das telas.
				ui.Scroll(c.Key(a.screen)).Grow(1).Basis(0).Children(func() {
					switch a.screen {
					case startView:
						a.startScreen(c, p, over)
					case libraryView:
						a.libraryScreen(c, p)
					case gameView:
						a.gameScreen(c, p, over)
					case saveView:
						a.overview(c, p, over)
					}
				})
			}
			a.statusBar(c, p)
		})
	})
	a.searchPalette(c, p)
	lift := float32(0)
	if a.screen == inventoryView {
		lift = 24 + footHeight // acima dos botões do rodapé da tabela
	}
	toasts(c, p, lift)
}

// shortcuts atende o teclado. O campo de texto em foco fica com as teclas de
// edição antes, e o desfazer dele não chega aqui.
func (a *app) shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.Key0) {
		a.byKey = true
		a.home()
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.openSearch(c)
	}
	if a.doc == nil {
		return
	}
	if c.Shortcut(ui.Cmd, ui.Key1) {
		a.screen, a.byKey = saveView, true
	}
	if c.Shortcut(ui.Cmd, ui.Key2) && a.doc.has(save.SectionParty) {
		a.screen, a.byKey = charactersView, true
	}
	if c.Shortcut(ui.Cmd, ui.Key3) && a.doc.hasInventory() {
		a.screen, a.byKey = inventoryView, true
	}
	if c.Shortcut(ui.Cmd, ui.Key4) && a.doc.hasSwitches() {
		a.screen, a.byKey = switchesView, true
	}
	if c.Shortcut(ui.Cmd, ui.Key5) && a.doc.hasTree() {
		a.screen, a.byKey = treeView, true
	}
	if !a.editing() {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) && a.doc.unsaved() {
		a.saveDoc()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS) {
		a.saveAs()
	}
	if c.Shortcut(ui.Cmd, ui.KeyZ) {
		a.undo()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) || c.Shortcut(ui.Cmd, ui.KeyY) {
		a.redo()
	}
	if a.screen == charactersView {
		switch {
		case c.Shortcut(0, ui.KeyDown):
			a.doc.moveHero(1)
			a.byKey = true
		case c.Shortcut(0, ui.KeyUp):
			a.doc.moveHero(-1)
			a.byKey = true
		}
	}
}

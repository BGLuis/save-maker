// Package native é a janela do Save Maker desenhada pelo próprio MyGo, sem
// webview. Ainda é experimental e não edita saves.
package native

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/BGLuis/save-maker/pkg/ui/desktop"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const editorMissing = "O editor de saves ainda não está nesta janela. Abra sem --native para editar."

// mouth é o que a boca faz depois de receber um arquivo.
type mouth int

const (
	resting   mouth = iota
	tasting         // aberta, até saber o que é o arquivo
	biting          // fechou num jogo, que está sendo examinado
	swallowed       // a tela do jogo apareceu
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
	post     func(fn func())
	openPath func(path string) error

	job job

	info, next *gameinfo.Info // o jogo na tela e o que está para entrar
	mouth      mouth
	since      time.Time // começo de mouth; zero até o próximo quadro
	logoBite   time.Time
	spat       string // nome do arquivo recusado, até o aviso sair
	notice     string // aviso a mostrar no próximo quadro
	request    uint64 // só o último pedido vale
	menu       bool
	picking    bool
}

func newApp(lib *library.Library, settingsPath string) *app {
	registerFonts()
	return &app{
		lib: lib, svc: desktop.NewService(lib, ""),
		settingsPath: settingsPath, settings: loadSettings(settingsPath),
		openPath: mygo.Shell.OpenPath,
	}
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
		win.OnClose(func(e *mygo.CloseEvent) {
			if a.job.state != working {
				return
			}
			e.PreventDefault()
			// O diálogo bloqueia até a resposta, e este ouvinte roda na thread da
			// janela.
			go func() {
				r, err := mygo.Dialog.Message(mygo.MessageOptions{
					Parent: win, Type: mygo.MessageWarning, Title: "Mimic RPG",
					Message: "O Mimic ainda está mastigando. Sair agora deixa a pasta de destino incompleta.",
					Buttons: []string{"Continuar trabalhando", "Sair mesmo assim"}, DestructiveButtons: []int{1},
				})
				if err == nil && r.Button == 1 {
					win.Destroy()
				}
			}()
		})
		if path != "" {
			a.open(path)
		}
	})
	return mygo.App.Run()
}

func (a *app) chew(m mouth) { a.mouth, a.since = m, time.Time{} }

// open trata path como um arquivo solto na janela.
func (a *app) open(path string) {
	if a.job.state == working {
		a.notice = "Espere o Mimic terminar de mastigar."
		return
	}
	a.request++
	id := a.request
	a.next = nil
	a.chew(tasting)
	// reply entrega o resultado à janela, a menos que já haja um pedido novo.
	reply := func(fn func()) {
		a.post(func() {
			if id == a.request {
				fn()
			}
		})
	}
	name := library.Printable(filepath.Base(path))
	go func() {
		if a.svc.IsGame(path) {
			reply(func() { a.chew(biting) })
			info, err := gameinfo.Inspect(path)
			reply(func() {
				if err != nil {
					a.chew(resting)
					a.notice = "Não consegui examinar " + name + ": " + library.Printable(err.Error())
					return
				}
				a.next = &info
			})
			return
		}
		_, err := save.Open(path)
		reply(func() {
			switch {
			case err == nil:
				a.chew(resting)
				a.notice = editorMissing
			case errors.Is(err, os.ErrNotExist): // um recente que sumiu do disco
				a.chew(resting)
				a.notice = "Não encontrei " + name + ". O arquivo foi movido ou apagado."
			default:
				a.spat = name
				a.chew(spitting)
			}
		})
	}()
}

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

func (a *app) home() {
	a.request++
	a.info, a.next, a.job = nil, nil, job{}
	a.chew(resting)
}

func (a *app) setTheme(id string) {
	a.settings.Theme = id
	if err := a.settings.save(a.settingsPath); err != nil {
		a.notice = fmt.Sprintf("O tema mudou, mas não foi gravado: %v", err)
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
			a.info, a.next = a.next, nil
			a.job = newJob(a.info)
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
	case a.job.state == working && a.job.shut:
		return 0, 5, true
	case a.job.state == working:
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
	if a.notice != "" {
		c.Toast(a.notice)
		a.notice = ""
	}
	root.Children(func() {
		a.sidebar(c, p, dark)
		ui.Column(c).Grow(1).Children(func() {
			a.topbar(c, p)
			// A chave separa a rolagem das duas telas.
			ui.Scroll(c.Key(a.info != nil)).Grow(1).Basis(0).Children(func() {
				if a.info == nil {
					a.startScreen(c, p, over)
				} else {
					a.gameScreen(c, p, over)
				}
			})
			a.statusBar(c, p)
		})
	})
	toasts(c, p)
}

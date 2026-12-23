package native

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// openSave é o save aberto e o que a tela tira dele, lido de novo só quando muda:
// ler o grupo e o banco a cada quadro custaria caro num save grande.
type openSave struct {
	f        *save.File
	name     string
	engine   string
	modified time.Time
	missing  []save.Section
	catalog  map[gamedb.Kind]int // itens conhecidos pelo banco do jogo

	gold, loaded int // ouro agora e ao abrir
	hasGold      bool
	playtime     string
	steps        int
	heroes       int // personagens do save
	party        []save.Actor

	rev     int  // muda a cada edição, desfazer e refazer
	leaving bool // outro save está para tomar o lugar: não edite

	draft, problem string // o campo do ouro e o erro dele
	down, bumped   bool   // o ouro diminuiu; o botão pediu mais do que o limite
	bumpedAt       time.Time
	justSaved      bool
	savedAt        time.Time
}

func newOpenSave(f *save.File, modified time.Time) *openSave {
	d := &openSave{
		f: f, name: library.Printable(filepath.Base(f.Path)), engine: library.Printable(f.Doc.Engine()),
		modified: modified, missing: f.Doc.Missing(), catalog: map[gamedb.Kind]int{},
	}
	for _, kind := range gamedb.Kinds {
		d.catalog[kind] = len(f.DB.Catalog(kind))
	}
	d.read()
	d.loaded = d.gold
	d.draft = strconv.Itoa(d.gold)
	return d
}

func (d *openSave) has(s save.Section) bool { return !slices.Contains(d.missing, s) }

// typed informa se há no campo do ouro um valor ainda não aplicado.
func (d *openSave) typed() bool { return d.hasGold && d.draft != strconv.Itoa(d.gold) }

func (d *openSave) unsaved() bool { return d.f.Dirty() || d.typed() }

func (d *openSave) read() {
	d.gold, d.hasGold = d.f.Doc.Gold()
	d.playtime, d.steps = d.f.Doc.Progress()
	d.heroes, d.party = 0, nil
	if !d.has(save.SectionParty) {
		return
	}
	actors := d.f.Doc.Actors()
	d.heroes = len(actors)
	d.party = slices.DeleteFunc(actors, func(a save.Actor) bool { return !a.InParty })
}

func (d *openSave) changed() {
	old := d.gold
	d.rev++
	d.read()
	d.down = d.gold < old
	d.draft, d.problem = strconv.Itoa(d.gold), ""
}

func modTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func sameFile(a, b string) bool {
	if abs, err := filepath.Abs(a); err == nil {
		a = abs
	}
	if a == b {
		return true
	}
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// giveUp desiste do arquivo que está para entrar; o save aberto continua valendo.
func (a *app) giveUp() {
	a.request++
	a.next = nil
	if a.doc != nil {
		a.doc.leaving = false
	}
}

// open trata path como um arquivo solto na janela.
func (a *app) open(path string) {
	if a.asking {
		return
	}
	// Reler do disco jogaria fora o que ainda não foi gravado.
	if a.doc != nil && sameFile(path, a.doc.f.Path) {
		a.giveUp()
		a.screen = saveView
		a.chew(resting)
		return
	}
	if a.job.state == working {
		a.notice = "Espere o Mimic terminar de mastigar."
		return
	}
	a.giveUp()
	id := a.request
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
			var slots []library.Slot
			if err == nil {
				slots = library.Slots(info.Root)
			}
			reply(func() {
				if err != nil {
					a.chew(resting)
					a.notice = "Não consegui examinar " + name + ": " + library.Printable(err.Error())
					return
				}
				a.next = func() {
					a.info, a.slots, a.screen = &info, slots, gameView
					a.job = newJob(a.info)
				}
			})
			return
		}
		f, err := save.Open(path)
		var modified time.Time
		if err == nil {
			modified = modTime(f.Path)
		}
		reply(func() {
			switch {
			case err == nil:
				a.whenSafe(func() {
					if id == a.request {
						a.swallow(f, modified)
					}
				}, func() { a.chew(resting) })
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

// swallow morde o save aberto e, fechada a boca, mostra a visão geral.
func (a *app) swallow(f *save.File, modified time.Time) {
	if err := a.lib.Opened(f.Path, f.Doc.Engine(), f.DB.Title, f.DB.Dir); err != nil {
		a.notice = "O save abriu, mas a biblioteca não foi gravada: " + library.Printable(err.Error())
	}
	if a.doc != nil {
		a.doc.leaving = true
	}
	d := newOpenSave(f, modified)
	a.chew(biting)
	a.next = func() { a.doc, a.screen = d, saveView }
}

const (
	saveChoice = iota
	discardChoice
	cancelChoice
)

// whenSafe segue com then depois de resolver as alterações não gravadas; cancel
// roda se a pessoa desistir ou se a gravação falhar.
func (a *app) whenSafe(then, cancel func()) {
	d := a.doc
	if d == nil || !d.unsaved() {
		then()
		return
	}
	a.ask(mygo.MessageOptions{
		Message: d.name + " tem alterações não salvas.",
		Buttons: []string{"Salvar", "Descartar", "Cancelar"}, CancelButton: cancelChoice,
		DestructiveButtons: []int{discardChoice},
	}, func(choice int) {
		switch {
		case choice == saveChoice && a.saveDoc(), choice == discardChoice:
			then()
		default:
			cancel()
		}
	})
}

// ask pergunta e entrega a resposta à thread da janela; -1 se o diálogo falhar.
func (a *app) ask(o mygo.MessageOptions, answer func(choice int)) {
	a.asking = true
	o.Type, o.Title = mygo.MessageWarning, "Mimic RPG"
	go func() {
		choice, err := a.message(o)
		a.post(func() {
			a.asking = false
			if err != nil {
				a.notice = "Não consegui abrir o diálogo: " + err.Error()
				choice = -1
			}
			answer(choice)
		})
	}()
}

// mayClose diz se a janela pode fechar já; senão pergunta e chama quit se puder.
func (a *app) mayClose(quit func()) bool {
	busy := a.job.state == working
	if !busy && (a.doc == nil || !a.doc.unsaved()) {
		return true
	}
	if a.asking {
		return false
	}
	stay := func() {}
	if !busy {
		a.whenSafe(quit, stay)
		return false
	}
	a.ask(mygo.MessageOptions{
		Message: "O Mimic ainda está mastigando. Sair agora deixa a pasta de destino incompleta.",
		Buttons: []string{"Continuar trabalhando", "Sair mesmo assim"}, DestructiveButtons: []int{1},
	}, func(choice int) {
		if choice == 1 {
			a.whenSafe(quit, stay)
		}
	})
	return false
}

// saveDoc grava o save aberto e informa se conseguiu.
func (a *app) saveDoc() bool {
	d := a.doc
	if d.typed() && !a.applyGold() {
		a.screen = saveView
		return false
	}
	if err := d.f.Save(""); err != nil {
		a.notice = "Não consegui salvar: " + library.Printable(err.Error())
		return false
	}
	d.justSaved, d.modified = true, modTime(d.f.Path)
	if a.info != nil {
		root := a.info.Root
		go func() {
			slots := library.Slots(root)
			a.post(func() {
				if a.info != nil && a.info.Root == root {
					a.slots = slots
				}
			})
		}()
	}
	return true
}

func (a *app) export() {
	if a.picking {
		return
	}
	a.picking = true
	data, current := a.doc.f.Export(), a.doc.f.Path
	go func() {
		path, err := a.saveDialog(current + ".json")
		if err == nil && path != "" {
			if sameFile(path, current) {
				err = errors.New("escolha outro nome: este é o próprio save")
			} else {
				err = fsutil.WriteAtomic(path, data)
			}
		}
		a.post(func() {
			a.picking = false
			switch {
			case err != nil:
				a.notice = "Não consegui exportar: " + library.Printable(err.Error())
			case path != "":
				a.notice = "JSON exportado para " + library.Printable(filepath.Base(path))
			}
		})
	}()
}

func (a *app) travel(step func(*save.File) (bool, error)) {
	d := a.doc
	if d.leaving {
		return
	}
	ok, err := step(d.f)
	if err != nil {
		a.notice = library.Printable(err.Error())
	}
	if ok {
		d.changed()
	}
}

func (a *app) undo() { a.travel((*save.File).Undo) }
func (a *app) redo() { a.travel((*save.File).Redo) }

func (a *app) setGold(value int) {
	d := a.doc
	if d.leaving || value == d.gold {
		return
	}
	if err := d.f.Edit(func(doc save.Document) error { return doc.SetGold(value) }); err != nil {
		a.notice = "Não consegui mudar o ouro: " + library.Printable(err.Error())
		return
	}
	d.changed()
}

// applyGold põe no save o valor digitado e informa se conseguiu.
func (a *app) applyGold() bool {
	d := a.doc
	n, err := parseGold(d.draft, formatLimit(d.engine))
	if err != nil {
		d.problem = err.Error()
		return false
	}
	d.draft, d.problem = strconv.Itoa(n), ""
	a.setGold(n)
	return d.gold == n
}

// contents é o que as ações rápidas podem mudar.
func contents(d save.Document) []any {
	out := []any{d.Actors()}
	for _, kind := range gamedb.Kinds {
		out = append(out, d.Items(kind))
	}
	return out
}

// quickly aplica uma ação rápida e oferece desfazê-la.
func (a *app) quickly(c *ui.Context, done string, action func(*save.File) error) {
	d := a.doc
	if d.leaving {
		return
	}
	before := contents(d.f.Doc)
	if err := action(d.f); err != nil {
		c.Toast(library.Printable(err.Error()))
		return
	}
	// Uma ação que não muda nada não entra no histórico, e o "Desfazer" dela
	// desfaria a edição anterior.
	if reflect.DeepEqual(before, contents(d.f.Doc)) {
		c.Toast("Nada mudou: já estava assim.")
		return
	}
	d.changed()
	rev := d.rev
	c.ToastAction(done, "Desfazer", func() {
		if a.doc != d || d.rev != rev {
			a.notice = "Já houve outra alteração. Use Desfazer na barra do topo."
			return
		}
		a.undo()
	})
}

// formatLimit é o maior ouro que o formato grava sem perder dígitos.
func formatLimit(engine string) int {
	if strings.HasSuffix(engine, "MV") || strings.HasSuffix(engine, "MZ") || engine == "JSON genérico" {
		return int(min(int64(1)<<53-1, int64(math.MaxInt)))
	}
	// LCF, Wolf e Easy Save gravam 32 bits.
	return math.MaxInt32
}

// maxGold é o teto de ouro do motor, ou zero se não se sabe.
func maxGold(engine string) int {
	switch engine {
	case "RPG Maker XP", "RPG Maker VX":
		return 9_999_999
	case "RPG Maker 2000/2003":
		return 999_999
	case "RPG Maker VX Ace", "RPG Maker MV", "RPG Maker MZ", "RPG Maker MV/MZ":
		return 99_999_999
	}
	return 0
}

// parseGold lê o campo do ouro, com ou sem os pontos de milhar.
func parseGold(text string, limit int) (int, error) {
	text = strings.TrimSpace(text)
	groups := strings.Split(text, ".")
	for i, g := range groups {
		if g == "" || strings.Trim(g, "0123456789") != "" ||
			len(groups) > 1 && (i == 0 && len(g) > 3 || i > 0 && len(g) != 3) {
			return 0, errors.New("Digite um número inteiro, de zero para cima.")
		}
	}
	n, err := strconv.Atoi(strings.Join(groups, ""))
	if err != nil || n > limit {
		return 0, fmt.Errorf("Esse valor não cabe no save: o máximo é %s.", number(limit))
	}
	return n, nil
}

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
	actors       []save.Actor // todos, com os nomes prontos para a tela

	// Atributos de cada herói, agora e ao abrir.
	stats, openedStats map[fieldKey]int
	expFollows         bool // no XP e no VX, se mudar o nível muda a EXP
	chars              charState

	// Quantidades por categoria: agora, ao abrir, e os nomes dos itens do save.
	owned, opened map[gamedb.Kind]map[string]int
	itemNames     map[gamedb.Kind]map[string]string
	descriptions  map[gamedb.Kind]map[string]string
	fields        map[fieldKey]*field // os campos numéricos já mostrados
	inv           inventoryState

	switches switchState
	nodes    treeState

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
	d.descriptions = map[gamedb.Kind]map[string]string{}
	d.itemNames = map[gamedb.Kind]map[string]string{}
	d.fields = map[fieldKey]*field{}
	for _, kind := range gamedb.Kinds {
		d.catalog[kind] = len(f.DB.Catalog(kind))
		d.itemNames[kind] = map[string]string{}
		d.descriptions[kind] = map[string]string{}
		for _, e := range f.DB.Catalog(kind) {
			if e.Description != "" {
				d.descriptions[kind][strconv.Itoa(e.ID)] = library.Printable(e.Description)
			}
		}
	}
	d.read()
	d.opened, d.openedStats = d.owned, d.stats
	d.rememberSwitches()
	if d.engine == "RPG Maker XP" || d.engine == "RPG Maker VX" {
		d.expFollows = levelMovesExp(f)
	}
	d.loaded = d.gold
	d.draft = strconv.Itoa(d.gold)
	return d
}

func (d *openSave) has(s save.Section) bool { return !slices.Contains(d.missing, s) }

// goldTyped informa se há no campo do ouro um valor ainda não aplicado.
func (d *openSave) goldTyped() bool { return d.hasGold && d.draft != strconv.Itoa(d.gold) }

// typed informa se há, no ouro ou em alguma quantidade, um valor por aplicar.
func (d *openSave) typed() bool {
	for _, x := range d.drafts() {
		if x.typed() {
			return true
		}
	}
	for _, f := range d.fields {
		if f.text != f.base {
			return true
		}
	}
	return d.goldTyped()
}

// draft é o que uma tela guarda de digitado e ainda não aplicado, além dos
// números de fields. Vale como alteração não salva, e o Salvar o aplica.
type draft interface {
	typed() bool
	// check valida sem mudar nada; com um erro, mostra-o, leva a janela até ele e
	// devolve false.
	check(a *app) bool
	// store grava o que foi digitado, dentro de uma edição.
	store(doc save.Document) error
	// settle esquece o que foi digitado, já aplicado.
	settle()
	// sync roda depois de cada edição, desfazer e refazer. O que foi digitado só se
	// perde se a edição mudou aquele mesmo valor.
	sync(d *openSave)
}

func (d *openSave) drafts() []draft { return []draft{&d.switches, &d.nodes} }

func (d *openSave) unsaved() bool { return d.f.Dirty() || d.typed() }

func (d *openSave) read() {
	d.gold, d.hasGold = d.f.Doc.Gold()
	d.playtime, d.steps = d.f.Doc.Progress()
	d.readItems()
	d.readActors()
}

func (d *openSave) changed() {
	old, owned, stats, typed := d.gold, d.owned, d.stats, d.goldTyped()
	d.rev++
	d.read()
	for _, x := range d.drafts() {
		x.sync(d)
	}
	d.down = d.gold < old
	// O que foi digitado só se perde se a edição mudou aquele mesmo valor.
	if !typed || d.gold != old {
		d.draft, d.problem = strconv.Itoa(d.gold), ""
	}
	for k, f := range d.fields {
		// Um herói que saiu da lista não teria onde mostrar o que foi digitado.
		if _, ok := d.stats[k]; k.hero != "" && !ok {
			delete(d.fields, k)
			continue
		}
		if was, n := valueIn(k, owned, stats), d.value(k); n != was {
			f.down, f.problem = n < was, ""
			f.text = strconv.Itoa(n)
			f.base = f.text
		}
	}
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
	return fsutil.SameFile(a, b)
}

// giveUp desiste do arquivo que está para entrar; o save aberto continua valendo.
func (a *app) giveUp() {
	a.request++
	a.next, a.locked = nil, lockedSave{}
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
		if isGame(path) {
			reply(func() { a.chew(biting) })
			info, err := gameinfo.Inspect(path)
			var slots []library.Slot
			var next job
			if err == nil {
				slots, next = library.Slots(info.Root), newJob(&info)
			}
			reply(func() {
				if err != nil {
					a.chew(resting)
					a.notice = "Não consegui examinar " + name + ": " + library.Printable(err.Error())
					return
				}
				a.next = func() {
					a.info, a.slots, a.screen = &info, slots, gameView
					a.job = next
					if len(slots) == 0 {
						return
					}
					if err := a.lib.Add(info.Root, filepath.Dir(slots[0].Path), info.Engine); err != nil {
						a.notice = "O jogo abriu, mas a biblioteca não foi gravada: " + library.Printable(err.Error())
					}
				}
			})
			return
		}
		a.load(path, "", id)
	}()
}

// load lê o save fora da thread da janela e entrega a ela o resultado, a menos que
// já haja um pedido depois de id.
func (a *app) load(path, password string, id uint64) {
	name := library.Printable(filepath.Base(path))
	f, err := save.OpenWithPassword(path, password)
	var modified time.Time
	if err == nil {
		modified = modTime(f.Path)
	}
	a.post(func() {
		if id != a.request {
			return
		}
		a.locked = lockedSave{}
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
		case errors.Is(err, save.ErrPassword):
			a.chew(resting)
			a.locked = lockedSave{open: true, path: path, name: name}
		case errors.Is(err, save.ErrWrongPassword):
			a.chew(resting)
			a.locked = lockedSave{open: true, path: path, name: name, problem: sentence(save.ErrWrongPassword.Error())}
		case password != "":
			a.chew(resting)
			a.notice = "Não consegui abrir " + library.Printable(err.Error())
		default:
			a.spat = name
			a.chew(spitting)
		}
	})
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
func (a *app) saveDoc() bool { return a.saveTo("") }

// saveTo grava em dst, ou no arquivo de origem se dst for vazio.
func (a *app) saveTo(dst string) bool {
	d := a.doc
	if d.typed() && !a.applyTyped() {
		return false
	}
	if err := d.f.Save(dst); err != nil {
		a.notice = "Não consegui salvar: " + library.Printable(err.Error())
		return false
	}
	d.justSaved, d.modified = true, modTime(d.f.Path)
	a.scanSlots()
	return true
}

func (a *app) export() {
	if a.picking {
		return
	}
	a.picking = true
	data, current := a.doc.f.Export(), a.doc.f.Path
	go func() {
		path, err := a.saveDialog("Exportar JSON", current+".json")
		if err == nil && path != "" {
			if fsutil.SameFile(path, current) {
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
	n, err := parseAmount(d.draft, formatLimit(d.engine))
	if err != nil {
		d.problem = err.Error()
		return false
	}
	d.draft, d.problem = strconv.Itoa(n), ""
	a.setGold(n)
	return d.gold == n
}

// applyTyped aplica de uma vez tudo o que foi digitado, antes de gravar. Com um
// valor inválido nada muda, e a janela vai até o campo dele.
func (a *app) applyTyped() bool {
	d := a.doc
	gold := -1
	if d.goldTyped() {
		n, err := parseAmount(d.draft, formatLimit(d.engine))
		if err != nil {
			d.problem, a.screen = err.Error(), saveView
			return false
		}
		gold = n
	}
	keys := d.typedKeys()
	amounts := map[fieldKey]int{}
	for _, k := range keys {
		n, err := d.parse(k, d.fields[k].text)
		if err != nil {
			d.fields[k].problem = err.Error()
			a.showField(k)
			return false
		}
		amounts[k] = n
	}
	if k, problem := d.pairProblem(amounts); problem != "" {
		d.field(k).problem = problem
		a.showField(k)
		return false
	}
	for _, x := range d.drafts() {
		if x.typed() && !x.check(a) {
			return false
		}
	}
	err := d.f.Edit(func(doc save.Document) error {
		if gold >= 0 {
			if err := doc.SetGold(gold); err != nil {
				return err
			}
		}
		for _, k := range keys {
			if amounts[k] == d.value(k) {
				continue
			}
			if err := store(doc, k, amounts[k]); err != nil {
				return err
			}
		}
		for _, x := range d.drafts() {
			if !x.typed() {
				continue
			}
			if err := x.store(doc); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.notice = "Não consegui aplicar o que foi digitado: " + library.Printable(err.Error())
		return false
	}
	if gold >= 0 {
		d.draft = strconv.Itoa(gold)
	}
	for k, n := range amounts {
		d.fields[k].reset(n)
	}
	for _, x := range d.drafts() {
		x.settle()
	}
	d.changed()
	return true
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
	a.offerUndo(c, done)
}

// offerUndo avisa o que foi feito e oferece desfazer só isso.
func (a *app) offerUndo(c *ui.Context, done string) {
	d := a.doc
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

// parseAmount lê um campo de ouro ou quantidade, com ou sem os pontos de milhar.
func parseAmount(text string, limit int) (int, error) { return parseValue(text, 0, limit) }

// parseValue lê um número de lo a hi; o sinal de menos só vale se lo é negativo.
func parseValue(text string, lo, hi int) (int, error) {
	text = strings.TrimSpace(text)
	sign, hint := "", ", de zero para cima"
	if lo < 0 {
		hint = ""
		for _, minus := range []string{"-", "−"} {
			if rest, ok := strings.CutPrefix(text, minus); ok {
				sign, text = "-", rest
				break
			}
		}
	}
	groups := strings.Split(text, ".")
	for i, g := range groups {
		if g == "" || strings.Trim(g, "0123456789") != "" ||
			len(groups) > 1 && (i == 0 && len(g) > 3 || i > 0 && len(g) != 3) {
			return 0, errors.New("Digite um número inteiro" + hint + ".")
		}
	}
	// Fora do int, Atoi devolve o extremo do lado do sinal e um erro.
	n, err := strconv.Atoi(sign + strings.Join(groups, ""))
	switch {
	case n > hi || err != nil && sign == "":
		return 0, fmt.Errorf("Esse valor não cabe no save: o máximo é %s.", number(hi))
	case n < lo || err != nil:
		return 0, fmt.Errorf("O mínimo é %s.", number(lo))
	}
	return n, nil
}

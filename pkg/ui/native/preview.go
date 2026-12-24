package native

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
)

// previewWorkers é quantos saves se decodificam ao mesmo tempo: cada um pode
// ocupar muita memória enquanto é lido.
const previewWorkers = 2

// previewLimit é o maior save lido sem que ninguém peça.
const previewLimit = 256 << 20

type member struct {
	name          string
	level         int
	hasLevel      bool
	hp, maxHP     int
	hasHP, hasMax bool
}

// summary é o que se mostra de um save sem abri-lo. O documento não é guardado.
type summary struct {
	failed   bool
	locked   bool   // falhou porque o save precisa de senha
	playtime string // "HH:MM:SS"; vazio se o formato não informa
	steps    int
	gold     int
	hasGold  bool
	currency string
	party    []member
	owned    map[gamedb.Kind]int // categorias que o formato tem
	catalog  int                 // itens conhecidos pelo banco do jogo
}

type previewEntry struct {
	data     *summary
	modified time.Time // do arquivo de que data foi tirado
	size     int64
	asked    previewStamp
	busy     bool
}

// previewStamp muda quando o arquivo precisa ser olhado de novo.
type previewStamp struct {
	generation uint64
	modified   time.Time
}

// database é o banco de um jogo, carregado uma vez para todos os saves dele.
type database struct {
	once sync.Once
	db   *gamedb.DB
}

type previewCache struct {
	entries    map[string]*previewEntry
	databases  map[string]*database
	generation uint64
	queue      []string
	running    int
}

// later roda work fora da thread da janela e entrega a ela o que ele devolver.
// São leituras que ninguém está esperando.
func (a *app) later(work func() func()) {
	a.reading++
	go func() {
		done := work()
		a.quiet(func() {
			a.reading--
			done()
		})
	}()
}

// preview devolve o resumo do save, ou nil enquanto é lido pela primeira vez. O
// que já se tem fica na tela enquanto o arquivo é relido.
func (a *app) preview(s library.Slot) *summary {
	v := &a.previews
	if v.entries == nil {
		v.entries, v.databases = map[string]*previewEntry{}, map[string]*database{}
	}
	e := v.entries[s.Path]
	if e == nil {
		e = &previewEntry{}
		v.entries[s.Path] = e
	}
	if want := (previewStamp{v.generation, s.Modified}); !e.busy && e.asked != want {
		e.asked, e.busy = want, true
		v.queue = append(v.queue, s.Path)
		a.readPreviews()
	}
	return e.data
}

func (a *app) readPreviews() {
	v := &a.previews
	for v.running < previewWorkers && len(v.queue) > 0 {
		path := v.queue[0]
		v.queue = v.queue[1:]
		e := v.entries[path]
		key := library.GameDir(filepath.Dir(path))
		base := v.databases[key]
		if base == nil {
			base = &database{}
			v.databases[key] = base
		}
		old, modified, size := e.data, e.modified, e.size
		v.running++
		a.later(func() func() {
			info, err := os.Stat(path)
			data := old
			switch {
			case err != nil:
				data = &summary{failed: true}
			case data == nil || !info.ModTime().Equal(modified) || info.Size() != size:
				data = summarize(path, base)
				modified, size = info.ModTime(), info.Size()
			}
			return func() {
				v.running--
				e.data, e.modified, e.size, e.busy = data, modified, size, false
				a.readPreviews()
			}
		})
	}
}

// forgetPreviews faz os saves e os bancos serem lidos de novo, mesmo os que
// parecem iguais.
func (a *app) forgetPreviews() {
	v := &a.previews
	v.generation++
	v.databases = map[string]*database{}
	for _, e := range v.entries {
		e.size = -1
	}
}

// summarize lê um save sem gravar nada nem registrá-lo nos recentes.
func summarize(path string, base *database) (out *summary) {
	// A leitura é automática: um arquivo estragado não pode derrubar a janela.
	defer func() {
		if recover() != nil {
			out = &summary{failed: true}
		}
	}()
	doc, db, err := decodeSave(path, base)
	if err != nil {
		return &summary{failed: true, locked: errors.Is(err, save.ErrPassword)}
	}
	out = &summary{currency: library.Printable(db.Currency), owned: map[gamedb.Kind]int{}}
	out.gold, out.hasGold = doc.Gold()
	out.playtime, out.steps = doc.Progress()
	missing := map[save.Section]bool{}
	for _, s := range doc.Missing() {
		missing[s] = true
	}
	for _, kind := range gamedb.Kinds {
		out.catalog += len(db.Catalog(kind))
		if missing[save.Section(kind)] {
			continue
		}
		n := 0
		for _, it := range doc.Items(kind) {
			if it.Quantity > 0 {
				n++
			}
		}
		out.owned[kind] = n
	}
	if missing[save.SectionParty] {
		return out
	}
	for _, actor := range doc.Actors() {
		if !actor.InParty {
			continue
		}
		m := member{name: library.Printable(actor.Name)}
		m.level, m.hasLevel = actor.Stat("level")
		m.hp, m.hasHP = actor.Stat("hp")
		m.maxHP, m.hasMax = first(actor, "mhp", "maxhp", "max_hp")
		out.party = append(out.party, m)
	}
	return out
}

func decodeSave(path string, base *database) (save.Document, *gamedb.DB, error) {
	data, err := fsutil.ReadFile(path, previewLimit)
	if err != nil {
		return nil, nil, err
	}
	base.once.Do(func() { base.db = gamedb.Discover(path) })
	if base.db == nil {
		return nil, nil, errors.New("o banco do jogo não pôde ser lido")
	}
	doc, err := save.Decode(filepath.Base(path), data, base.db)
	return doc, base.db, err
}

// seconds lê um relógio "HH:MM:SS".
func seconds(clock string) (int, bool) {
	parts := strings.Split(clock, ":")
	if len(parts) != 3 {
		return 0, false
	}
	total := 0
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return 0, false
		}
		total = total*60 + n
	}
	return total, true
}

// hours escreve o tempo de jogo sem os segundos, como "14h 32m".
func hours(seconds int) string {
	return strconv.Itoa(seconds/3600) + "h " + twoDigits(seconds/60%60) + "m"
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// failure diz por que não há prévia de um save que falhou.
func (s *summary) failure() string {
	if s.locked {
		return "Protegido por senha"
	}
	return "Não consegui ler"
}

func (s *summary) time() string {
	if n, ok := seconds(s.playtime); ok {
		return hours(n)
	}
	if s.playtime != "" {
		return library.Printable(s.playtime)
	}
	return "—"
}

// money é o ouro com a moeda do jogo.
func (s *summary) money() string {
	if !s.hasGold {
		return "—"
	}
	unit := s.currency
	if unit == "" {
		unit = "G"
	}
	return number(s.gold) + " " + unit
}

func (s *summary) names() string {
	names := make([]string, len(s.party))
	for i, m := range s.party {
		names[i] = m.name
	}
	return strings.Join(names, " · ")
}

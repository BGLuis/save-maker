// Package tui é a interface de terminal do Save Maker.
package tui

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/BGLuis/save-maker/pkg/unpack"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type screen int

const (
	screenHome screen = iota
	screenGame
	screenEditor
)

// row é uma linha de qualquer lista: edit pede um valor; act executa ao Enter.
// Sem nenhum dos dois, é só informativa.
type row struct {
	name, value string
	note        string // complemento do nome, fora da busca
	header      bool
	edit        func(input string) error
	act         func(m *Model) tea.Cmd
}

const (
	tabGeneral = iota
	tabItems
	tabWeapons
	tabArmors
	tabParty
	tabSwitches
	tabVariables
	tabTree
)

var tabNames = []string{"Geral", "Itens", "Armas", "Armaduras", "Grupo", "Switches", "Variáveis", "Árvore de dados"}

var tabSections = map[int]save.Section{
	tabItems: save.SectionItems, tabWeapons: save.SectionWeapons, tabArmors: save.SectionArmors,
	tabParty: save.SectionParty, tabSwitches: save.SectionSwitches, tabVariables: save.SectionVariables,
}

type inputMode int

const (
	inputNone inputMode = iota
	inputFilter
	inputEdit
	inputPath
	inputPassword
)

// Model é o estado da interface.
type Model struct {
	width, height int
	screen        screen
	lib           *library.Library
	game          gameinfo.Info
	file          *save.File

	tab     int
	catalog bool     // mostra também os itens que o save não tem
	path    []string // nó aberto na árvore de dados
	rows    []row
	visible []int
	cursor  int
	filter  string

	mode   inputMode
	input  textinput.Model
	locked string // save à espera da senha
	prompt string // o que se diz ao pedi-la

	status  string
	isError bool
	confirm func(m *Model) tea.Cmd // ação à espera de confirmação

	busy     bool
	progress *atomic.Pointer[string]
}

// New cria a interface. path pode ser um save, uma pasta de jogo ou vazio.
func New(lib *library.Library, path string) *Model {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 4096
	m := &Model{lib: lib, input: in, width: 100, height: 30, progress: &atomic.Pointer[string]{}}
	m.home()
	if path != "" {
		m.open(path)
	}
	return m
}

// Run executa a interface até o usuário sair.
func Run(lib *library.Library, path string) error {
	_, err := tea.NewProgram(New(lib, path), tea.WithAltScreen()).Run()
	return err
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) say(format string, args ...any) {
	m.status, m.isError = fmt.Sprintf(format, args...), false
}
func (m *Model) fail(err error) { m.status, m.isError = err.Error(), true }

func (m *Model) goTo(s screen) {
	m.screen, m.cursor, m.filter = s, 0, ""
	m.refresh()
}

func (m *Model) home() {
	m.file = nil
	m.goTo(screenHome)
}

// open abre um save no editor, ou mostra as ferramentas de uma pasta de jogo ou
// pacote.
func (m *Model) open(path string) tea.Cmd {
	info, err := os.Stat(path)
	if err != nil {
		m.fail(err)
		return nil
	}
	if info.IsDir() || unpack.Kind(path) != "" {
		m.inspect(path)
		return nil
	}
	return m.openSave(path, "")
}

func (m *Model) openSave(path, password string) tea.Cmd {
	f, err := save.OpenWithPassword(path, password)
	if wrong := errors.Is(err, save.ErrWrongPassword); wrong || errors.Is(err, save.ErrPassword) {
		m.locked, m.prompt = path, "Senha de "+filepath.Base(path)
		if wrong {
			m.prompt = "Senha errada ou arquivo danificado. " + m.prompt
		}
		return m.ask(inputPassword, "")
	}
	if err != nil {
		m.fail(err)
		return nil
	}
	m.file, m.tab, m.path = f, tabGeneral, nil
	m.goTo(screenEditor)
	m.say("%s aberto", filepath.Base(path))
	if err := m.lib.Opened(f.Path, f.Doc.Engine(), f.DB.Title, f.DB.Dir); err != nil {
		m.fail(fmt.Errorf("o save abriu, mas a biblioteca não foi gravada: %w", err))
	}
	return nil
}

func (m *Model) inspect(path string) {
	info, err := gameinfo.Inspect(path)
	if err != nil {
		m.fail(err)
		return
	}
	m.game, m.file = info, nil
	m.status = ""
	m.goTo(screenGame)
}

func opener(path string) func(*Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.open(path) }
}

func (m *Model) refresh() {
	switch m.screen {
	case screenHome:
		m.rows = m.homeRows()
	case screenGame:
		m.rows = m.gameRows()
	case screenEditor:
		m.rows = m.editorRows()
	}
	m.applyFilter()
}

func (m *Model) homeRows() []row {
	rows := []row{{name: "Abrir save ou pasta de jogo…", act: func(m *Model) tea.Cmd {
		wd, _ := os.Getwd()
		return m.ask(inputPath, wd+string(filepath.Separator))
	}}}
	if len(m.lib.Recent) > 0 {
		rows = append(rows, row{name: "Saves recentes", header: true})
	}
	for _, r := range m.lib.Recent {
		rows = append(rows, row{name: r.Title + " · " + r.Filename, value: r.Engine, act: opener(r.Path)})
	}
	if games := m.lib.Sorted(); len(games) > 0 {
		rows = append(rows, row{name: "Jogos", header: true})
		for _, g := range games {
			rows = append(rows, row{name: g.Title, value: g.Engine, act: opener(g.Path)})
		}
	}
	return rows
}

func (m *Model) gameRows() []row {
	g := m.game
	rows := []row{
		{name: "Motor", value: cmp.Or(g.Engine, "não reconhecido")},
		{name: "Pasta", value: g.Root},
		{name: "Imagens e áudios cifrados", value: strconv.Itoa(g.Encrypted)},
	}
	if len(g.Archives) > 0 || g.Encrypted > 0 {
		rows = append(rows, row{name: "Ferramentas", header: true})
	}
	for _, a := range g.Archives {
		rows = append(rows, row{name: "Desempacotar " + filepath.Base(a.Path), value: a.Kind, act: func(m *Model) tea.Cmd {
			return m.run(func(p unpack.Progress) (string, error) {
				res, err := unpack.Unpack(a.Path, "", p)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Arquivos extraídos: %d, em %s", res[0].Files, res[0].Out), nil
			})
		}})
	}
	if g.Encrypted > 0 {
		out := g.Root + "_decifrado"
		rows = append(rows,
			row{name: "Decifrar para outra pasta", value: out, act: func(m *Model) tea.Cmd { return m.decrypt(out) }},
			row{name: "Decifrar dentro do jogo", value: "mantém os cifrados e ajusta System.json", act: func(m *Model) tea.Cmd { return m.decrypt("") }})
	}
	slots := library.Slots(g.Root)
	if len(slots) > 0 {
		rows = append(rows, row{name: "Saves", header: true})
	}
	for _, s := range slots {
		value := s.Modified.Format("02/01/2006 15:04")
		if s.Backup {
			value += " · editado"
		}
		rows = append(rows, row{name: s.Filename, value: value, act: opener(s.Path)})
	}
	return rows
}

func (m *Model) decrypt(out string) tea.Cmd {
	root := m.game.Root
	return m.run(func(p unpack.Progress) (string, error) {
		res, err := assets.DecryptAll(root, assets.Options{Out: out, Progress: p})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Arquivos decifrados: %d, em %s", res.Files, res.Out), nil
	})
}

func number(input string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(input))
	if err != nil {
		return 0, fmt.Errorf("%q não é um número inteiro", input)
	}
	return n, nil
}

func (m *Model) numeric(set func(d save.Document, n int) error) func(string) error {
	return func(input string) error {
		n, err := number(input)
		if err != nil {
			return err
		}
		return m.file.Edit(func(d save.Document) error { return set(d, n) })
	}
}

func (m *Model) quickRow(label string, run func() error) row {
	return row{name: label, act: func(m *Model) tea.Cmd {
		if err := run(); err != nil {
			m.fail(err)
			return nil
		}
		m.say("%s: feito", label)
		m.refresh()
		return nil
	}}
}

// tabs lista as abas que têm dados no save aberto.
func (m *Model) tabs() []int {
	missing := m.file.Doc.Missing()
	_, hasTree := m.file.Doc.(save.Tree)
	var out []int
	for i := range tabNames {
		if slices.Contains(missing, tabSections[i]) || i == tabTree && !hasTree {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (m *Model) turnTab(step int) {
	tabs := m.tabs()
	m.tab = tabs[(slices.Index(tabs, m.tab)+step+len(tabs))%len(tabs)]
	m.goTo(screenEditor)
}

// treeRows lista só o nível aberto, para que um save com milhares de campos não
// seja montado inteiro a cada tecla.
func (m *Model) treeRows(tree save.Tree) []row {
	nodes, err := tree.Children(m.path)
	for err != nil && len(m.path) > 0 {
		// Desfazer pode ter removido o nó aberto.
		m.path = m.path[:len(m.path)-1]
		nodes, err = tree.Children(m.path)
	}
	if err != nil {
		return []row{{name: err.Error()}}
	}
	var rows []row
	if len(m.path) > 0 {
		rows = append(rows, row{name: strings.Join(m.path, " › "), header: true})
	}
	for _, n := range nodes {
		path := append(slices.Clone(m.path), n.Key)
		r := row{name: n.Key, note: n.Type, value: n.Value}
		switch {
		case n.Kind == "object" || n.Kind == "array":
			unit := "campos"
			if n.Kind == "array" {
				unit = "posições"
			}
			r.value = fmt.Sprintf("%d %s ›", n.Children, unit)
			r.act = func(m *Model) tea.Cmd {
				m.path = path
				m.goTo(screenEditor)
				return nil
			}
		case !n.ReadOnly:
			r.edit = func(input string) error {
				return m.file.Edit(func(save.Document) error { return tree.SetNode(path, input) })
			}
		}
		rows = append(rows, r)
	}
	return rows
}

func (m *Model) insideNode() bool {
	return m.screen == screenEditor && m.tab == tabTree && len(m.path) > 0
}

// leaveNode volta ao nível de cima da árvore, com o cursor no nó que estava
// aberto.
func (m *Model) leaveNode() {
	last := len(m.path) - 1
	key := m.path[last]
	m.path = m.path[:last]
	m.goTo(screenEditor)
	m.cursor = max(m.cursor, slices.IndexFunc(m.rows, func(r row) bool { return !r.header && r.name == key }))
}

func (m *Model) editorRows() []row {
	f := m.file
	missing := f.Doc.Missing()
	var rows []row
	switch m.tab {
	case tabGeneral:
		clock, steps := f.Doc.Progress()
		if gold, ok := f.Doc.Gold(); ok {
			rows = append(rows, row{name: cmp.Or(f.DB.Currency, "Ouro"), value: strconv.Itoa(gold),
				edit: m.numeric(func(d save.Document, n int) error { return d.SetGold(n) })})
		}
		dbDir := f.DB.Dir
		if !f.DB.Loaded() {
			dbDir = "não encontrado"
		}
		if clock != "" || steps > 0 {
			rows = append(rows,
				row{name: "Tempo de jogo", value: cmp.Or(clock, "—")},
				row{name: "Passos", value: strconv.Itoa(steps)})
		}
		rows = append(rows,
			row{name: "Motor", value: f.Doc.Engine()},
			row{name: "Formato", value: f.Doc.Container()},
			row{name: "Banco de dados do jogo", value: dbDir})
		var quick []row
		if !slices.Contains(missing, save.SectionParty) {
			for _, q := range save.QuickLabels {
				quick = append(quick, m.quickRow(q.Label, func() error { return f.Quick(q.Action) }))
			}
		}
		for _, k := range []struct {
			kind  gamedb.Kind
			label string
			qty   int
		}{{gamedb.Items, "Todos os itens × 99", 99}, {gamedb.Weapons, "Todas as armas × 1", 1}, {gamedb.Armors, "Todas as armaduras × 1", 1}} {
			if !slices.Contains(missing, save.Section(k.kind)) {
				quick = append(quick, m.quickRow(k.label, func() error { _, err := f.UnlockAll(k.kind, k.qty); return err }))
			}
		}
		if len(quick) > 0 {
			rows = append(append(rows, row{name: "Ações rápidas", header: true}), quick...)
		}
	case tabItems, tabWeapons, tabArmors:
		kind := gamedb.Kinds[m.tab-tabItems]
		for _, it := range f.Inventory(kind, m.catalog) {
			rows = append(rows, row{name: fmt.Sprintf("%5s  %s", it.ID, it.Name), value: strconv.Itoa(it.Quantity),
				edit: m.numeric(func(d save.Document, n int) error { return d.SetItem(kind, it.ID, n) })})
		}
	case tabParty:
		for _, a := range f.Doc.Actors() {
			title := a.Name
			if a.InParty {
				title += " · no grupo"
			}
			rows = append(rows, row{name: title, header: true})
			for _, s := range a.Stats {
				r := row{name: s.Label, value: strconv.Itoa(s.Value)}
				if !s.ReadOnly {
					r.edit = m.numeric(func(d save.Document, n int) error { return d.SetActor(a.ID, s.Key, n) })
				}
				rows = append(rows, r)
			}
		}
	case tabSwitches:
		for _, s := range f.Doc.Switches() {
			value := "desligado"
			if s.Value {
				value = "ligado"
			}
			rows = append(rows, row{name: fmt.Sprintf("%5d  %s", s.ID, s.Name), value: value, act: func(m *Model) tea.Cmd {
				if err := f.Edit(func(d save.Document) error { return d.SetSwitch(s.ID, !s.Value) }); err != nil {
					m.fail(err)
				}
				m.refresh()
				return nil
			}})
		}
	case tabVariables:
		for _, v := range f.Doc.Variables() {
			r := row{name: fmt.Sprintf("%5d  %s", v.ID, v.Name), value: v.Value}
			if !v.Fixed {
				r.edit = func(input string) error {
					return f.Edit(func(d save.Document) error { return d.SetVariable(v.ID, input) })
				}
			}
			rows = append(rows, r)
		}
	case tabTree:
		if tree, ok := f.Doc.(save.Tree); ok {
			rows = m.treeRows(tree)
		}
	}
	return rows
}

func (m *Model) applyFilter() {
	m.visible = m.visible[:0]
	needle := strings.ToLower(m.filter)
	for i, r := range m.rows {
		if needle == "" || strings.Contains(strings.ToLower(r.name), needle) {
			m.visible = append(m.visible, i)
		}
	}
	m.cursor = max(0, min(m.cursor, len(m.visible)-1))
	m.skipHeader(1)
}

func (m *Model) skipHeader(dir int) {
	for m.cursor >= 0 && m.cursor < len(m.visible) && m.rows[m.visible[m.cursor]].header {
		m.cursor += dir
	}
	if m.cursor < 0 {
		m.cursor = 0
		m.skipHeader(1)
	}
	m.cursor = min(m.cursor, max(0, len(m.visible)-1))
}

func (m *Model) move(delta int) {
	m.cursor = max(0, min(m.cursor+delta, len(m.visible)-1))
	m.skipHeader(cmp.Compare(delta, 0))
}

func (m *Model) current() *row {
	if m.cursor < len(m.visible) {
		return &m.rows[m.visible[m.cursor]]
	}
	return nil
}

func (m *Model) ask(mode inputMode, value string) tea.Cmd {
	m.mode = mode
	m.input.EchoMode = textinput.EchoNormal
	if mode == inputPassword {
		m.input.EchoMode = textinput.EchoPassword
	}
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

type doneMsg struct {
	text string
	err  error
}

type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) run(work func(unpack.Progress) (string, error)) tea.Cmd {
	m.busy = true
	m.progress.Store(nil)
	m.say("Trabalhando…")
	return tea.Batch(tick(), func() tea.Msg {
		text, err := work(func(done, total int, path string) {
			s := fmt.Sprintf("%d/%d  %s", done, total, path)
			m.progress.Store(&s)
		})
		return doneMsg{text, err}
	})
}

// guard pede confirmação antes de uma ação que descartaria alterações.
func (m *Model) guard(action func(m *Model) tea.Cmd) tea.Cmd {
	if m.file == nil || !m.file.Dirty() {
		return action(m)
	}
	m.confirm = action
	m.status, m.isError = "Há alterações não gravadas. Descartar? (s/n)", true
	return nil
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		if !m.busy {
			return m, nil
		}
		if s := m.progress.Load(); s != nil {
			m.say("%s", *s)
		}
		return m, tick()
	case doneMsg:
		m.busy = false
		if msg.err != nil {
			m.fail(msg.err)
			return m, nil
		}
		m.inspect(m.game.Root)
		m.say("%s", msg.text)
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch {
	case m.busy:
		if key == "ctrl+c" {
			return tea.Quit
		}
		return nil
	case m.confirm != nil:
		action := m.confirm
		m.confirm, m.status = nil, ""
		if key == "s" || key == "S" {
			return action(m)
		}
		return nil
	case m.mode != inputNone:
		return m.inputKey(msg)
	}

	quit := func(*Model) tea.Cmd { return tea.Quit }
	page := max(1, m.listHeight()-1)
	switch key {
	case "ctrl+c", "q":
		return m.guard(quit)
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.refresh()
			return nil
		}
		if m.screen == screenHome {
			return tea.Quit
		}
		if m.insideNode() {
			m.leaveNode()
			return nil
		}
		return m.guard(func(m *Model) tea.Cmd { m.status = ""; m.home(); return nil })
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup":
		m.move(-page)
	case "pgdown":
		m.move(page)
	case "home":
		m.move(-len(m.rows))
	case "end":
		m.move(len(m.rows))
	case "/":
		return m.ask(inputFilter, m.filter)
	case "enter", " ":
		r := m.current()
		switch {
		case r == nil:
		case r.edit != nil:
			cmd := m.ask(inputEdit, r.value)
			if m.input.Value() != r.value {
				// O campo tem uma linha só e tamanho limitado: confirmar gravaria o
				// texto já alterado por ele.
				m.mode = inputNone
				m.fail(errors.New("este texto tem quebras de linha ou é longo demais para editar no terminal"))
				return nil
			}
			return cmd
		case r.act != nil:
			return r.act(m)
		}
	default:
		if m.screen == screenEditor {
			m.editorKey(key)
		}
	}
	return nil
}

func (m *Model) editorKey(key string) {
	switch key {
	case "tab", "right", "l":
		m.turnTab(1)
	case "shift+tab", "left", "h":
		m.turnTab(-1)
	case "a":
		if m.tab >= tabItems && m.tab <= tabArmors {
			m.catalog = !m.catalog
			m.refresh()
			if m.catalog && !m.file.DB.Loaded() {
				m.fail(errors.New("o banco de dados do jogo não foi encontrado; só aparecem os itens do save"))
			}
		}
	case "u", "ctrl+z":
		m.travel(m.file.Undo, "Desfeito", "Nada a desfazer")
	case "r", "ctrl+y":
		m.travel(m.file.Redo, "Refeito", "Nada a refazer")
	case "s", "ctrl+s":
		if err := m.file.Save(""); err != nil {
			m.fail(err)
			return
		}
		m.say("Gravado em %s (o original está em .bak)", m.file.Path)
	}
}

func (m *Model) travel(step func() (bool, error), did, nothing string) {
	ok, err := step()
	switch {
	case err != nil:
		m.fail(err)
	case ok:
		m.say("%s", did)
	default:
		m.say("%s", nothing)
	}
	m.refresh()
}

func (m *Model) inputKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+c":
		m.mode = inputNone
		return m.guard(func(*Model) tea.Cmd { return tea.Quit })
	case "esc":
		if m.mode == inputFilter {
			m.filter = ""
			m.applyFilter()
		}
		m.mode = inputNone
		m.input.Reset()
		return nil
	case "enter":
		mode, value := m.mode, m.input.Value()
		m.mode = inputNone
		m.input.Reset()
		switch mode {
		case inputEdit:
			if r := m.current(); r != nil {
				if err := r.edit(value); err != nil {
					m.fail(err)
				} else {
					m.status = ""
				}
				m.refresh()
			}
		case inputPath:
			return m.open(expandHome(strings.TrimSpace(value)))
		case inputPassword:
			return m.openSave(m.locked, value)
		}
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.mode == inputFilter {
		m.filter = m.input.Value()
		m.applyFilter()
	}
	return cmd
}

func expandHome(path string) string {
	if rest, ok := strings.CutPrefix(path, "~"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return home + rest
		}
	}
	return path
}

func (m *Model) listHeight() int { return max(3, m.height-7) }

var (
	selected = lipgloss.NewStyle().Background(theme.BgRaised).Foreground(theme.TextPrimary).Bold(true)
	errStyle = lipgloss.NewStyle().Foreground(theme.StatusError)
	okStyle  = lipgloss.NewStyle().Foreground(theme.StatusSuccess)
	tabOn    = lipgloss.NewStyle().Foreground(theme.AccentSlime).Bold(true).Underline(true)
)

func (m *Model) View() string {
	var b strings.Builder
	b.WriteString(theme.StyleAccent.Render("Save Maker") + "  " + theme.StyleHeader.Render(fit(m.title(), m.width-len("Save Maker  "))) + "\n")
	if m.screen == screenEditor {
		var tabs []string
		for _, i := range m.tabs() {
			style := theme.StyleMuted
			if i == m.tab {
				style = tabOn
			}
			tabs = append(tabs, style.Render(tabNames[i]))
		}
		b.WriteString(strings.Join(tabs, "  "))
	}
	b.WriteString("\n\n")

	height := m.listHeight()
	start := max(0, min(m.cursor-height/2, len(m.visible)-height))
	for i := start; i < start+height; i++ {
		if i < len(m.visible) {
			b.WriteString(m.renderRow(m.rows[m.visible[i]], i == m.cursor))
		} else if i == 0 {
			b.WriteString(theme.StyleMuted.Render("  Nada a mostrar aqui."))
		}
		b.WriteString("\n")
	}

	b.WriteString("\n")
	switch {
	case m.mode == inputFilter:
		b.WriteString("Filtrar: " + m.input.View())
	case m.mode == inputPath:
		b.WriteString("Caminho: " + m.input.View())
	case m.mode == inputPassword:
		b.WriteString(fit(m.prompt, m.width-12) + ": " + m.input.View())
	case m.isError:
		b.WriteString(errStyle.Render(fit(m.status, m.width)))
	default:
		b.WriteString(okStyle.Render(fit(m.status, m.width)))
	}
	b.WriteString("\n" + theme.StyleMuted.Render(fit(m.help(), m.width)))
	return b.String()
}

func (m *Model) title() string {
	switch m.screen {
	case screenGame:
		return m.game.Title
	case screenEditor:
		mark := ""
		if m.file.Dirty() {
			mark = " " + theme.SymBullet + " não gravado"
		}
		return library.Title(library.GameDir(filepath.Dir(m.file.Path)), m.file.DB.Title) + " · " + filepath.Base(m.file.Path) + mark
	}
	return "Ferramentas para RPG Maker"
}

func (m *Model) help() string {
	if m.mode != inputNone {
		return "Enter confirma · Esc cancela"
	}
	switch m.screen {
	case screenEditor:
		help := "Tab muda de aba · Enter edita · / filtra · u desfaz · r refaz · s grava · Esc volta · q sai"
		if m.tab >= tabItems && m.tab <= tabArmors {
			help = "a mostra o catálogo do jogo · " + help
		}
		if m.insideNode() {
			help = strings.Replace(help, "Esc volta", "Esc sobe um nível", 1)
		}
		return help
	case screenGame:
		return "Enter executa · Esc volta · q sai"
	}
	return "Enter abre · / filtra · q sai"
}

func fit(s string, width int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if lipgloss.Width(s) <= width {
		return s
	}
	// Textos de milhares de caracteres travariam o corte de um em um.
	if r, limit := []rune(s), 4*max(0, width); len(r) > limit {
		s = string(r[:limit])
	}
	for lipgloss.Width(s) > width-1 && s != "" {
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	return s + "…"
}

func (m *Model) renderRow(r row, current bool) string {
	if r.header {
		return theme.StyleAccent.Render(fit(r.name, m.width))
	}
	mark := "  "
	if current {
		mark = theme.SymArrow + " "
	}
	nameWidth := max(20, m.width*3/5)
	valueWidth := max(8, m.width-nameWidth-4)
	name := r.name
	if r.note != "" {
		name += "  (" + r.note + ")"
	}
	name = fit(name, nameWidth)
	name += strings.Repeat(" ", max(0, nameWidth-lipgloss.Width(name)))
	if current && m.mode == inputEdit {
		m.input.Width = valueWidth - 2
		return selected.Render(mark+name) + " " + m.input.View()
	}
	line := mark + name + " " + fit(r.value, valueWidth)
	switch {
	case current:
		return selected.Render(line)
	case r.edit == nil && r.act == nil:
		return theme.StyleMuted.Render(line)
	}
	return line
}

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	tea "github.com/charmbracelet/bubbletea"
)

func openModel(t *testing.T) (*Model, string) {
	t.Helper()
	data, err := os.ReadFile("../../../tests/fixtures/file2.rpgsave")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "save", "file2.rpgsave")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, data, 0o644)
	lib, _ := library.Load(filepath.Join(dir, "library.json"))
	return New(lib, path), path
}

var special = map[string]tea.KeyType{
	"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "down": tea.KeyDown, "ctrl+u": tea.KeyCtrlU, "ctrl+s": tea.KeyCtrlS, "ctrl+c": tea.KeyCtrlC,
}

type jsonTree struct {
	save.Document
	save.Tree
}

// treeDoc é um formato só de árvore: TreeOnly encobre os dados de RPG do JSON.
type treeDoc struct {
	save.TreeOnly
	jsonTree
}

func (d treeDoc) Children(path []string) ([]save.Node, error) {
	nodes, err := d.jsonTree.Children(path)
	for i := range nodes {
		nodes[i].ReadOnly = nodes[i].Key == "raw"
	}
	return nodes, err
}

func openTree(t *testing.T, text string) *Model {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "save.json")
	os.WriteFile(path, []byte(text), 0o644)
	lib, _ := library.Load(filepath.Join(dir, "library.json"))
	m := New(lib, path)
	m.file.Doc = treeDoc{jsonTree: jsonTree{m.file.Doc, m.file.Doc.(save.Tree)}}
	m.refresh()
	return m
}

func press(m *Model, keys ...string) (last tea.Cmd) {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if typ, ok := special[k]; ok {
			msg = tea.KeyMsg{Type: typ}
		}
		_, last = m.Update(msg)
	}
	return last
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestEditGoldAndSave(t *testing.T) {
	m, path := openModel(t)
	press(m, "enter", "ctrl+u", "777", "enter")
	if !strings.Contains(m.View(), "777") || !m.file.Dirty() {
		t.Fatalf("ouro não mudou:\n%s", m.View())
	}
	press(m, "ctrl+s")
	f, err := save.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := f.Doc.Gold(); g != 777 {
		t.Errorf("ouro gravado: %d", g)
	}
}

func TestInvalidNumberShowsErrorAndKeepsValue(t *testing.T) {
	m, _ := openModel(t)
	press(m, "enter", "ctrl+u", "abc", "enter")
	if !m.isError || m.file.Dirty() {
		t.Errorf("status %q", m.status)
	}
}

func TestQuitAsksBeforeDiscarding(t *testing.T) {
	m, _ := openModel(t)
	press(m, "enter", "ctrl+u", "5", "enter")
	if quits(press(m, "q")) || quits(press(m, "n")) {
		t.Fatal("saiu sem confirmar")
	}
	if !quits(press(m, "q", "s")) {
		t.Error("confirmar deveria sair")
	}
}

func TestFilterAndToggleSwitch(t *testing.T) {
	m, _ := openModel(t)
	press(m, "tab", "tab", "tab", "tab", "tab", "/", "   12 ", "enter")
	if len(m.visible) != 1 {
		t.Fatalf("%d linhas filtradas", len(m.visible))
	}
	before := m.file.Doc.Switches()[11].Value
	press(m, "enter")
	if m.file.Doc.Switches()[11].Value == before {
		t.Error("Enter não alternou o switch")
	}
}

func TestEveryTabFitsTheTerminal(t *testing.T) {
	m, _ := openModel(t)
	if len(m.tabs()) != len(tabNames) {
		t.Fatalf("um save do MV tem todas as abas, mas só aparecem %v", m.tabs())
	}
	for _, size := range [][2]int{{120, 40}, {60, 15}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for range tabNames {
			if n := strings.Count(m.View(), "\n") + 1; n > size[1] {
				t.Errorf("aba %s usa %d linhas de %d", tabNames[m.tab], n, size[1])
			}
			press(m, "tab")
		}
	}
}

func TestTreeTabEditsNestedValue(t *testing.T) {
	m := openTree(t, `{"version":3,"player":{"name":"Ana","slots":[{"id":1},{"id":7,"raw":"00ff"}]}}`)
	view := func(want string) {
		t.Helper()
		if !strings.Contains(m.View(), want) {
			t.Fatalf("faltou %q em:\n%s", want, m.View())
		}
	}
	for _, label := range []string{"Itens", "Grupo", "Switches", "Variáveis", "Passos", "Ações rápidas"} {
		if strings.Contains(m.View(), label) {
			t.Errorf("%s não existe neste formato e não deveria aparecer", label)
		}
	}
	press(m, "tab", "down", "enter", "down", "enter", "down", "enter")
	view("player › slots › 1")
	press(m, "enter", "ctrl+u", "42", "enter")
	view("42")
	if !m.file.Dirty() {
		t.Error("a edição não marcou o save como alterado")
	}
	press(m, "u")
	if strings.Contains(m.View(), "42") || m.file.Dirty() {
		t.Errorf("não desfez:\n%s", m.View())
	}
	press(m, "r")
	view("42")

	press(m, "down", "enter")
	if m.mode != inputNone || m.current().name != "raw" {
		t.Error("um nó só para leitura não pode abrir o campo de edição")
	}

	press(m, "esc")
	if m.current().name != "1" {
		t.Errorf("subir um nível deveria voltar ao nó aberto, e não a %q", m.current().name)
	}
	press(m, "esc", "esc")
	if m.screen != screenEditor || len(m.path) != 0 || m.current().name != "player" {
		t.Errorf("caminho %v, tela %d", m.path, m.screen)
	}
}

func TestTreeListsWholeLevel(t *testing.T) {
	m := openTree(t, `{"list":[`+strings.Repeat("0,", 4999)+`0]}`)
	press(m, "tab", "enter")
	if len(m.visible) != 5001 { // com a linha do caminho
		t.Errorf("%d linhas", len(m.visible))
	}
}

func TestTreeTextWithControlCharacters(t *testing.T) {
	m := openTree(t, `{"text":"a\u001b[31m\nb"}`)
	press(m, "tab")
	if strings.Contains(m.View(), "\x1b[31m") {
		t.Error("o texto do jogo não pode controlar o terminal")
	}
	press(m, "enter")
	if m.mode != inputNone || !m.isError {
		t.Error("o campo de uma linha apagaria as quebras do texto; esperava uma recusa")
	}
	press(m, "esc")
	if m.screen != screenHome {
		t.Error("na raiz da árvore, Esc volta ao início")
	}
}

// Undo pode remover o nó aberto: o MV cria a bolsa de itens na primeira edição.
func TestTreeSurvivesUndoOfOpenNode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.json")
	os.WriteFile(path, []byte(`{"party":{"_gold":1}}`), 0o644)
	lib, _ := library.Load(filepath.Join(dir, "library.json"))
	m := New(lib, path)
	if err := m.file.Edit(func(d save.Document) error { return d.SetItem("items", "1", 2) }); err != nil {
		t.Fatal(err)
	}
	m.tab, m.path = tabTree, []string{"party", "_items"}
	m.refresh()
	press(m, "u")
	if len(m.path) != 1 || m.current().name != "_gold" {
		t.Errorf("caminho %v:\n%s", m.path, m.View())
	}
}

func TestFitCutsHugeTextQuickly(t *testing.T) {
	start := time.Now()
	if got := fit(strings.Repeat("剣", 1<<20), 10); got != "剣剣剣剣…" {
		t.Errorf("got %q", got)
	}
	if got := fit("texto", -5); got != "…" {
		t.Errorf("terminal estreito demais: %q", got)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("levou %s", d)
	}
}

// Dois campos podem ter o mesmo valor e tipos diferentes; quem edita precisa ver
// o tipo, e o nome sozinho continua servindo para voltar ao nó.
func TestTreeShowsStoredType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "SaveFile.es3")
	os.WriteFile(path, []byte(`{"gold":{"__type":"int","value":5},"hero":{"__type":"Hero","value":{"hp":1}}}`), 0o644)
	lib, _ := library.Load(filepath.Join(dir, "library.json"))
	m := New(lib, path)
	press(m, "tab")
	for _, want := range []string{"gold  (int)", "hero  (Hero)"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("faltou %q em:\n%s", want, m.View())
		}
	}
	press(m, "down", "enter", "esc")
	if r := m.rows[m.visible[m.cursor]]; r.name != "hero" {
		t.Errorf("o cursor voltou para %q", r.name)
	}
}

func TestLockedSaveAsksForThePassword(t *testing.T) {
	const password = "teste-çã-7f3a" // inventada, só do arquivo de teste
	data, err := os.ReadFile("../../save/testdata/easysave-senha.es3")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, libPath := filepath.Join(dir, "SaveFile.es3"), filepath.Join(dir, "library.json")
	os.WriteFile(path, data, 0o644)
	lib, _ := library.Load(libPath)
	m := New(lib, path)
	if m.mode != inputPassword || !strings.Contains(m.View(), "Senha de SaveFile.es3") {
		t.Fatalf("não pediu a senha:\n%s", m.View())
	}

	press(m, "abc", "esc")
	if m.mode != inputNone || m.screen != screenHome || m.file != nil || m.status != "" || m.input.Value() != "" || len(lib.Recent) != 0 {
		t.Errorf("desistir mudou a tela:\n%s", m.View())
	}

	press(m, "enter", "ctrl+u", path, "enter")
	press(m, "errada")
	if strings.Contains(m.View(), "errada") {
		t.Errorf("a senha aparece:\n%s", m.View())
	}
	press(m, "enter")
	if m.mode != inputPassword || !strings.Contains(m.View(), "Senha errada ou arquivo danificado") {
		t.Fatalf("senha errada:\n%s", m.View())
	}
	press(m, password)
	if strings.Contains(m.View(), password) {
		t.Errorf("a senha aparece:\n%s", m.View())
	}
	press(m, "enter")
	if m.screen != screenEditor || !strings.Contains(m.View(), "250") {
		t.Fatalf("a senha certa não abriu:\n%s", m.View())
	}
	// O próximo campo volta a mostrar o que se digita.
	press(m, "enter", "ctrl+u", "777")
	if !strings.Contains(m.View(), "777") {
		t.Errorf("o ouro ficou oculto:\n%s", m.View())
	}
	press(m, "enter", "ctrl+s")
	if m.isError {
		t.Fatal(m.status)
	}
	f, err := save.OpenWithPassword(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := f.Doc.Gold(); g != 777 {
		t.Errorf("ouro gravado: %d", g)
	}
	if stored, err := os.ReadFile(libPath); err != nil || strings.Contains(string(stored), password) {
		t.Errorf("a biblioteca guarda a senha: %v", err)
	}

	os.WriteFile(path, data[:len(data)-32], 0o644)
	m = New(lib, path)
	press(m, password, "enter")
	if m.mode != inputNone || !m.isError || !strings.Contains(m.status, "danificado") || strings.Contains(m.status, password) {
		t.Errorf("save cortado: %q", m.status)
	}
}

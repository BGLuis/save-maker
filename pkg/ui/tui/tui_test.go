package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

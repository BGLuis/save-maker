package native

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/egoist/mygo/ui"
)

// searchFor abre a paleta e digita nela.
func (h *harness) searchFor(text string) {
	h.t.Helper()
	h.Key(ui.Cmd, ui.KeyK)
	if !h.a.search.open {
		h.t.Fatal("a busca não abriu")
	}
	h.Type(text)
}

func (h *harness) searchTitles() []string {
	var out []string
	for _, g := range h.a.search.groups {
		for _, e := range g.entries {
			out = append(out, e.title)
		}
	}
	return out
}

func TestSearchRanksAndCaps(t *testing.T) {
	var list []searchEntry
	for i, name := range []string{"Super Poção", "Poção", "Poção maior", "Antipoção", "Éter"} {
		list = append(list, entry(foundItems, name, "", paddedID(string(rune('1'+i))), func() {}))
	}
	titles := func(query string) (out []string) {
		for _, g := range find(query, list) {
			for _, e := range g.entries {
				out = append(out, e.title)
			}
		}
		return out
	}
	for query, want := range map[string][]string{
		"pocao":       {"Poção", "Poção maior", "Super Poção", "Antipoção"},
		"maior POÇÃO": {"Poção maior"},
		"5":           {"Éter"},
		"005":         {"Éter"},
		"0005":        {"Éter"},
		"nada":        nil,
	} {
		if got := titles(query); !slices.Equal(got, want) {
			t.Errorf("%q: %v", query, got)
		}
	}
	for range 10 {
		list = append(list, entry(foundItems, "Poção", "", "", func() {}))
	}
	if g := find("pocao", list)[0]; len(g.entries) != groupCap || g.more != 14-groupCap {
		t.Errorf("limite: %d, mais %d", len(g.entries), g.more)
	}
}

func TestSearchOpensHeroAndUnownedItem(t *testing.T) {
	path := mvSave(t, true)
	h := openFile(t, path)
	h.searchFor("lirio")
	h.Key(0, ui.KeyEnter)
	if h.a.search.open || h.a.screen != charactersView || h.a.doc.chars.hero != "2" || !h.a.byKey {
		t.Fatalf("herói: %v %v %q", h.a.search.open, h.a.screen, h.a.doc.chars.hero)
	}
	h.searchFor("eter")
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
	if h.a.screen != inventoryView || !h.a.doc.inv.all {
		t.Fatalf("item: %v %v", h.a.screen, h.a.doc.inv.all)
	}
	h.has("Éter", "não possui")
	if h.a.doc.f.Dirty() || h.a.doc.f.CanUndo() {
		t.Error("procurar um item não muda o save")
	}
	h.searchFor("escudo")
	h.Key(0, ui.KeyEnter)
	if h.a.doc.kind() != gamedb.Armors {
		t.Errorf("categoria: %v", h.a.doc.kind())
	}
	h.atRest()
}

func TestSearchKeyboardAndPointer(t *testing.T) {
	h := openFile(t, mvSave(t, true))
	h.searchFor("")
	s := &h.a.search
	first := h.searchTitles()[0]
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyUp)
	if s.selected != 1 {
		t.Fatalf("setas: %d", s.selected)
	}
	// O ponteiro parado sobre uma linha não escolhe; ao se mover, sim.
	r, ok := h.Find("Resultado: " + first)
	if !ok {
		t.Fatal("sem a primeira linha")
	}
	h.Move(r.X+20, r.Y+10)
	h.Key(0, ui.KeyDown)
	h.Frame()
	if s.selected != 1 {
		t.Errorf("o mouse parado roubou a escolha: %d", s.selected)
	}
	h.Move(r.X+24, r.Y+12)
	h.Frame()
	if s.selected != 0 {
		t.Errorf("o mouse em movimento não escolheu: %d", s.selected)
	}
	h.Type("pocao")
	if s.selected != 0 {
		t.Errorf("o texto novo volta ao primeiro: %d", s.selected)
	}
	h.Key(0, ui.KeyEscape)
	if s.open || h.a.screen != saveView {
		t.Error("Esc fecha sem escolher")
	}
}

func TestSearchHoldsTheShortcutsAndGivesFocusBack(t *testing.T) {
	path := mvSave(t, false)
	original := read(t, path)
	h := openFile(t, path)
	h.typeGold("100")
	h.click("Ouro") // Ctrl+K vale com um campo em foco
	h.searchFor("")
	for _, k := range []ui.Key{ui.KeyS, ui.KeyZ, ui.Key3, ui.Key0} {
		h.Key(ui.Cmd, k)
	}
	if h.a.doc.gold != 100 || h.a.screen != saveView || !bytes.Equal(read(t, path), original) {
		t.Fatalf("um atalho agiu atrás da busca: %d %v", h.a.doc.gold, h.a.screen)
	}
	h.Key(0, ui.KeyEscape)
	h.Key(ui.Cmd, ui.KeyA)
	h.Type("42")
	if h.a.doc.draft != "42" {
		t.Errorf("o foco não voltou ao campo: %q", h.a.doc.draft)
	}
	h.searchFor("")
	h.Key(ui.Cmd, ui.KeyK)
	if h.a.search.open {
		t.Error("Ctrl+K também fecha")
	}
}

func TestSearchTakesDroppedFiles(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	h.searchFor("x")
	other := mvSave(t, false)
	h.drop(other)
	h.Advance(time.Second)
	if h.a.search.open || h.a.doc.f.Path != other {
		t.Errorf("%v %s", h.a.search.open, h.a.doc.f.Path)
	}
}

func TestSearchTreePathAndWithoutSave(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	h.searchFor("party._gold")
	h.has("Resultado: party._gold")
	h.Key(0, ui.KeyEnter)
	if h.a.screen != treeView {
		t.Errorf("árvore: %v", h.a.screen)
	}
	h.searchFor("party._nada")
	if got := h.searchTitles(); len(got) != 0 {
		t.Errorf("caminho que não existe: %v", got)
	}

	path := mvSave(t, false)
	lib := openFile(t, path).a.lib
	clean := start(t, lib, t.TempDir(), 1120, 740)
	clean.searchFor("file1")
	clean.Key(0, ui.KeyEnter)
	clean.finish()
	clean.Advance(time.Second)
	if clean.a.doc == nil || clean.a.doc.f.Path != path {
		t.Errorf("o recente não abriu: %q", clean.Texts())
	}
}

func TestSaveAs(t *testing.T) {
	path := mvSave(t, false)
	original := read(t, path)
	h := openFile(t, path)
	dir := filepath.Dir(path)
	saveAs := func(target string) {
		t.Helper()
		h.a.saveDialog = func(string, string) (string, error) { return target, nil }
		h.Key(ui.Cmd|ui.Shift, ui.KeyS)
		h.deliver()
	}
	h.typeGold("100")
	saveAs("")
	if h.a.doc.f.Path != path || !h.a.doc.f.Dirty() {
		t.Fatal("cancelar não muda nada")
	}
	saveAs(filepath.Join(dir, "file2.rmmzsave"))
	h.has("use a extensão .rpgsave")
	if _, err := os.Stat(filepath.Join(dir, "file2.rmmzsave")); err == nil {
		t.Error("gravou com a extensão de outro formato")
	}

	other := write(t, filepath.Join(dir, "file3.rpgsave"), mvBody)
	saveAs(filepath.Join(dir, "file3")) // sem extensão, o diálogo não perguntou sobre file3.rpgsave
	h.has("já existe")
	if string(read(t, other)) != mvBody {
		t.Error("trocou um arquivo sem perguntar")
	}

	saveAs(filepath.Join(dir, "file2"))
	target := filepath.Join(dir, "file2.rpgsave")
	if h.a.doc.f.Path != target || h.a.doc.name != "file2.rpgsave" || h.a.doc.f.Dirty() || gold(t, target) != 100 {
		t.Fatalf("%s %q", h.a.doc.f.Path, h.Texts())
	}
	if !bytes.Equal(read(t, path), original) {
		t.Error("o original mudou")
	}
	if h.a.lib.Recent[0].Path != target {
		t.Errorf("recentes: %v", h.a.lib.Recent)
	}
	h.has("Salvo como file2.rpgsave")
	if h.HasText("cópia") {
		t.Errorf("não havia o que copiar: %q", h.Texts())
	}

	saveAs(other)
	if !bytes.Equal(read(t, other+".bak"), []byte(mvBody)) || gold(t, other) != 100 {
		t.Error("o slot trocado precisa de .bak")
	}
	h.has("Salvo como file3.rpgsave")
	if h.HasText("Salvo como file3.rpgsave (") {
		t.Errorf("a cópia de sempre não precisa de aviso: %q", h.Texts())
	}

	h.typeGold("7")
	saveAs(other) // o próprio arquivo é um salvar comum
	if gold(t, other) != 7 || !bytes.Equal(read(t, other+".bak"), []byte(mvBody)) {
		t.Error("salvar como sobre si mesmo")
	}
}

func TestSaveAsWithInvalidValueOrSwitchedSave(t *testing.T) {
	path := mvSave(t, false)
	h := openFile(t, path)
	target := filepath.Join(filepath.Dir(path), "file2.rpgsave")
	asked := 0
	h.a.saveDialog = func(string, string) (string, error) { asked++; return target, nil }
	h.click("Ouro")
	h.Key(ui.Cmd, ui.KeyA)
	h.Type("abc")
	h.Key(ui.Cmd|ui.Shift, ui.KeyS)
	if h.a.picking || asked != 0 {
		t.Fatal("um valor inválido abriu o diálogo")
	}
	h.typeGold("5")
	h.Key(ui.Cmd|ui.Shift, ui.KeyS)
	h.a.doc = newOpenSave(h.a.doc.f, time.Time{})
	h.deliver()
	if _, err := os.Stat(target); err == nil {
		t.Error("gravou depois de o save aberto mudar")
	}
}

// O menu do botão leva ao Salvar como e, quando o topo aperta, ao Exportar.
func TestTopbarFitsAndKeepsExport(t *testing.T) {
	for _, size := range [][2]int{{860, 560}, {1120, 740}, {1440, 900}} {
		h := start(t, nil, t.TempDir(), size[0], size[1])
		h.a.open(mvSave(t, true))
		h.finish()
		h.Advance(time.Second)
		h.typeGold("1")
		for _, s := range []screen{saveView, charactersView, inventoryView, switchesView, treeView} {
			h.a.screen = s
			h.Frame()
			h.Advance(time.Second)
			for _, label := range []string{"Buscar no save", "Desfazer", "Refazer", "Salvar", "Mais formas de salvar"} {
				r, ok := h.Find(label)
				if !ok || r.W < 20 || r.X < sidebarWidth || r.X+r.W > float32(size[0]) || r.Y+r.H > topbarHeight {
					t.Errorf("%v tela %d: %q em %v", size, s, label, r)
				}
			}
		}
		h.click("Mais formas de salvar")
		if got := h.Menu(); got != nil {
			t.Errorf("o menu é desenhado na janela: %v", got)
		}
		h.has("Salvar como…", "Exportar JSON…")
	}
}

func TestSearchClicksAndSettles(t *testing.T) {
	h := openFile(t, mvSave(t, true))
	h.SetPreferences(ui.Preferences{})
	h.click("Buscar no save")
	h.Advance(time.Second)
	// Um clique no cabeçalho de um grupo não tira o teclado do campo.
	h.click("AÇÕES")
	h.Type("inventario")
	if h.a.search.query != "inventario" {
		t.Fatalf("o campo perdeu o foco: %q", h.a.search.query)
	}
	h.atRest()
	h.click("Resultado: Inventário")
	if h.a.search.open || h.a.screen != inventoryView {
		t.Fatalf("o clique não escolheu: %v", h.a.screen)
	}
	h.atRest()
}

func TestSearchClearsRecents(t *testing.T) {
	path := mvSave(t, true)
	h := openFile(t, path)
	if len(h.a.lib.Recent) != 1 {
		t.Fatalf("recentes: %v", h.a.lib.Recent)
	}
	h.searchFor("limpar recentes")
	h.Key(0, ui.KeyEnter)
	if len(h.a.lib.Recent) != 0 || len(h.a.lib.Games) != 1 {
		t.Errorf("só os recentes deveriam sair: %v, %v", h.a.lib.Recent, h.a.lib.Games)
	}
	if string(read(t, path)) != mvBody {
		t.Error("o save não podia ser tocado")
	}
}

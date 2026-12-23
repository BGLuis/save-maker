package native

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

// read entrega as leituras de fundo até não faltar nenhuma.
func (h *harness) read() {
	h.t.Helper()
	h.Frame()
	for h.a.reading > 0 {
		select {
		case fn := <-h.reads:
			fn()
			h.Frame()
		case <-time.After(10 * time.Second):
			h.t.Fatal("a leitura não respondeu")
		}
	}
}

func shelfSave(gold int) string {
	return fmt.Sprintf(`{"system":{"_framesOnSave":180000},"party":{"_gold":%d,"_steps":7,"_actors":[1],"_items":{},"_weapons":{},"_armors":{}},
"actors":{"_data":[null,{"_actorId":1,"_name":"Iroha","_level":8,"_classId":1,"_hp":20,"_mp":5}]}}`, gold)
}

// shelfGame é um jogo MV com um save por nome.
func shelfGame(t *testing.T, parent, name string, saves ...string) string {
	t.Helper()
	root := filepath.Join(parent, name)
	write(t, filepath.Join(root, "www", "js", "rpg_core.js"), "x")
	for i, save := range saves {
		write(t, filepath.Join(root, "www", "save", save), shelfSave(100*(i+1)))
	}
	return root
}

// shelf abre a janela já na biblioteca, com os jogos registrados na ordem dada: o
// último é o mais recente.
func shelf(t *testing.T, roots ...string) *harness {
	t.Helper()
	dir := t.TempDir()
	lib, err := library.Load(filepath.Join(dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if err := lib.Add(root, filepath.Join(root, "www", "save"), "RPG Maker MV"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // LastOpened tem resolução de milissegundos
	}
	h := start(t, lib, dir, 1440, 900)
	h.Key(ui.Cmd, ui.Key0)
	h.read()
	return h
}

// shelfDisk é o conteúdo e a data de tudo dentro de root.
func shelfDisk(t *testing.T, root string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		fmt.Fprintln(&out, path, info.ModTime().UnixNano(), string(read(t, path)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestLibraryPreviewIsReadOnly(t *testing.T) {
	root := shelfGame(t, t.TempDir(), "Academia", "file1.rpgsave", "file2.rpgsave")
	write(t, filepath.Join(root, "www", "save", "file3.rpgsave"), "quebrado")
	h := shelf(t, root)
	lib := filepath.Join(filepath.Dir(h.a.settingsPath), "library.json")
	before := shelfDisk(t, root) + string(read(t, lib))
	h.a.scanLibrary()
	h.read()
	h.has("1 jogo · 3 saves", "0h 50m", "100 G", "200 G", "Iroha", "Não consegui ler", "Nunca aberto")
	if shelfDisk(t, root)+string(read(t, lib)) != before || len(h.a.lib.Recent) != 0 {
		t.Error("a prévia gravou alguma coisa")
	}
	h.atRest()
}

func TestOpeningAGameFolderAddsItToTheLibrary(t *testing.T) {
	root := shelfGame(t, t.TempDir(), "Academia", "file1.rpgsave")
	empty := shelfGame(t, t.TempDir(), "Sem saves")
	h := start(t, nil, t.TempDir(), 1440, 900)
	for _, path := range []string{empty, root} {
		h.drop(path)
		h.Advance(time.Second)
	}
	if len(h.a.lib.Games) != 1 || h.a.lib.Games[root].Engine != "RPG Maker MV" || len(h.a.lib.Recent) != 0 {
		t.Errorf("%+v %v", h.a.lib.Games, h.a.lib.Recent)
	}
	h.Key(ui.Cmd, ui.Key0)
	h.read()
	h.has("Biblioteca", "1 jogo · 1 save", "file1.rpgsave")
}

func TestLibraryRemoveAsksAndKeepsTheFiles(t *testing.T) {
	root := shelfGame(t, t.TempDir(), "Academia", "file1.rpgsave")
	h := shelf(t, root)
	before := shelfDisk(t, root)
	for _, choice := range []int{1, 0} {
		asked := h.answer(choice)
		h.click("Tirar Academia da biblioteca")
		h.deliver()
		if len(*asked) != 1 || !strings.Contains((*asked)[0], "Nenhum arquivo do jogo é apagado") {
			t.Fatalf("perguntas: %v", *asked)
		}
		if _, kept := h.a.lib.Games[root]; kept != (choice == 1) {
			t.Errorf("resposta %d: ficou=%v", choice, kept)
		}
	}
	h.has("A biblioteca está vazia.")
	if shelfDisk(t, root) != before {
		t.Error("tirar da biblioteca mexeu no jogo")
	}
}

// Renomear não pode levar o cartão para outro lugar sob o ponteiro.
func TestLibraryRenameKeepsTheOrder(t *testing.T) {
	parent := t.TempDir()
	beta, alfa := shelfGame(t, parent, "Beta", "file1.rpgsave"), shelfGame(t, parent, "Alfa", "file1.rpgsave")
	h := shelf(t, beta, alfa)
	h.click("Nome")
	h.Advance(time.Second)
	h.click("Renomear Alfa")
	h.Advance(time.Second)
	h.Key(ui.Cmd, ui.KeyA)
	h.Type("Zulu")
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
	if h.a.lib.Games[alfa].Title != "Zulu" {
		t.Fatalf("não renomeou: %q", h.a.lib.Games[alfa].Title)
	}
	if got := h.a.shelf.order.paths; !slices.Equal(got, []string{alfa, beta}) {
		t.Errorf("a ordem mudou na tela: %v", got)
	}
	h.Key(ui.Cmd, ui.Key0)
	h.a.screen = startView
	h.Frame()
	h.Key(ui.Cmd, ui.Key0)
	h.read()
	if got := h.a.shelf.order.paths; !slices.Equal(got, []string{beta, alfa}) {
		t.Errorf("ao voltar, a ordem é a dos nomes: %v", got)
	}
}

func TestLibraryShowsMissingFoldersAndNeighbors(t *testing.T) {
	parent := t.TempDir()
	root := shelfGame(t, parent, "Academia", "file1.rpgsave")
	gone := shelfGame(t, t.TempDir(), "Sumido", "file1.rpgsave")
	near := shelfGame(t, parent, "Academia 2", "file1.rpgsave")
	h := shelf(t, gone, root)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	h.a.scanLibrary()
	h.read()
	h.has("pasta não encontrada", "Outro jogo encontrado ao lado de Academia")
	h.click("Ignorar Academia 2")
	if h.HasText("Outro jogo encontrado ao lado de Academia") || len(h.a.lib.Games) != 2 {
		t.Errorf("ignorar não registra nem repete: %q", h.Texts())
	}
	h.a.shelf.ignored = nil
	h.Frame()
	h.click("Abrir Academia 2")
	h.finish()
	h.Advance(time.Second)
	if _, ok := h.a.lib.Games[near]; !ok || h.a.screen != gameView {
		t.Errorf("abrir o vizinho: %v %v", h.a.lib.Games, h.a.screen)
	}
}

func TestLibraryShowAllOpensTheGameSaves(t *testing.T) {
	var saves []string
	for i := range 9 {
		saves = append(saves, fmt.Sprintf("file%d.rpgsave", i+1))
	}
	h := shelf(t, shelfGame(t, t.TempDir(), "Academia", saves...))
	h.click("Ver todos os saves de Academia")
	h.finish()
	h.Advance(time.Second)
	h.read()
	if h.a.screen != slotsView {
		t.Fatalf("tela %d: %q", h.a.screen, h.Texts())
	}
	h.has("file9.rpgsave", "9 saves encontrados")
}

// savesScreen abre o jogo e vai à lista de saves dele.
func savesScreen(t *testing.T, root string) *harness {
	t.Helper()
	h := gameScreen(t, root)
	h.read()
	h.click("Saves")
	h.read()
	if h.a.screen != slotsView {
		t.Fatalf("tela %d: %q", h.a.screen, h.Texts())
	}
	return h
}

func TestSavesArrowsMoveAndEnterOpens(t *testing.T) {
	root := shelfGame(t, t.TempDir(), "Academia", "file1.rpgsave", "file2.rpgsave", "file3.rpgsave")
	h := savesScreen(t, root)
	h.click("file1.rpgsave")
	if h.a.doc != nil || h.a.mouth != resting {
		t.Fatal("um clique só escolhe a linha")
	}
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyUp)
	h.read()
	h.has("200 G", "file2.rpgsave")
	h.Key(0, ui.KeyEnter)
	h.finish()
	h.Advance(time.Second)
	if h.a.doc == nil || h.a.doc.name != "file2.rpgsave" || h.a.screen != saveView {
		t.Fatalf("Enter abre a linha escolhida: %v %q", h.a.screen, h.Texts())
	}
}

func TestSavesPreviewFollowsTheSavedFile(t *testing.T) {
	root := shelfGame(t, t.TempDir(), "Academia", "file1.rpgsave")
	// Uma data antiga garante que a gravação a muda.
	path := filepath.Join(root, "www", "save", "file1.rpgsave")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	h := savesScreen(t, root)
	h.has("100 G")
	h.click("Abrir no editor")
	h.finish()
	h.Advance(time.Second)
	h.typeGold("4321")
	h.click("Saves")
	h.read()
	h.has("100 G", "Há alterações não salvas")
	h.click("Visão geral")
	h.Key(ui.Cmd, ui.KeyS)
	h.deliverSlots()
	h.click("Saves")
	h.read()
	h.has("4.321 G", "Editado", "Aberto agora")
	if h.HasText("100 G") {
		t.Errorf("a prévia ficou velha: %q", h.Texts())
	}
}

func TestSavesDuplicateNeverOverwrites(t *testing.T) {
	root := shelfGame(t, t.TempDir(), "Academia", "file1.rpgsave", "file1.1.rpgsave")
	dir := filepath.Join(root, "www", "save")
	original := read(t, filepath.Join(dir, "file1.rpgsave"))
	other := read(t, filepath.Join(dir, "file1.1.rpgsave"))
	h := savesScreen(t, root)
	h.click("file1.rpgsave")
	h.has("Criar cópia", "o jogo não a mostra como um slot")
	h.click("Criar cópia")
	h.read()
	h.has("file1.2.rpgsave", "Cópia criada: file1.2.rpgsave")
	if !bytes.Equal(read(t, filepath.Join(dir, "file1.2.rpgsave")), original) ||
		!bytes.Equal(read(t, filepath.Join(dir, "file1.1.rpgsave")), other) ||
		!bytes.Equal(read(t, filepath.Join(dir, "file1.rpgsave")), original) {
		t.Error("a cópia mexeu em arquivos que já existiam")
	}
	if len(h.a.slots) != 3 {
		t.Errorf("a lista não foi relida: %v", h.a.slots)
	}
}

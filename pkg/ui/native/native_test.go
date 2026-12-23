package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/egoist/mygo/ui"
)

type harness struct {
	*ui.Tester
	a     *app
	posts chan func()
	t     *testing.T
}

func write(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func start(t *testing.T, lib *library.Library, dir string, w, h int) *harness {
	t.Helper()
	if lib == nil {
		var err error
		if lib, err = library.Load(filepath.Join(dir, "library.json")); err != nil {
			t.Fatal(err)
		}
	}
	a := newApp(lib, filepath.Join(dir, "settings.json"))
	posts := make(chan func(), 16)
	a.post = func(fn func()) { posts <- fn }
	return &harness{ui.NewTester(a.view, w, h), a, posts, t}
}

// deliver entrega à thread da janela a próxima coisa que uma goroutine mandou.
func (h *harness) deliver() {
	h.t.Helper()
	select {
	case fn := <-h.posts:
		fn()
		h.Frame()
	case <-time.After(10 * time.Second):
		h.t.Fatal("a goroutine não respondeu")
	}
}

// finish espera o exame do arquivo ou o trabalho em andamento terminar.
func (h *harness) finish() {
	h.t.Helper()
	for a := h.a; a.mouth == tasting || a.mouth == biting && a.next == nil && a.job.state != working || a.job.state == working; {
		h.deliver()
	}
}

func (h *harness) drop(path string) {
	h.t.Helper()
	// Um ponto qualquer: a janela toda aceita arquivos.
	if !h.DropFiles(900, 700, path) {
		h.t.Fatal("a janela não aceitou o arquivo")
	}
	h.finish()
}

func (h *harness) atRest() {
	h.t.Helper()
	h.Advance(2 * time.Second)
	if h.a.mouth != resting {
		h.t.Errorf("boca: %d, esperava o repouso", h.a.mouth)
	}
	if h.FramePending() {
		h.t.Error("a janela parada continua pedindo quadros")
	}
}

func fakeGame(t *testing.T) string {
	root := filepath.Join(t.TempDir(), "Jogo de Teste")
	write(t, filepath.Join(root, "www", "js", "rpg_core.js"), "x")
	write(t, filepath.Join(root, "www", "img", "a.rpgmvp"), "x")
	write(t, filepath.Join(root, "www", "img", "b.rpgmvp"), "x")
	write(t, filepath.Join(root, "www", "audio", "c.rpgmvo"), "x")
	write(t, filepath.Join(root, "www", "save", "file1.rpgsave"), "x")
	write(t, filepath.Join(root, "package.json"), `{"window":{"title":"Academia dos Sonhos"}}`)
	return root
}

func TestDroppedGameReachesGameScreen(t *testing.T) {
	for name, reduced := range map[string]bool{"com movimento": false, "movimento reduzido": true} {
		t.Run(name, func(t *testing.T) {
			h := start(t, nil, t.TempDir(), 1440, 900)
			h.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			h.drop(fakeGame(t))
			if h.a.info != nil || h.a.mouth != biting {
				t.Errorf("a troca de tela deve esperar a mordida: %v %d", h.a.info, h.a.mouth)
			}
			h.Advance(biteHold + 20*time.Millisecond)
			for _, want := range []string{
				"Academia dos Sonhos", "Próximo passo: decifrar", "3", "imagens e áudios cifrados",
				"RPG Maker MV", "Jogo farejado: 2 ferramentas recomendadas",
			} {
				if !h.HasText(want) {
					t.Errorf("falta %q em %q", want, h.Texts())
				}
			}
			for _, text := range h.Texts() {
				if strings.Contains(text, "Slime") || strings.Contains(text, "slime") {
					t.Errorf("a janela não fala do tradutor: %q", text)
				}
			}
			h.atRest()
			if err := h.Click("Abrir outro jogo"); err != nil {
				t.Fatal(err)
			}
			if !h.HasText("Solte um jogo aqui") {
				t.Error("não voltou à tela inicial")
			}
			h.atRest()
		})
	}
}

func TestUnknownFileIsRefused(t *testing.T) {
	for name, reduced := range map[string]bool{"com movimento": false, "movimento reduzido": true} {
		t.Run(name, func(t *testing.T) {
			h := start(t, nil, t.TempDir(), 1440, 900)
			h.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			h.drop(write(t, filepath.Join(t.TempDir(), "foto.png"), "\x89PNG\r\n\x1a\n\x00"))
			const toast = "Não reconheço foto.png. Solte um jogo, um pacote ou um save."
			if h.HasText(toast) {
				t.Error("o aviso vem depois da mordida")
			}
			h.Advance(spitBite + 50*time.Millisecond)
			if !h.HasText(toast) || !h.HasText("Solte um jogo aqui") || h.a.info != nil {
				t.Errorf("%q", h.Texts())
			}
			h.Advance(10 * time.Second)
			h.atRest()
		})
	}
}

func TestDroppedSaveLeavesLibraryAlone(t *testing.T) {
	data, err := os.ReadFile("../../../tests/fixtures/file2.rpgsave")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := start(t, nil, dir, 1440, 900)
	h.drop(write(t, filepath.Join(dir, "jogo", "save", "file2.rpgsave"), string(data)))
	if !h.HasText(editorMissing) || !h.HasText("Solte um jogo aqui") {
		t.Errorf("%q", h.Texts())
	}
	if _, err := os.Stat(filepath.Join(dir, "library.json")); !os.IsNotExist(err) || len(h.a.lib.Recent) != 0 {
		t.Errorf("o save não abriu, então não é um recente: %v %v", err, h.a.lib.Recent)
	}
}

// Um pacote cujo exame ainda corre não pode trocar a tela de quem já pediu
// outra coisa.
func TestOnlyTheLastRequestCounts(t *testing.T) {
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.a.open(fakeGame(t))
	h.a.home()
	h.deliver() // é um jogo
	h.deliver() // o exame
	h.Advance(time.Second)
	if h.a.info != nil {
		t.Error("o pedido abandonado abriu a tela do jogo")
	}
}

func TestRecentOpensTheSave(t *testing.T) {
	dir := t.TempDir()
	lib, _ := library.Load(filepath.Join(dir, "library.json"))
	for _, n := range []string{"file1", "file2", "file3", "file4"} {
		if err := lib.Opened(filepath.Join(dir, "g", "save", n+".rpgsave"), "RPG Maker VX Ace", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	h := start(t, lib, dir, 1440, 900)
	if !h.HasText("file4.rpgsave") || h.HasText("file1.rpgsave") || !h.HasText("VX Ace") {
		t.Errorf("esperava os três mais recentes: %q", h.Texts())
	}
	// O arquivo não existe: o que importa é que o clique o abre.
	if err := h.Click("file4.rpgsave"); err != nil {
		t.Fatal(err)
	}
	h.finish()
	if !h.HasText("Não encontrei file4.rpgsave. O arquivo foi movido ou apagado.") {
		t.Errorf("%q", h.Texts())
	}
}

func TestThemeChoicePersists(t *testing.T) {
	dir := t.TempDir()
	h := start(t, nil, dir, 1440, 900)
	h.SetDark(true)
	if !h.HasText("Tema: Mimic") {
		t.Fatalf("a primeira vez segue o sistema: %q", h.Texts())
	}
	h.SetDark(false)
	if !h.HasText("Tema: Osso") {
		t.Fatalf("o sistema claro pede o Osso: %q", h.Texts())
	}
	click := func(s string) {
		t.Helper()
		if err := h.Click(s); err != nil {
			t.Fatal(err)
		}
		h.Advance(time.Second)
	}
	click("Tema: Osso")
	click("Clássico escuro")
	if h.a.menu || h.a.colors.shown != themeByID("escuro").palette {
		t.Error("o tema escolhido não foi aplicado")
	}
	h.atRest()

	again := start(t, nil, dir, 1440, 900)
	if !again.HasText("Tema: Clássico escuro") {
		t.Errorf("o tema não foi lembrado: %q", again.Texts())
	}
	h = again
	click("Tema: Clássico escuro")
	click("Seguir o sistema")
	if got := loadSettings(filepath.Join(dir, "settings.json")).Theme; got != followSystem {
		t.Errorf("seguir o sistema não foi gravado: %q", got)
	}
	h.Key(0, ui.KeyEscape)
	h.Advance(time.Second)
	if h.a.menu || h.HasText("Alterna entre Mimic e Osso") {
		t.Error("Escape deve fechar o menu")
	}
	h.atRest()
}

func TestThemeFades(t *testing.T) {
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.SetPreferences(ui.Preferences{ReduceMotion: true}) // as cores continuam suaves
	h.a.setTheme("mimic")
	h.Advance(time.Second)
	h.a.setTheme("claro")
	h.Frame()
	h.Advance(themeFade / 2)
	mid := h.a.colors.shown.app
	if mid == themeByID("mimic").app || mid == themeByID("claro").app {
		t.Errorf("no meio da troca a cor está entre as duas: %v", mid)
	}
	for id, dark := range map[string]bool{"mimic": true, "osso": false, "escuro": true, "claro": false} {
		if got := themeByID(id).theme().Dark; got != dark {
			t.Errorf("%s: os widgets do MyGo desenham para o fundo errado: escuro=%v", id, got)
		}
	}
	h.atRest()
}

func TestBrokenSettingsFallBack(t *testing.T) {
	for _, body := range []string{"{quebrado", `{"theme":"neon"}`, ""} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "settings.json"), body)
		h := start(t, nil, dir, 1440, 900)
		h.SetDark(true)
		if h.a.settings.Theme != followSystem || !h.HasText("Tema: Mimic") {
			t.Errorf("%q: %+v %q", body, h.a.settings, h.Texts())
		}
	}
}

func TestMouth(t *testing.T) {
	for _, c := range []struct {
		name  string
		mouth mouth
		over  bool
		gap   float32
		shown bool
	}{
		{"repouso", resting, false, 34, false},
		{"arquivo por cima", resting, true, 16, true},
		{"mordida", biting, true, 3, true},
		{"cuspe", spitting, false, 9, true},
	} {
		if _, gap, shown := (&app{mouth: c.mouth}).jawPose(0, c.over); gap != c.gap || shown != c.shown {
			t.Errorf("%s: %v %v", c.name, gap, shown)
		}
	}
}

func wolfPackage(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "Data.wolf")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = dxa.Write(f, []dxa.File{{Path: "Game.dat", Read: func() ([]byte, error) { return []byte("x"), nil }}})
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDroppedPackageOffersToUnpack(t *testing.T) {
	h := start(t, nil, t.TempDir(), 1440, 900)
	path := wolfPackage(t, t.TempDir())
	h.drop(path)
	h.Advance(time.Second)
	for _, want := range []string{"Próximo passo: desempacotar", "pacote no jogo", "Desempacotar Data.wolf", "O pacote original continua no lugar."} {
		if !h.HasText(want) {
			t.Errorf("falta %q em %q", want, h.Texts())
		}
	}
	h.atRest()
}

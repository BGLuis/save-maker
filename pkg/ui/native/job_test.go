package native

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/egoist/mygo/ui"
)

const testKey = "d41d8cd98f00b204e9800998ecf8427e"

var testPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x01resto da imagem")

func wolf(t *testing.T, path string, names ...string) string {
	t.Helper()
	var files []dxa.File
	for _, n := range names {
		files = append(files, dxa.File{Path: n, Read: func() ([]byte, error) { return []byte("conteúdo de " + n), nil }})
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := dxa.Write(f, files); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mvGame(t *testing.T) (root string, encrypted []byte) {
	t.Helper()
	key, err := assets.ParseKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(t.TempDir(), "Jogo MV")
	encrypted = assets.Encrypt(testPNG, key)
	write(t, filepath.Join(root, "www", "js", "rpg_core.js"), "x")
	write(t, filepath.Join(root, "www", "data", "System.json"), `{"encryptionKey":"`+testKey+`","hasEncryptedImages":true}`)
	write(t, filepath.Join(root, "www", "img", "a.rpgmvp"), string(encrypted))
	return root, encrypted
}

// Os testes não rodam em paralelo: o atlas de glifos do MyGo é um só e não é
// protegido entre Testers.

// gameScreen abre path e espera a tela do jogo assentar.
func gameScreen(t *testing.T, path string) *harness {
	t.Helper()
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(path)
	h.Advance(time.Second)
	return h
}

func (h *harness) click(label string) {
	h.t.Helper()
	if err := h.Click(label); err != nil {
		h.t.Fatalf("%v em %q", err, h.Texts())
	}
}

func (h *harness) has(want ...string) {
	h.t.Helper()
	all := strings.Join(h.Texts(), "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			h.t.Errorf("falta %q em %q", w, h.Texts())
		}
	}
}

func TestUnpack(t *testing.T) {
	path := wolf(t, filepath.Join(t.TempDir(), "Data.wolf"), "Game.dat", "Map.mps")
	original := read(t, path)
	h := gameScreen(t, path)
	opened := make(chan string, 1)
	h.a.openPath = func(p string) error { opened <- p; return nil }

	h.click("Desempacotar Data.wolf")
	h.finish()
	out := strings.TrimSuffix(path, ".wolf") + "_extraido"
	h.has("Tudo para fora", "arquivos prontos", out, "Os originais continuam no lugar.")
	if got := read(t, filepath.Join(out, "Map.mps")); string(got) != "conteúdo de Map.mps" {
		t.Errorf("extraído: %q", got)
	}
	if !bytes.Equal(read(t, path), original) {
		t.Error("o pacote original mudou")
	}
	if h.HasText("Próximo passo") {
		t.Error("não há outro passo")
	}
	h.atRest()
	h.click("Abrir pasta")
	select {
	case got := <-opened:
		if want := out + string(filepath.Separator); got != want {
			t.Errorf("abriu %q, esperava %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a pasta não foi aberta")
	}
}

func TestDecrypt(t *testing.T) {
	for name, inPlace := range map[string]bool{"Decifrar para outra pasta": false, "Decifrar dentro do jogo": true} {
		t.Run(name, func(t *testing.T) {
			root, encrypted := mvGame(t)
			system := filepath.Join(root, "www", "data", "System.json")
			before := read(t, system)
			h := gameScreen(t, root)
			h.click(name)
			h.finish()
			h.has("Tudo decifrado", "arquivo pronto")
			out := root + "_decifrado"
			if inPlace {
				out = root
			}
			if !bytes.Equal(read(t, filepath.Join(out, "www", "img", "a.png")), testPNG) {
				t.Error("a imagem decifrada difere da original")
			}
			if !bytes.Equal(read(t, filepath.Join(root, "www", "img", "a.rpgmvp")), encrypted) {
				t.Error("o cifrado não foi mantido")
			}
			if inPlace {
				if !bytes.Equal(read(t, system+".bak"), before) {
					t.Error("System.json alterado sem cópia")
				}
			} else if !bytes.Equal(read(t, system), before) {
				t.Error("decifrar para outra pasta alterou o jogo")
			}
			h.atRest()
		})
	}
}

func TestFailedUnpackDeletesNothingAndCanRetry(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Jogo")
	wolf(t, filepath.Join(root, "A.wolf"), "a.dat")
	wolf(t, filepath.Join(root, "B.wolf"), "b.dat")
	kept := write(t, filepath.Join(root, "A_extraido", "meu.txt"), "não apague")
	h := gameScreen(t, root)

	h.click("Desempacotar A.wolf")
	h.finish()
	h.has("Não deu para mastigar", "não está vazia")
	if h.a.mouth != resting {
		t.Error("um erro não tem mordida")
	}
	if string(read(t, kept)) != "não apague" {
		t.Error("o destino foi alterado")
	}
	h.atRest()

	h.click("Próximo passo")
	h.has("Desempacotar B.wolf")

	other := gameScreen(t, root)
	other.click("Desempacotar A.wolf")
	other.finish()
	if err := os.RemoveAll(filepath.Join(root, "A_extraido")); err != nil {
		t.Fatal(err)
	}
	other.click("Tentar de novo")
	other.finish()
	other.has("Tudo para fora")
}

// Quem decifrou e editou uma imagem não pode perdê-la ao clicar de novo.
func TestDecryptKeepsEditedFiles(t *testing.T) {
	root, _ := mvGame(t)
	edited := write(t, filepath.Join(root+"_decifrado", "www", "img", "a.png"), "editada")
	h := gameScreen(t, root)
	h.click("Decifrar para outra pasta")
	h.finish()
	h.has("Não deu para mastigar", "talvez editado")
	if string(read(t, edited)) != "editada" {
		t.Error("a imagem editada foi sobrescrita")
	}
}

func TestStepsFollowOneAnother(t *testing.T) {
	root, _ := mvGame(t)
	wolf(t, filepath.Join(root, "A.wolf"), "a.dat")
	wolf(t, filepath.Join(root, "B.wolf"), "b.dat")
	write(t, filepath.Join(root, "www", "save", "file1.rpgsave"), "x")
	h := gameScreen(t, root)

	h.has("Desempacotar A.wolf", "4 ferramentas recomendadas")
	for i, button := range []string{"Desempacotar A.wolf", "Desempacotar B.wolf", "Decifrar para outra pasta"} {
		h.click(button)
		h.finish()
		h.Advance(time.Second)
		h.has([]string{"3 ferramentas", "2 ferramentas", "1 ferramenta"}[i])
		h.click("Próximo passo")
		h.Advance(time.Second)
	}
	h.has("Próximo passo: editar um save")
	h.atRest()
}

// Os resultados ficam presos no canal, então o trabalho não termina até finish.
func TestWorkIsNotInterrupted(t *testing.T) {
	root, _ := mvGame(t)
	h := gameScreen(t, root)
	other := fakeGame(t)
	h.click("Decifrar para outra pasta")
	h.has("Mastigando imagens e áudios", "de 1 arquivo", "Decifrando imagens e áudios")
	if !h.DropFiles(900, 700, other) {
		t.Fatal("a janela não aceitou o arquivo")
	}
	h.has("Espere o Mimic terminar de mastigar.")
	if h.a.info.Root != root || h.a.mouth != resting {
		t.Errorf("o arquivo solto foi aberto: %s %d", h.a.info.Root, h.a.mouth)
	}
	// Sair da tela não para o trabalho, e a boca não mastiga fora dela.
	h.click("Biblioteca")
	h.has("Solte um jogo aqui", "Decifrando imagens e áudios")
	h.a.job.fresh, h.a.job.beats = true, 3
	h.Frame()
	if h.a.chewing() {
		t.Error("a boca mastiga fora da tela do jogo")
	}
	h.finish()
	h.Advance(time.Second)
	h.click("Resumo")
	h.has("Tudo decifrado")
}

func TestMouthChewsOnlyOnProgress(t *testing.T) {
	root, _ := mvGame(t)
	h := gameScreen(t, root)
	h.SetPreferences(ui.Preferences{})
	h.click("Decifrar para outra pasta")
	// Sem entregar nada do trabalho, é como se ele estivesse parado.
	h.Advance(2 * time.Second)
	if h.FramePending() || h.a.job.shut {
		t.Error("sem progresso novo a boca fica aberta e a janela não pede quadros")
	}
	shut := false
	for range 8 {
		h.a.job.fresh = true
		h.Frame()
		shut = shut || h.a.job.shut
	}
	if !shut {
		t.Error("o progresso não fez a boca mastigar")
	}
	h.Advance(2 * time.Second)
	if h.FramePending() || h.a.job.shut {
		t.Error("o progresso parou e a boca não abriu")
	}
	h.finish()
	h.atRest()
}

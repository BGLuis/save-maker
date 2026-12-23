package native

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/save"
)

// tlSnapshot guarda o conteúdo de todos os arquivos sob root.
func tlSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out[path] = string(read(t, path))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// tlRun clica no cartão e espera o trabalho.
func (h *harness) tlRun(card string) {
	h.t.Helper()
	h.click(card)
	h.finish()
	h.Advance(time.Second)
}

func (h *harness) tlDisabled(card, reason string) {
	h.t.Helper()
	h.has(reason)
	id := h.a.job.id
	h.click(card)
	if h.a.job.id != id || h.a.job.state == working || h.a.picking {
		h.t.Errorf("o cartão indisponível %q fez alguma coisa", card)
	}
}

func TestToolDecryptEditEncrypt(t *testing.T) {
	root, _ := mvGame(t)
	before := tlSnapshot(t, root)
	h := gameScreen(t, root)
	h.tlDisabled("Cifrar de volta", "Nada decifrado para cifrar")

	h.tlRun("Decifrar imagens e áudios")
	edited := append([]byte(nil), testPNG...)
	edited = append(edited, " editada"...)
	write(t, filepath.Join(root+"_decifrado", "www", "img", "a.png"), string(edited))
	h.has("1 arquivo da pasta _decifrado, para a pasta _cifrado")

	h.tlRun("Cifrar de volta")
	h.has("Tudo cifrado", "arquivo pronto", root+"_cifrado")
	key, _ := assets.ParseKey(testKey)
	got, err := assets.Decrypt(read(t, filepath.Join(root+"_cifrado", "www", "img", "a.rpgmvp")), key)
	if err != nil || !bytes.Equal(got, edited) {
		t.Errorf("o cifrado de volta não tem a edição: %q %v", got, err)
	}
	if !maps.Equal(tlSnapshot(t, root), before) {
		t.Error("o jogo original mudou")
	}
	h.atRest()

	// Repetir depois de editar de novo é o uso normal.
	h.tlRun("Cifrar de volta")
	h.has("Tudo cifrado")
}

// Sem pasta decifrada, a origem é o jogo; a chave sai de System.json e o que o
// motor não decifra fica de fora.
func TestToolEncryptFromGame(t *testing.T) {
	root, _ := mvGame(t)
	write(t, filepath.Join(root, "www", "img", "novo.png"), string(testPNG))
	write(t, filepath.Join(root, "www", "img", "system", "loading.png"), string(testPNG))
	before := tlSnapshot(t, root)
	h := gameScreen(t, root)
	h.has("1 arquivo do próprio jogo, para a pasta _cifrado")
	h.tlRun("Cifrar de volta")
	out := tlSnapshot(t, root+"_cifrado")
	if _, ok := out[filepath.Join(root+"_cifrado", "www", "img", "novo.rpgmvp")]; !ok || len(out) != 1 {
		t.Errorf("gravou %d arquivos", len(out))
	}
	if !maps.Equal(tlSnapshot(t, root), before) {
		t.Error("o jogo original mudou")
	}
}

func TestToolEncryptRefusesLinkedDestination(t *testing.T) {
	root, _ := mvGame(t)
	write(t, filepath.Join(root+"_decifrado", "www", "img", "a.png"), "editada")
	if err := os.Symlink(root, root+"_cifrado"); err != nil {
		t.Skip(err)
	}
	before := tlSnapshot(t, root)
	h := gameScreen(t, root)
	h.tlRun("Cifrar de volta")
	h.has("Não deu para mastigar", "já existe e não é uma pasta")
	if !maps.Equal(tlSnapshot(t, root), before) {
		t.Error("o jogo original mudou")
	}
}

func TestToolDisabledReasons(t *testing.T) {
	h := gameScreen(t, wolfPackage(t, t.TempDir()))
	h.tlDisabled("Decifrar imagens e áudios", "Nada cifrado neste jogo")
	h.tlDisabled("Cifrar de volta", "Só para jogos RPG Maker MV e MZ")
	h.tlDisabled("Importar JSON", "não volta a ser save")
	if h.HasText("Exportar JSON") {
		t.Error("não há save aberto")
	}

	root := filepath.Join(t.TempDir(), "Sem chave")
	write(t, filepath.Join(root, "js", "rpg_core.js"), "x")
	write(t, filepath.Join(root, "img", "a.png"), string(testPNG))
	h = gameScreen(t, root)
	h.tlDisabled("Desempacotar", "Nada empacotado neste jogo")
	h.tlDisabled("Cifrar de volta", "Sem a chave")
}

func TestToolUnpackAgain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Jogo")
	a := wolf(t, filepath.Join(root, "A.wolf"), "a.dat")
	wolf(t, filepath.Join(root, "B.wolf"), "b.dat")
	h := gameScreen(t, root)
	h.has("2 pacotes; o próximo é A.wolf")
	h.tlRun("Desempacotar")
	h.tlRun("Desempacotar")
	h.has("Extrair A.wolf de novo")
	// Com a saída de B apagada, é B que dá para refazer.
	if err := os.RemoveAll(filepath.Join(root, "B_extraido")); err != nil {
		t.Fatal(err)
	}
	h.tlRun("Desempacotar")
	h.has("Não deu para mastigar", "Extrair B.wolf de novo")
	h.tlRun("Desempacotar")
	h.has("Tudo para fora")
	if _, err := os.Stat(a); err != nil {
		t.Error("o pacote sumiu")
	}
}

func TestToolOthersWaitWhileWorking(t *testing.T) {
	root, _ := mvGame(t)
	write(t, filepath.Join(root, "www", "img", "novo.png"), string(testPNG))
	h := gameScreen(t, root)
	h.click("Decifrar imagens e áudios")
	id := h.a.job.id
	for _, card := range []string{"Decifrar imagens e áudios", "Cifrar de volta", "Importar JSON"} {
		h.click(card)
	}
	if h.a.job.id != id || h.a.picking {
		t.Error("outra ferramenta começou durante o trabalho")
	}
	h.finish()
}

// Na janela pequena os cartões ficam abaixo da dobra: o trabalho tem de aparecer.
func TestToolStartScrollsToTheCard(t *testing.T) {
	root, _ := mvGame(t)
	write(t, filepath.Join(root, "www", "img", "novo.png"), string(testPNG))
	h := start(t, nil, t.TempDir(), 860, 560)
	if !h.DropFiles(400, 300, root) {
		t.Fatal("a janela não aceitou o arquivo")
	}
	h.finish()
	h.Advance(time.Second)
	h.Scroll(600, 300, 0, 5000)
	h.Advance(time.Second)
	h.click("Cifrar de volta")
	h.Advance(time.Second)
	r, ok := h.Find("Mastigando imagens e áudios")
	if !ok || r.H == 0 || r.Y+r.H > 560-statusHeight {
		t.Errorf("o cartão grande ficou fora da tela: %v %v", ok, r)
	}
	h.finish()
}

// tlExported devolve um jogo, o save dele e o JSON exportado com outro ouro.
func tlExported(t *testing.T) (root, path, exported string) {
	t.Helper()
	path = mvSave(t, true)
	root = filepath.Dir(filepath.Dir(filepath.Dir(path)))
	write(t, filepath.Join(root, "www", "js", "rpg_core.js"), "x")
	f, err := save.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(f.Export()), "12480", "777", 1)
	return root, path, write(t, filepath.Join(t.TempDir(), "file1.rpgsave.json"), body)
}

// tlImport escolhe json no diálogo e dst, ou o sugerido se vazio, como destino.
func (h *harness) tlImport(json, dst string) (suggested *string) {
	h.t.Helper()
	suggested = new(string)
	h.a.jsonDialog = func() (string, error) { return json, nil }
	h.a.saveDialog = func(_, path string) (string, error) {
		*suggested = path
		if dst != "" {
			return dst, nil
		}
		return path, nil
	}
	h.click("Importar JSON")
	h.deliver()
	h.Advance(time.Second)
	return suggested
}

func TestToolImport(t *testing.T) {
	root, path, exported := tlExported(t)
	original := read(t, path)
	h := gameScreen(t, root)
	h.answer(saveChoice)
	if got := *h.tlImport(exported, ""); got != path {
		t.Errorf("sugeriu %q, esperava o save do jogo %q", got, path)
	}
	h.has("Save importado", "O anterior ficou na cópia .bak.")
	if got := gold(t, path); got != 777 {
		t.Errorf("ouro importado: %d", got)
	}
	if !bytes.Equal(read(t, path+".bak"), original) {
		t.Error("o save anterior não ficou na cópia")
	}
	h.atRest()
	h.tlRun("Abrir")
	h.Advance(time.Second)
	if h.a.screen != saveView || h.a.doc.gold != 777 {
		t.Fatalf("Abrir não abriu o importado: %q", h.Texts())
	}
}

// Uma importação recusada não grava nada.
func TestToolImportRefusals(t *testing.T) {
	root, path, exported := tlExported(t)
	dir := t.TempDir()
	for _, c := range []struct{ name, json, dst, want string }{
		{"outro JSON", write(t, filepath.Join(dir, "a.json"), `{"nome":"x"}`), "", "não é um JSON exportado"},
		{"quebrado", write(t, filepath.Join(dir, "b.json"), `{`), "", "não é um JSON válido"},
		{"só consulta", write(t, filepath.Join(dir, "c.json"), `{"format":"tree","data":{}}`), "", "só para consulta"},
		{"de pacote", write(t, filepath.Join(dir, "d.json"), `{"compression":"none","archive":"zip","data":{}}`), "", "ZIP ou TAR"},
		{"o próprio JSON", exported, exported, "este é o próprio JSON"},
		{"outro formato", exported, filepath.Join(dir, "x.rvdata2"), "não serve para x.rvdata2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := gameScreen(t, root)
			before, game, chosen := tlSnapshot(t, dir), tlSnapshot(t, root), string(read(t, exported))
			h.tlImport(c.json, c.dst)
			h.has("Não consegui importar", c.want)
			after := tlSnapshot(t, dir)
			if !maps.Equal(before, after) || !maps.Equal(game, tlSnapshot(t, root)) || string(read(t, exported)) != chosen {
				t.Error("algo foi gravado")
			}
			if _, err := os.Stat(path + ".bak"); err == nil {
				t.Error("fez cópia sem gravar")
			}
		})
	}
}

// O editor não pode continuar com o conteúdo de antes do arquivo trocado.
func TestToolImportOverOpenSave(t *testing.T) {
	root, path, exported := tlExported(t)
	for name, choice := range map[string]int{"cancelar": cancelChoice, "descartar": discardChoice} {
		t.Run(name, func(t *testing.T) {
			write(t, path, mvBody)
			h := gameScreen(t, root)
			h.drop(path)
			h.Advance(time.Second)
			h.a.setGold(5)
			h.a.screen = gameView
			h.Frame()
			h.has("Exportar JSON", "file1.rpgsave em texto legível")
			asked := h.answer(choice)
			h.tlImport(exported, "")
			for h.a.asking {
				h.deliver()
			}
			if len(*asked) != 1 {
				t.Fatalf("perguntas: %q", *asked)
			}
			want, inEditor := 12480, 5
			if choice == discardChoice {
				want, inEditor = 777, 777
			}
			if got := gold(t, path); got != want || h.a.doc.gold != inEditor {
				t.Errorf("disco %d, editor %d", got, h.a.doc.gold)
			}
		})
	}
}

// O save aberto de outro jogo não ganha cartão de exportar aqui.
func TestToolExportOnlyForThisGame(t *testing.T) {
	root, _ := mvGame(t)
	h := gameScreen(t, root)
	h.drop(mvSave(t, false))
	h.Advance(time.Second)
	h.a.screen = gameView
	h.Frame()
	if h.HasText("Exportar JSON") {
		t.Error("o save aberto não é deste jogo")
	}
}

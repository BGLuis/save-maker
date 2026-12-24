package native

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

// Inventada, a mesma com que o openssl cifrou o arquivo de teste.
const lockedPassword = "teste-çã-7f3a"

func lockedFile(t *testing.T) string {
	t.Helper()
	return write(t, filepath.Join(t.TempDir(), "SaveFile.es3"), string(read(t, "../../save/testdata/easysave-senha.es3")))
}

func (h *harness) hides(secret string) {
	h.t.Helper()
	if strings.Contains(strings.Join(h.Texts(), "\n"), secret) {
		h.t.Errorf("a senha aparece na janela: %q", h.Texts())
	}
}

func (h *harness) password(text string) {
	h.t.Helper()
	h.Type(text)
	h.hides(text)
	h.Key(0, ui.KeyEnter)
	h.finish()
	h.hides(text)
	h.Advance(time.Second)
}

func TestLockedSaveAsksForThePassword(t *testing.T) {
	path, dir := lockedFile(t), t.TempDir()
	h := start(t, nil, dir, 1440, 900)
	h.drop(path)
	h.Advance(time.Second)
	h.has("Este save tem senha", "SaveFile.es3 está criptografado")
	h.atRest()

	h.Key(0, ui.KeyEnter)
	h.has("Digite a senha.")
	h.password("não é esta")
	h.has("Este save tem senha", "A senha está errada")
	if h.a.doc != nil || len(h.a.lib.Recent) != 0 {
		t.Fatal("a senha errada abriu ou registrou o save")
	}
	h.password(lockedPassword)
	if h.a.screen != saveView || h.a.doc == nil || h.a.doc.gold != 250 || h.HasText("Este save tem senha") {
		t.Fatalf("a senha certa não abriu: %q", h.Texts())
	}

	// Editar, gravar, comparar com o original e salvar uma cópia releem o save.
	h.typeGold("777")
	h.Key(ui.Cmd, ui.Key5)
	h.Advance(time.Second)
	<-h.a.doc.nodes.original.ready
	if v, ok := h.a.doc.nodes.originalOf([]string{"gold"}, ""); !ok || v != "250" {
		t.Errorf("valor original: %q %v", v, ok)
	}
	h.Key(ui.Cmd, ui.KeyS)
	h.has("Save digerido")
	copied := filepath.Join(dir, "Copia.es3")
	h.a.saveCopy(copied)
	exported := filepath.Join(dir, "x.json")
	h.a.saveDialog = func(string, string) (string, error) { return exported, nil }
	h.a.export()
	for h.a.picking {
		h.deliver()
	}
	for _, p := range []string{path, copied} {
		if _, err := save.Open(p); err == nil {
			t.Errorf("%s perdeu a senha", p)
		}
		f, err := save.OpenWithPassword(p, lockedPassword)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := f.Doc.Gold(); n != 777 {
			t.Errorf("%s: ouro %d", p, n)
		}
	}

	// A biblioteca, as preferências e o JSON ficam em dir.
	files := 0
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		if bytes.Contains(read(t, p), []byte(lockedPassword)) {
			t.Errorf("a senha foi gravada em %s", p)
		}
		return nil
	})
	if files < 3 {
		t.Errorf("só %d arquivos conferidos", files)
	}
}

// Texts não inclui o que está num campo: só a imagem mostra se a senha está oculta.
func TestTypedPasswordIsHidden(t *testing.T) {
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(lockedFile(t))
	h.Advance(time.Second)
	empty := bytes.Clone(h.Image().Pix)
	typed := func(text string) []byte {
		h.Key(ui.Cmd, ui.KeyA)
		h.Type(text)
		h.Frame()
		return bytes.Clone(h.Image().Pix)
	}
	narrow := typed("iiii")
	if bytes.Equal(narrow, empty) {
		t.Fatal("o campo não recebeu a digitação")
	}
	if !bytes.Equal(narrow, typed("WWWW")) {
		t.Error("o campo mostra o que foi digitado")
	}
	h.SetClipboard("")
	h.Key(ui.Cmd, ui.KeyA)
	h.Key(ui.Cmd, ui.KeyC)
	if h.Clipboard() != "" {
		t.Error("a senha pode ser copiada do campo")
	}
}

func TestCancellingThePasswordChangesNothing(t *testing.T) {
	for name, cancel := range map[string]func(h *harness){
		"Esc":      func(h *harness) { h.Key(0, ui.KeyEscape) },
		"Cancelar": func(h *harness) { h.click("Cancelar") },
	} {
		t.Run(name, func(t *testing.T) {
			h := openFile(t, mvSave(t, false))
			h.typeGold("100")
			before, recent := h.a.doc, len(h.a.lib.Recent)
			asked := h.answer(discardChoice)
			h.drop(lockedFile(t))
			h.Type("abc")
			cancel(h)
			h.Advance(time.Second)
			if h.HasText("Este save tem senha") || h.a.locked != (lockedSave{}) {
				t.Error("a senha digitada continua guardada")
			}
			if h.a.doc != before || h.a.screen != saveView || h.a.doc.gold != 100 || !h.a.doc.f.Dirty() ||
				len(h.a.lib.Recent) != recent || len(*asked) != 0 {
				t.Error("desistir mudou a janela")
			}
			h.typeGold("200")
			if h.a.doc.gold != 200 {
				t.Error("o save aberto deixou de ser editável")
			}
			h.atRest()
		})
	}
}

// A resposta pode chegar depois da desistência: não pode abrir o save nem pedir a
// senha de novo.
func TestCancellingWhileThePasswordIsChecked(t *testing.T) {
	for name, password := range map[string]string{"certa": lockedPassword, "errada": "não é esta"} {
		t.Run(name, func(t *testing.T) {
			h := start(t, nil, t.TempDir(), 1440, 900)
			h.drop(lockedFile(t))
			h.Type(password)
			h.Key(0, ui.KeyEnter)
			h.Key(0, ui.KeyEscape)
			h.deliver()
			h.Advance(time.Second)
			if h.a.doc != nil || h.a.next != nil || h.a.locked.open || len(h.a.lib.Recent) != 0 {
				t.Errorf("o save abandonado voltou: %q", h.Texts())
			}
			h.atRest()
		})
	}
}

func TestPasswordIsCheckedOnceAtATime(t *testing.T) {
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(lockedFile(t))
	h.Type("não é esta")
	h.Key(0, ui.KeyEnter)
	h.Key(0, ui.KeyEnter)
	h.deliver()
	select {
	case <-h.posts:
		t.Error("o segundo Enter conferiu a senha de novo")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestLockedBackupOpensAndCopiesAsASave(t *testing.T) {
	dir := t.TempDir()
	path := write(t, filepath.Join(dir, "SaveFile.es3.bak"), string(read(t, lockedFile(t))))
	if s := summarize(path, &database{}); s.failure() != "Protegido por senha" {
		t.Errorf("prévia: %+v", s)
	}
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(path)
	h.password(lockedPassword)
	if h.a.doc == nil {
		t.Fatalf("a cópia não abriu: %q", h.Texts())
	}
	for original, want := range map[string]string{"a.es3.bak.bak": "Copia.es3", "A.ES3.BAK": "Copia.es3", "a.rvdata2.bak": "Copia.bak"} {
		if got, err := copyName("Copia", original); got != want || err != nil {
			t.Errorf("cópia de %s: %q %v", original, got, err)
		}
	}
	if got, err := copyName("x.es3.bak", "a.es3.bak"); got != "x.es3.bak" || err != nil {
		t.Errorf("um nome que reabre foi recusado: %q %v", got, err)
	}
	if _, err := copyName("x.bak", "a.es3.bak"); err == nil {
		t.Error("com esse nome a cópia não reabriria")
	}
	// Com o .bak do nome aberto, a cópia não abriria mais: nada diria que ela tem senha.
	h.a.saveCopy(filepath.Join(dir, "Copia"))
	if _, err := save.OpenWithPassword(filepath.Join(dir, "Copia.es3"), lockedPassword); err != nil {
		t.Errorf("%v, aviso %q", err, h.a.notice)
	}
}

func TestFileDroppedOnThePasswordOpens(t *testing.T) {
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(lockedFile(t))
	h.drop(mvSave(t, false))
	h.Advance(time.Second)
	if h.a.doc == nil || h.a.doc.gold != 12480 || h.a.locked.open {
		t.Errorf("o arquivo solto não abriu: %q", h.Texts())
	}
}

func TestDamagedLockedSaveSaysSo(t *testing.T) {
	data := read(t, "../../save/testdata/easysave-senha.es3")
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(write(t, filepath.Join(t.TempDir(), "SaveFile.es3"), string(data[:len(data)-32])))
	h.password(lockedPassword)
	h.has("o arquivo está danificado ou foi cortado")
	if h.a.doc != nil || h.a.locked.open {
		t.Error("um save danificado abriu, ou a senha seria pedida de novo")
	}
}

func TestLockedSaveHasNoPreview(t *testing.T) {
	s := summarize(lockedFile(t), &database{})
	if !s.failed || s.failure() != "Protegido por senha" {
		t.Errorf("%+v", s)
	}
}

// O backup do destino cairia sobre o arquivo aberto no editor.
func TestToolImportKeepsTheOpenBackup(t *testing.T) {
	root, path, exported := tlExported(t)
	original, damaged := string(read(t, path)), strings.Replace(mvBody, "12480", "1", 1)
	write(t, path+".bak", original)
	write(t, path, damaged)
	h := gameScreen(t, root)
	h.drop(path + ".bak")
	h.Advance(time.Second)
	if h.a.doc == nil {
		t.Fatalf("a cópia não abriu: %q", h.Texts())
	}
	h.a.screen = gameView
	h.Frame()
	h.tlImport(exported, path)
	h.has("Save importado", "O anterior ficou na cópia .bak.bak.")
	if string(read(t, path+".bak")) != original || string(read(t, path+".bak.bak")) != damaged || gold(t, path) != 777 {
		t.Error("o import perdeu um dos arquivos")
	}
}

// O import grava sem cifra, e o jogo não leria o resultado no lugar de um save com senha.
func TestToolImportKeepsLockedSave(t *testing.T) {
	root, _, _ := tlExported(t)
	plain, err := save.Open("../../save/testdata/easysave.es3")
	if err != nil {
		t.Fatal(err)
	}
	locked, err := save.OpenWithPassword("../../save/testdata/easysave-senha.es3", lockedPassword)
	if err != nil {
		t.Fatal(err)
	}
	for name, exported := range map[string][]byte{"destino com senha": plain.Export(), "JSON de save com senha": locked.Export()} {
		t.Run(name, func(t *testing.T) {
			dst := lockedFile(t)
			before := read(t, dst)
			h := gameScreen(t, root)
			h.tlImport(write(t, filepath.Join(t.TempDir(), "a.json"), string(exported)), dst)
			h.has("Não consegui importar", "senha")
			if !bytes.Equal(read(t, dst), before) {
				t.Error("o save com senha foi trocado")
			}
			if _, err := os.Stat(dst + ".bak"); err == nil {
				t.Error("fez cópia sem gravar")
			}
		})
	}
}

// Reabrir o save depois do import não é uma sessão nova: a cópia do original fica, e o
// cartão só promete a que guarda o conteúdo trocado.
func TestToolImportKeepsTheOriginal(t *testing.T) {
	root, path, exported := tlExported(t)
	h := gameScreen(t, root)
	h.drop(path)
	h.Advance(time.Second)
	h.typeGold("5000")
	h.Key(ui.Cmd, ui.KeyS)
	for range 2 {
		h.a.screen = gameView
		h.Frame()
		h.tlImport(exported, path)
		h.has("Save importado")
		if h.HasText("O anterior ficou") || gold(t, path) != 777 || h.a.doc.gold != 777 {
			t.Errorf("ouro %d no disco e %d no editor: %q", gold(t, path), h.a.doc.gold, h.Texts())
		}
		h.a.job.state = ready
	}
	h.a.screen = saveView
	h.Frame()
	h.typeGold("888")
	h.Key(ui.Cmd, ui.KeyS)
	if gold(t, path) != 888 || string(read(t, path+".bak")) != mvBody {
		t.Error("o original se perdeu")
	}
	if _, err := os.Stat(path + ".bak.bak"); err == nil {
		t.Error("fez cópia do que a sessão gravou")
	}
}

// O caminho de quem recupera a cópia: abre, salva por cima do save e importa.
func TestToolImportAfterSavingABackup(t *testing.T) {
	root, _, _ := tlExported(t)
	original := string(read(t, "../../save/testdata/easysave.es3"))
	damaged := `{"gold":{"__type":"int","value":1}}`
	path := write(t, filepath.Join(t.TempDir(), "SaveFile.es3"), damaged)
	write(t, path+".bak", original)
	f, err := save.Open(path + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	exported := write(t, filepath.Join(t.TempDir(), "a.json"), string(f.Export()))
	h := gameScreen(t, root)
	h.drop(path + ".bak")
	h.Advance(time.Second)
	h.typeGold("5000")
	h.a.saveDialog = func(string, string) (string, error) { return path, nil }
	h.Key(ui.Cmd|ui.Shift, ui.KeyS)
	h.deliver()
	h.has("Salvo como SaveFile.es3 (o anterior ficou na cópia .bak.bak)")
	h.a.screen = gameView
	h.Frame()
	h.tlImport(exported, path)
	h.has("Save importado")
	if h.HasText("O anterior ficou") {
		t.Errorf("prometeu uma cópia que não fez: %q", h.Texts())
	}
	if string(read(t, path+".bak")) != original || string(read(t, path+".bak.bak")) != damaged || gold(t, path) != 250 {
		t.Error("o import perdeu um dos arquivos")
	}
}

func TestToolImportKeepsItsSource(t *testing.T) {
	root, path, exported := tlExported(t)
	source := string(read(t, exported))
	write(t, path+".bak", source)
	h := gameScreen(t, root)
	h.tlImport(path+".bak", path)
	h.has("Save importado", "O anterior ficou na cópia .bak.bak.")
	if string(read(t, path+".bak")) != source || string(read(t, path+".bak.bak")) != mvBody || gold(t, path) != 777 {
		t.Error("o import perdeu um dos arquivos")
	}
}

func TestToolImportKeepsWhatTheGameWrote(t *testing.T) {
	root, path, exported := tlExported(t)
	h := gameScreen(t, root)
	h.drop(path)
	h.Advance(time.Second)
	h.typeGold("5000")
	h.Key(ui.Cmd, ui.KeyS)
	played := strings.Replace(mvBody, "12480", "333", 1)
	write(t, path, played)
	h.a.screen = gameView
	h.Frame()
	h.tlImport(exported, path)
	h.has("Save importado", "O anterior ficou na cópia .bak.bak.")
	if string(read(t, path+".bak")) != mvBody || string(read(t, path+".bak.bak")) != played || gold(t, path) != 777 {
		t.Error("o import perdeu o original ou o progresso do jogo")
	}
}

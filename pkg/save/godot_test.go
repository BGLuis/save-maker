package save

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Arquivos gravados pelo Godot 4.8 com o gerar.gd da mesma pasta.
const godotData = "../godot/testdata/"

func setNode(f *File, value string, path ...string) error {
	return f.Edit(func(d Document) error { return d.(Tree).SetNode(path, value) })
}

func TestGodotEditsPersist(t *testing.T) {
	for _, c := range []struct{ file, container, root string }{
		{"config.cfg", "ConfigFile", "jogador"},
		{"dicionario.save", "Variant binário", ""},
		{"objetos.sav", "Variant binário", ""},
	} {
		t.Run(c.file, func(t *testing.T) {
			f := mustOpen(t, copyFixture(t, godotData+c.file))
			if f.Doc.Engine() != "Godot" || f.Doc.Container() != c.container {
				t.Errorf("%q em %q", f.Doc.Engine(), f.Doc.Container())
			}
			at := func(path ...string) []string {
				if c.root != "" {
					path = append([]string{c.root}, path...)
				}
				return path
			}
			edits := []struct {
				path  []string
				value string
			}{
				{at("ouro"), "999999"}, {at("id_grande"), "5"}, {at("vida"), "2.0"}, {at("vivo"), "false"},
				{at("nome"), "Zé \"o\" \\\nBravo"}, {at("posicao", "x"), "-3.5"}, {at("celula", "y"), "-9"},
				{at("bolsa", "3", "qtd"), "99"}, {at("precos", "pocao"), "0.25"}, {at("mapa", "Vector2i(1, 2)"), "baú"},
				{at("textos", "1"), "agora tem texto"},
			}
			original, _ := f.Doc.Bytes()
			for _, e := range edits {
				if err := setNode(f, e.value, e.path...); err != nil {
					t.Fatalf("%v: %v", e.path, err)
				}
			}
			f = saveAndReopen(t, f)
			for _, e := range edits {
				got := nodeAt(t, f, e.path...).Value
				if got != e.value && got+".0" != e.value {
					t.Errorf("%v: %q, esperava %q", e.path, got, e.value)
				}
			}
			before := mustOpen(t, copyFixture(t, godotData+c.file))
			for _, e := range edits {
				if err := setNode(f, nodeAt(t, before, e.path...).Value, e.path...); err != nil {
					t.Fatal(err)
				}
			}
			if back, _ := f.Doc.Bytes(); !bytes.Equal(back, original) {
				t.Error("voltar aos valores de antes deveria dar o mesmo arquivo: a edição mexeu em algo mais")
			}
		})
	}
}

// Na sequência há um int e um float de 32 bits (0 e 2) e os de 64 (4 e 3). O jogo
// também distingue 1 de 1.0.
func TestGodotNumbersKeepTypeAndWidth(t *testing.T) {
	f := mustOpen(t, copyFixture(t, godotData+"sequencia.dat"))
	size := func() int {
		data, err := f.Doc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return len(data)
	}
	before := size()
	for _, c := range []struct{ key, value, want string }{
		{"0", "7", "7"}, {"4", "7", "7"}, {"2", "7", "7.0"}, {"3", "7", "7.0"},
	} {
		if err := setNode(f, c.value, c.key); err != nil {
			t.Fatal(err)
		}
		if got := nodeAt(t, f, c.key).Value; got != c.want || size() != before {
			t.Errorf("valor %s: %s em %d bytes, esperava %s em %d", c.key, got, size(), c.want, before)
		}
	}
	if setNode(f, "9007199254740993", "0") == nil || setNode(f, "1.5", "4") == nil {
		t.Error("o número não cabe no tipo atual e deveria ser recusado")
	}
}

func TestGodotUndoInsideCompression(t *testing.T) {
	raw, err := os.ReadFile(godotData + "sequencia.dat")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(raw)
	w.Close()
	path := filepath.Join(t.TempDir(), "save.dat")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	if err := setNode(f, "um nome bem maior", "1"); err != nil {
		t.Fatal(err)
	}
	f.Undo()
	if f.Dirty() || nodeAt(t, f, "1").Value != "Ana" {
		t.Error("desfazer não voltou ao original")
	}
	f.Redo()
	f = saveAndReopen(t, f)
	if got := nodeAt(t, f, "1").Value; got != "um nome bem maior" || f.Doc.Container() != "gzip + Variant binário" {
		t.Errorf("%q em %q", got, f.Doc.Container())
	}
}

// Sem citar a criptografia, a pessoa procuraria um defeito no arquivo.
func TestGodotEncryptedNamesTheReason(t *testing.T) {
	raw, err := os.ReadFile(godotData + "cifrado.cfg")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"save.cfg", "save.sav", "save.save"} {
		if _, err := Decode(name, raw, &gamedb.DB{}); err == nil || !strings.Contains(err.Error(), "criptografia do Godot") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Os formatos do Godot não têm assinatura, e a marca de criptografia também é
// texto válido em base64.
func TestGodotDoesNotTakeOtherFiles(t *testing.T) {
	db := &gamedb.DB{}
	for name, data := range map[string]string{
		"json.cfg":   `{"a":"b=1"}`,
		"json.save":  "{\"gold\":1}\n",
		"base64.sav": "eyJnb2xkIjoxfQ==",
	} {
		d, err := Decode(name, []byte(data), db)
		if err != nil || d.Engine() != "JSON genérico" {
			t.Errorf("%s: %v %v", name, d, err)
		}
	}
	for name, data := range map[string]string{
		"gamemaker.ini": "[save]\r\nouro=\"150.000000\"\r\nnome=\"Ana\"\r\n",
		"Game.ini":      "[Game]\nLibrary=System\\RGSS301.dll\nTitle=Jogo\n",
		"texto.txt":     "2 + 2 = 4\n",
		"marca.txt":     "GDECo resto não é um arquivo cifrado, só começa com as mesmas letras",
		"zeros.dat":     strings.Repeat("\x00", 64),
	} {
		if d, err := Decode(name, []byte(data), db); err == nil {
			t.Errorf("%s abriu como %s", name, d.Engine())
		} else if strings.Contains(err.Error(), "criptografia do Godot") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

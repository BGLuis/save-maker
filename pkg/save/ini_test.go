package save

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Gravado pelo WriteIniFile do runtime HTML5 do GameMaker (yyIniFile.js), com os
// números em seis casas decimais, como nas outras plataformas.
const iniSample = "testdata/gamemaker.ini"

func openText(t *testing.T, name, text string) *File {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return mustOpen(t, path)
}

func bytesOf(t *testing.T, f *File) string {
	t.Helper()
	data, err := f.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// O jogo relê o arquivo inteiro: qualquer byte fora do valor editado é dado dele.
func TestINIEditReplacesOnlyTheValue(t *testing.T) {
	raw, err := os.ReadFile(iniSample)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ section, key, value, before, after string }{
		{"jogador", "ouro", "999999", `ouro="1500.000000"`, `ouro="999999.000000"`},
		{"jogador", "vida", "2.5", `vida="87.500000"`, `vida="2.500000"`},
		{"jogador", "saldo", "0.12345678", `saldo="-3.000000"`, `saldo="0.12345678"`},
		{"jogador", "nome", "Zé", `nome="Ana Conceição"`, `nome="Zé"`},
		{"jogador", "nome", `Zé "Bravo"`, `nome="Ana Conceição"`, `nome='Zé "Bravo"'`},
		{"jogador", "fala", "Oi", `fala='Ela disse "oi"'`, `fala='Oi'`},
		{"jogador", "fala", "d'água", `fala='Ela disse "oi"'`, `fala="d'água"`},
		{"jogador", "citacao", "Ana", `citacao=Ana d'Arc, a "Brava"`, `citacao="Ana"`},
		{"jogador", "vazio", "x", `vazio=""`, `vazio="x"`},
		{"mapa 1", "item#1", "3", `item#1="2.000000"`, `item#1="3.000000"`},
	} {
		f := mustOpen(t, copyFixture(t, iniSample))
		if f.Doc.Engine() != "GameMaker" || f.Doc.Container() != "INI" {
			t.Fatalf("%q em %q", f.Doc.Engine(), f.Doc.Container())
		}
		if err := setNode(f, c.value, c.section, c.key); err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		want := strings.Replace(string(raw), c.before, c.after, 1)
		if got := bytesOf(t, saveAndReopen(t, f)); got != want {
			t.Errorf("%s = %s:\n%s", c.key, c.value, got)
		}
		f.Undo()
		if bytesOf(t, f) != string(raw) {
			t.Errorf("%s: desfazer não voltou ao original", c.key)
		}
	}
}

func TestINIKinds(t *testing.T) {
	f := mustOpen(t, iniSample)
	for path, kind := range map[[2]string]string{
		{"jogador", "ouro"}: "number", {"jogador", "saldo"}: "number", {"jogador", "nome"}: "string", {"jogador", "vazio"}: "string",
		{"jogador", "codigo"}:    "string", // um número perderia os zeros
		{"mapa 1", "inventario"}: "string", // ds_map_write
	} {
		if n := nodeAt(t, f, path[0], path[1]); n.Kind != kind {
			t.Errorf("%v: %+v, esperava %s", path, n, kind)
		}
	}
}

// O GameMaker não tem escapes: estes valores voltariam cortados ou engoliriam o
// resto da linha.
func TestINIRefusesWhatTheGameCannotReadBack(t *testing.T) {
	f := mustOpen(t, copyFixture(t, iniSample))
	for _, c := range []struct{ key, value string }{
		{"ouro", "muito"}, {"ouro", ""}, {"ouro", "1,5"}, {"ouro", "1e5"}, {"ouro", "0x10"}, {"ouro", "NaN"},
		{"nome", "a\nb"}, {"nome", "a\rb"}, {"nome", "a\x00"}, {"nome", "\xff"}, {"nome", `C:\`}, {"nome", `"a" d'água`},
		{"inexistente", "1"},
	} {
		if setNode(f, c.value, "jogador", c.key) == nil {
			t.Errorf("%s aceitou %q", c.key, c.value)
		}
	}
	if setNode(f, "1") == nil || setNode(f, "1", "jogador") == nil || setNode(f, "1", "jogador", "ouro", "x") == nil {
		t.Error("um caminho que não é de um valor foi aceito")
	}
	if f.Dirty() {
		t.Error("uma edição recusada mudou o save")
	}
}

// Um INI qualquer não é prova de GameMaker nem de Godot.
func TestINIEngineNameIsHonest(t *testing.T) {
	for _, c := range []struct{ name, text, engine string }{
		{"config.cfg", "; vídeo\n[Display]\nwidth=1920 ; pixels\nscale = 1.5e0\nfullscreen=true\n", "INI genérico"},
		{"save.ini", "[save]\r\nnome=\"Ana\"\r\nouro=\"150\"\r\n", "INI genérico"},
		{"save.sav", "[save]\r\nouro=\"150.000000\"\r\n", "GameMaker"},
		{"save.ini", "[save]\r\nouro=\"150.000000\"\r\nx=1\r\n", "INI genérico"},
		{"save.cfg", "[save]\n\nnome=\"Ana\"\nouro=150\n", "Godot"},
	} {
		f := openText(t, c.name, c.text)
		if f.Doc.Engine() != c.engine || bytesOf(t, f) != c.text {
			t.Errorf("%q: %s", c.text, f.Doc.Engine())
		}
	}
}

func TestINIWithoutQuotesStaysWithoutQuotes(t *testing.T) {
	f := openText(t, "config.cfg", "# vídeo\n[Display]\nwidth = 1920 ; it's \"HD\"\nfull=true # nota\n")
	if err := setNode(f, "800", "Display", "width"); err != nil {
		t.Fatal(err)
	}
	if err := setNode(f, "false", "Display", "full"); err != nil {
		t.Fatal(err)
	}
	if setNode(f, "talvez", "Display", "full") == nil {
		t.Error("um lógico virou texto")
	}
	if got := bytesOf(t, f); got != "# vídeo\n[Display]\nwidth = 800 ; it's \"HD\"\nfull=false # nota\n" {
		t.Errorf("%q", got)
	}
}

// Com o mesmo nome, a edição de uma chave cairia na outra.
func TestINIRepeatedNamesStayApart(t *testing.T) {
	f := openText(t, "save.ini", "[a]\nx=\"1\"\nx=\"2\"\n[b]\ny=\"3\"\n[a]\nx=\"4\"\nx (2)=\"5\"\n")
	for key, want := range map[string]string{"x": "1", "x (2)": "2", "x (3)": "4", "x (2) (2)": "5"} {
		if n := nodeAt(t, f, "a", key); n.Value != want {
			t.Errorf("%s: %+v, esperava %s", key, n, want)
		}
	}
	if err := setNode(f, "9", "a", "x (3)"); err != nil {
		t.Fatal(err)
	}
	if got := bytesOf(t, f); got != "[a]\nx=\"1\"\nx=\"2\"\n[b]\ny=\"3\"\n[a]\nx=\"9\"\nx (2)=\"5\"\n" {
		t.Errorf("%q", got)
	}
}

// buffer_string termina em um byte nulo, e buffer_save grava o buffer inteiro.
func TestGameMakerBufferPaddingIsKept(t *testing.T) {
	for _, pad := range []string{"\x00", strings.Repeat("\x00", 100)} {
		for _, c := range []struct{ text, want, section, key string }{
			{"[a]\r\nouro=\"1.000000\"\r\n", "[a]\r\nouro=\"7.000000\"\r\n", "a", "ouro"},
			{`{"a":{"ouro":1.0}}`, `{"a":{"ouro":7}}`, "a", "ouro"},
		} {
			f := openText(t, "save.sav", c.text+pad)
			if got := bytesOf(t, f); got != c.text+pad {
				t.Errorf("sem edição: %q", got)
			}
			if err := setNode(f, "7", c.section, c.key); err != nil {
				t.Fatal(err)
			}
			if got := bytesOf(t, saveAndReopen(t, f)); got != c.want+pad {
				t.Errorf("%q", got)
			}
		}
	}
}

// No HTML5, buffer_save grava em base64.
func TestINIInsideBase64(t *testing.T) {
	f := openText(t, "save.dat", base64.StdEncoding.EncodeToString([]byte("[a]\r\nouro=\"1.000000\"\r\n")))
	if err := setNode(f, "2", "a", "ouro"); err != nil {
		t.Fatal(err)
	}
	f = saveAndReopen(t, f)
	if n := nodeAt(t, f, "a", "ouro"); n.Value != "2.000000" || f.Doc.Container() != "none+base64 + INI" {
		t.Errorf("%+v em %q", n, f.Doc.Container())
	}
}

// Dentro de um ZIP, cada arquivo destes que abrisse impediria de abrir o save.
func TestTextFilesAreNotINISaves(t *testing.T) {
	texts := map[string]string{
		"leia-me.txt":     "Meu Jogo 1.0\n\n[Controles]\nSetas = mover\n",
		"controles.txt":   "[Controles]\nSetas = mover\nZ = confirmar\n",
		"README.md":       "# Meu Jogo\n\n[site](https://example.com)\n\nvolume = 1\n",
		"log.txt":         "[12:00:01] iniciou\n[12:00:02] ouro=\"5\"\n",
		"secao.txt":       "[só um título]\n",
		"desktop.ini":     "[.ShellClassInfo]\r\nIconFile=jogo.ico\r\nIconIndex=0\r\n",
		"aberto.ini":      "[a]\nb=\"1\n",
		"sobra.ini":       "[a]\nb=\"1\" 2\n",
		"vazio.ini":       "[a]\nb=\n",
		"nulo no meio":    "[a]\nb=\"1\x002\"\n",
		"outro codigo":    "[a]\nb=\"Jos\xe9\"\n",
		"fora da secao":   "a=\"1\"\n[b]\nc=\"2\"\nd=x\n",
		"so nulos no fim": "\x00\x00",
	}
	for name, text := range texts {
		if d, err := Decode(name, []byte(text), &gamedb.DB{}); err == nil {
			t.Errorf("%s abriu como %s", name, d.Engine())
		}
	}
	if _, err := Decode("vazio.ini", []byte("[a]\nb=x\n"), &gamedb.DB{}); err != errNotINI {
		t.Errorf("a mensagem não explica o que falta no INI: %v", err)
	}
	pack := zipOf(t, archived{"save.json", `{"gold":1}`}, archived{"leia-me.txt", texts["controles.txt"]},
		archived{"README.md", texts["README.md"]})
	if d, err := Decode("a.zip", pack, &gamedb.DB{}); err != nil || d.Engine() != "JSON genérico" {
		t.Errorf("%v %v", d, err)
	}
}

func FuzzINI(f *testing.F) {
	sample, err := os.ReadFile(iniSample)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(sample)
	f.Add([]byte("[a]\nb=1 # c\nd='x\"' ; e\n[a]\nb=true\nf=\"'\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := openINI(data, container{outer: "none"})
		if err != nil {
			return
		}
		d := doc.(*iniDoc)
		sections, _ := d.Children(nil)
		for _, s := range sections[:min(len(sections), 5)] {
			values, _ := d.Children([]string{s.Key})
			for _, v := range values[:min(len(values), 5)] {
				path := []string{s.Key, v.Key}
				next := map[string]string{"number": "7.25", "bool": "false", "string": "d'água"}[v.Kind]
				if err := d.SetNode(path, next); err != nil {
					t.Fatalf("%q %q: %v", path, next, err)
				}
				if err := d.SetNode(path, v.Value); err != nil {
					// Um texto com as duas aspas, ou uma barra no fim, só é preservado.
					d.restore(data)
				}
			}
		}
		if len(d.sections) != len(sections) || bytes.Count(d.raw, []byte("\n")) != bytes.Count(data, []byte("\n")) {
			t.Fatalf("a edição mudou a estrutura: %q", d.raw)
		}
	})
}

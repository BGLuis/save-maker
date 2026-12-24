package save

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

const pgmmvSample = "testdata/pgmmv/Resources/save/play_1.json"

func TestPGMMVShowsProjectListsByID(t *testing.T) {
	d := mustOpen(t, pgmmvSample).Doc
	if d.Engine() != "Pixel Game Maker MV" {
		t.Fatalf("motor %q", d.Engine())
	}
	// O switch 13 é do motor, que o recalcula: não é oferecido para edição.
	wantSwitches := []Switch{{2002, "Porta aberta", false}, {2050, "Switch #2050", true}}
	if got := d.Switches(); len(got) != 2 || got[0] != wantSwitches[0] || got[1] != wantSwitches[1] {
		t.Errorf("switches: %+v", got)
	}
	want := []Variable{
		{ID: 2010, Name: "Vidas", Value: "3"}, {ID: 6, Name: "No. of Players", Value: "1", Fixed: true},
		{ID: 2008, Name: "Dinheiro", Value: "0.5"}, {ID: 2051, Name: "Variável #2051", Value: "-1"},
	}
	got := d.Variables()
	if len(got) != len(want) {
		t.Fatalf("variáveis: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("variável %d: %+v, esperava %+v", i, got[i], want[i])
		}
	}
}

// As listas não seguem a ordem dos ids, e o mesmo id existe em cada objeto do jogo:
// só o valor escolhido pode mudar.
func TestPGMMVEditsOnlyTheChosenValue(t *testing.T) {
	raw, err := os.ReadFile(pgmmvSample)
	if err != nil {
		t.Fatal(err)
	}
	lists := strings.LastIndex(string(raw), `"playData"`)
	for name, c := range map[string]struct {
		edit      func(Document) error
		old, next string
	}{
		"inteiro digitado vira decimal": {func(d Document) error { return d.SetVariable(2010, " 42 ") }, `"value": 3.0`, `"value": 42.0`},
		"decimal":                       {func(d Document) error { return d.SetVariable(2008, "2.25") }, `"value": 0.5`, `"value": 2.25`},
		"switch":                        {func(d Document) error { return d.SetSwitch(2002, true) }, `"value": false`, `"value": true`},
	} {
		f := mustOpen(t, pgmmvSample)
		mustEdit(t, f, c.edit)
		want := string(raw[:lists]) + strings.Replace(string(raw[lists:]), c.old, c.next, 1)
		if out, _ := f.Doc.Bytes(); string(out) != want {
			t.Errorf("%s: a edição mudou outra coisa\n%s", name, out)
		}
	}
	for name, edit := range map[string]func(Document) error{
		"variável só de leitura": func(d Document) error { return d.SetVariable(6, "2") },
		"switch só de leitura":   func(d Document) error { return d.SetSwitch(13, false) },
		"variável inexistente":   func(d Document) error { return d.SetVariable(1, "2") },
		"switch inexistente":     func(d Document) error { return d.SetSwitch(1, true) },
		"texto na variável":      func(d Document) error { return d.SetVariable(2010, "abc") },
	} {
		f := mustOpen(t, pgmmvSample)
		if err := f.Edit(edit); err == nil {
			t.Errorf("%s: a edição deveria falhar", name)
		}
	}
}

// O jogo lê os campos inteiros, como sceneId, com GetInt, que não aceita decimais.
func TestPGMMVTreeKeepsTheNumberKind(t *testing.T) {
	f := mustOpen(t, pgmmvSample)
	tree := f.Doc.(Tree)
	scene, rotation := []string{"sceneData", "sceneId"}, []string{"sceneData", "rotation"}
	for _, v := range []string{"2.5", "2.0", "2e0"} {
		if tree.CheckNode(scene, v) == nil || tree.SetNode(scene, v) == nil {
			t.Errorf("sceneId aceitou %q", v)
		}
	}
	if err := tree.SetNode(scene, "2"); err != nil {
		t.Error(err)
	}
	if err := tree.SetNode(rotation, "90"); err != nil {
		t.Error(err)
	}
	if err := tree.SetNode([]string{"scriptPluginInternals"}, " x "); err != nil {
		t.Error(err)
	}
	out, _ := f.Doc.Bytes()
	if !strings.Contains(string(out), `"scriptPluginInternals": " x "`) {
		t.Error("um texto perdeu os espaços")
	}
	if !strings.Contains(string(out), `"sceneId": 2,`) || !strings.Contains(string(out), `"rotation": 90.0,`) {
		t.Errorf("tipo do número mudou:\n%.200s", out)
	}
}

func TestPGMMVExplainsWhatItCannotOpen(t *testing.T) {
	raw, err := os.ReadFile(pgmmvSample)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"NaN", "Infinity", "-Infinity"} {
		_, err := Decode("play_1.json", []byte(strings.Replace(string(raw), "0.5", v, 1)), &gamedb.DB{})
		if err != errNotFinite {
			t.Errorf("%s: %v", v, err)
		}
	}
	if _, err := Decode("play_1.json", []byte("enc\x01\x02\x03\x04binário"), &gamedb.DB{}); err != errPGMMVEncrypted {
		t.Errorf("cifrado: %v", err)
	}
	// Uma seção com esse nome não é um vetor JSON.
	if d, err := Decode("a.ini", []byte("[NaN]\nouro=\"1.000000\"\n"), &gamedb.DB{}); err != nil || d.Container() != "INI" {
		t.Errorf("INI: %v", err)
	}
}

func TestPGMMVExportsAndImports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	f := mustOpen(t, pgmmvSample)
	if err := f.ExportTo(path); err != nil {
		t.Fatal(err)
	}
	exported, _ := os.ReadFile(path)
	out, err := Import(exported, "")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Decode("play_1.json", out, &gamedb.DB{})
	if err != nil || d.Engine() != "Pixel Game Maker MV" {
		t.Errorf("reimportado: %v (%v)", d, err)
	}
}

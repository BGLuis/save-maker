package save

import (
	"os"
	"path/filepath"
	"slices"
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
	wantSwitches := []Switch{{2002, "Porta aberta", true}, {2050, "Switch #2050", false}}
	if got := d.Switches(); len(got) != 2 || got[0] != wantSwitches[0] || got[1] != wantSwitches[1] {
		t.Errorf("switches: %+v", got)
	}
	want := []Variable{
		{ID: 6, Name: "No. of Players", Value: "1", Fixed: true}, {ID: 2008, Name: "Dinheiro", Value: "0.5"},
		{ID: 2010, Name: "Vidas", Value: "3"}, {ID: 2051, Name: "Variável #2051", Value: "-1"},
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
	missing := d.Missing()
	for _, s := range []Section{SectionItems, SectionWeapons, SectionArmors, SectionParty} {
		if !slices.Contains(missing, s) {
			t.Errorf("a seção %s aparece vazia", s)
		}
	}
	if len(missing) != 4 {
		t.Errorf("seções escondidas: %v", missing)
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
		"zero com expoente enorme":      {func(d Document) error { return d.SetVariable(2010, "0e999") }, `"value": 3.0`, `"value": 0.0`},
		"dígitos demais com expoente":   {func(d Document) error { return d.SetVariable(2010, "1"+strings.Repeat("0", 320)+"e-320") }, `"value": 3.0`, `"value": 1.0`},
		"decimal":                       {func(d Document) error { return d.SetVariable(2008, "2.25") }, `"value": 0.5`, `"value": 2.25`},
		"switch":                        {func(d Document) error { return d.SetSwitch(2050, true) }, `"value": false`, `"value": true`},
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
		// O leitor do jogo recusa o arquivo inteiro por um número destes.
		"expoente enorme": func(d Document) error { return d.SetVariable(2010, "1e999") },
		"dígitos demais":  func(d Document) error { return d.SetVariable(2010, strings.Repeat("9", 400)) },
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
	for _, c := range []struct {
		path  []string
		value string
	}{
		{scene, "2.5"}, {scene, "2.0"}, {scene, "2e0"}, {scene, "2147483648"}, {scene, "-2147483649"}, {scene, ""},
		{rotation, "1e999"}, {rotation, "-1e999"}, {rotation, "abc"}, {rotation, ""}, {rotation, "007"},
	} {
		check, set := tree.CheckNode(c.path, c.value), tree.SetNode(c.path, c.value)
		if check == nil || set == nil || check.Error() != set.Error() {
			t.Errorf("%v aceitou %q: %v, %v", c.path, c.value, check, set)
		} else if strings.Contains(check.Error(), ".0") && !strings.Contains(c.value, ".0") {
			t.Errorf("a mensagem mostra o que não foi digitado: %v", check)
		}
	}
	if err := tree.SetNode(scene, " 2 "); err != nil {
		t.Error(err)
	}
	if err := tree.SetNode(rotation, " 90 "); err != nil {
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

// O jogo nem sempre escreve um número com os mesmos dígitos que o Go escolheria:
// quem digita de volta o valor antigo precisa ver o save como estava.
func TestPGMMVKeepsTheTypedNumber(t *testing.T) {
	d := mustOpen(t, pgmmvSample).Doc
	for text, want := range map[string]string{
		"170.63333129882813": "170.63333129882813", "7344.9000000000009": "7344.9000000000009", "1e21": "1e21", "2.500": "2.500", "-0": "0", "-0.0": "0",
	} {
		if err := d.SetVariable(2010, text); err != nil {
			t.Fatal(err)
		}
		for _, v := range d.Variables() {
			if v.ID == 2010 && v.Value != want {
				t.Errorf("%q virou %q, esperava %q", text, v.Value, want)
			}
		}
	}
}

func TestPGMMVTreeRespectsReadOnly(t *testing.T) {
	tree := mustOpen(t, pgmmvSample).Doc.(Tree)
	for item, readOnly := range map[string]bool{"0": false, "1": true} {
		path := []string{"playData", "variableList", item}
		nodes, err := tree.Children(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range nodes {
			err := tree.SetNode(append(path, n.Key), n.Value)
			if n.ReadOnly != readOnly || (err != nil) != readOnly || (tree.CheckNode(append(path, n.Key), n.Value) != nil) != readOnly {
				t.Errorf("item %s, %s: só leitura %v, %v", item, n.Key, n.ReadOnly, err)
			}
		}
	}
}

func TestPGMMVIsRecognizedByBothLists(t *testing.T) {
	for name, text := range map[string]string{
		"a.json":    `{"playData":{"switchList":[]}}`,
		"b.json":    `{"playData":{"variableList":[]}}`,
		"c.rpgsave": `{"party":{"_gold":7},"playData":{"switchList":[],"variableList":[]}}`,
	} {
		d, err := Decode(name, []byte(text), &gamedb.DB{})
		if err != nil || d.Engine() == enginePGMMV {
			t.Errorf("%s: %v", name, err)
		}
	}
	d, err := Decode("play_1.json", []byte(`{"playData":{"switchList":[],"variableList":[{"id":1,"value":1.0},{"id":1,"value":2.0}]}}`), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetVariable(1, "5"); err != nil {
		t.Fatal(err)
	}
	if out, _ := d.Bytes(); !strings.Contains(string(out), `[{"id":1,"value":5.0},{"id":1,"value":2.0}]`) {
		t.Errorf("id repetido: %s", out)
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
	for _, start := range []string{"\uFEFF", " \r\n"} {
		if _, err := Decode("play_1.json", []byte(start+`{"a":NaN}`), &gamedb.DB{}); err != errNotFinite {
			t.Errorf("começando com %q: %v", start, err)
		}
	}
	if _, err := Decode("play_1.json", []byte("enc\x01\x02\x03\x04binário"), &gamedb.DB{}); err != errPGMMVEncrypted {
		t.Errorf("cifrado: %v", err)
	}
	// As mensagens dos outros formatos continuam as mesmas.
	for name, text := range map[string]string{"a.ini": "[Infinity]\nx=y z\n", "b.es3": "NaN\x01\x02", "c.sav": "NaN", "d.json": "Infinity Blade", "e.dat": "enc\x01\x02"} {
		if _, err := Decode(name, []byte(text), &gamedb.DB{}); err == nil || err == errNotFinite || err == errPGMMVEncrypted {
			t.Errorf("%s: %v", name, err)
		}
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

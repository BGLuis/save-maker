package save

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Sintético, com os campos de um save real: componentes em JSON, com e sem recuo, em
// Lua, em lista separada por vírgulas e em texto simples.
const pixelCrushersSample = "testdata/pixelcrushers.dat"

func pixelCrushers(t testing.TB, text string) *pixelCrushersDoc {
	t.Helper()
	d, err := Decode("save_1.dat", []byte(text), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	doc, ok := d.(*pixelCrushersDoc)
	if !ok {
		t.Fatalf("aberto como %s", d.Engine())
	}
	return doc
}

func TestPixelCrushersShowsRecordsByKey(t *testing.T) {
	f := mustOpen(t, pixelCrushersSample)
	if f.Doc.Engine() != "Unity (Pixel Crushers)" {
		t.Fatalf("motor %q", f.Doc.Engine())
	}
	if n := nodeAt(t, f, "m_list"); n.Kind != "object" || n.Children != 9 {
		t.Errorf("m_list: %+v", n)
	}
	records, err := f.Doc.(Tree).Children([]string{"m_list"})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, n := range records {
		keys = append(keys, n.Key)
	}
	if want := []string{"DialogueSystemSaver", "Inventory", "Shop", "BuildInfo", "Faction", "Door", "Door (2)", "Empty", "List"}; !slices.Equal(keys, want) {
		t.Errorf("registros: %q", keys)
	}
	for _, c := range []struct{ path, kind, value string }{
		{"m_sceneName", "string", "Town"},
		{"m_list.Inventory", "object", ""},
		{"m_list.Inventory.sceneIndex", "number", "-1"},
		{"m_list.Inventory.data", "object", ""},
		{"m_list.Inventory.data.gold", "number", "250"},
		{"m_list.Inventory.data.path", "string", `C:\saves`},
		{"m_list.Shop.data.slots.0.count", "number", "2"},
		{"m_list.Door.data.open", "bool", "false"},
		{"m_list.Door (2).data.open", "bool", "true"},
		{"m_list.List.data.1", "number", "2"},
		{"m_list.BuildInfo.data", "string", "0.0.0"},
		{"m_list.Faction.data", "string", "1,Guarda,0.5,3"},
		{"m_list.Empty.data", "string", ""},
		{"m_list.DialogueSystemSaver.data", "string", `Variable={Alert="", Gold=10, HasMap=true}; Item={Quest1={State="active"}};`},
	} {
		if n := nodeAt(t, f, strings.Split(c.path, ".")...); n.Kind != c.kind || n.Value != c.value {
			t.Errorf("%s: %+v", c.path, n)
		}
	}
}

func TestPixelCrushersEditsOnlyTheChosenValue(t *testing.T) {
	raw, err := os.ReadFile(pixelCrushersSample)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, value, old, next string }{
		{"m_list.Inventory.data.gold", "9999", `{\"gold\":250`, `{\"gold\":9999`},
		{"m_list.Inventory.data.speed", "2", `\"speed\":1.0`, `\"speed\":2.0`},
		{"m_list.Inventory.data.path", `D:\"x"`, `\"C:\\\\saves\"`, `\"D:\\\\\\\"x\\\"\"`},
		{"m_list.Shop.data.gold", "7", `{\n    \"gold\": 250`, `{\n    \"gold\": 7`},
		{"m_list.Shop.data.slots.0.count", "5", `\"count\": 2\n`, `\"count\": 5\n`},
		{"m_list.Shop.data.hero.name", "Ana", `Zé`, `Ana`},
		{"m_list.Door.data.open", "true", `\"open\":false`, `\"open\":true`},
		{"m_list.Door (2).data.open", "false", `\"open\":true`, `\"open\":false`},
		{"m_list.List.data.1", "20", `[1,2,3]`, `[1,20,3]`},
		{"m_list.Shop.sceneIndex", "6", `"sceneIndex":2`, `"sceneIndex":6`},
		{"m_list.BuildInfo.data", "0.0.1", `0.0.0`, `0.0.1`},
		{"m_list.DialogueSystemSaver.data", `Variable={Alert="", Gold=99, HasMap=true}; Item={Quest1={State="active"}};`, `Gold=10`, `Gold=99`},
		{"m_version", "2", `"m_version":1`, `"m_version":2`},
		{"m_list.Inventory.data.gold", "18446744073709551615", `{\"gold\":250`, `{\"gold\":18446744073709551615`},
	} {
		if strings.Count(string(raw), c.old) != 1 {
			t.Fatalf("%s: %s não aparece uma só vez na amostra", c.path, c.old)
		}
		f := mustOpen(t, copyFixture(t, pixelCrushersSample))
		mustSetNode(t, f, c.value, strings.Split(c.path, ".")...)
		if out, _ := f.Doc.Bytes(); string(out) != strings.Replace(string(raw), c.old, c.next, 1) {
			t.Errorf("%s: a edição mudou outra coisa\n%s", c.path, out)
		}
		if ok, err := f.Undo(); !ok || err != nil {
			t.Fatalf("%s: desfazer: %v, %v", c.path, ok, err)
		}
		if out, _ := f.Doc.Bytes(); string(out) != string(raw) || f.Dirty() {
			t.Errorf("%s: desfazer não devolveu o save original", c.path)
		}
		f.Redo()
		f = saveAndReopen(t, f)
		path := strings.Split(c.path, ".")
		if n := nodeAt(t, f, path...); n.Value != c.value && n.Value != c.value+".0" {
			t.Errorf("%s: %+v depois de reabrir", c.path, n)
		}
	}
}

// O texto de data pode vir com escapes que este programa não escolheria. Várias edições
// no mesmo registro, juntas ou não, só trocam os valores.
func TestPixelCrushersKeepsTheEscapeStyle(t *testing.T) {
	record := func(a, b, c string) string {
		return `{"m_version":1,"m_sceneName":"Vila \u00e9","m_list":[{"key":"A","sceneIndex":-1,"data":"\u007B\u0022a\u0022:` + a +
			`,\"url\":\"x:\/\/caf\u00e9\\u00e9\\\/\",\u0022b\u0022: ` + b + ` ,\u0022t\u0022:\"` + c + `\"}"}]}`
	}
	f := &File{Path: filepath.Join(t.TempDir(), "save_1.dat"), Doc: pixelCrushers(t, record("1", "2", "x")), DB: &gamedb.DB{}}
	err := f.Edit(func(d Document) error {
		for key, value := range map[string]string{"a": "10", "b": "20", "t": `y"é`} {
			if err := d.(Tree).SetNode([]string{"m_list", "A", "data", key}, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := f.Doc.Bytes(); string(out) != record("10", "20", `y\\\"é`) {
		t.Errorf("got  %s\nwant %s", out, record("10", "20", `y\\\"é`))
	}
	mustSetNode(t, f, "3", "m_list", "A", "data", "b")
	f.Undo()
	f.Undo()
	if out, _ := f.Doc.Bytes(); string(out) != record("1", "2", "x") {
		t.Errorf("desfazer: %s", out)
	}
}

// Um inteiro no arquivo é um campo inteiro da classe do jogo, e um decimal, um campo
// decimal. Os do próprio Save System têm 32 bits.
func TestPixelCrushersRefusesTheSameInBothChecks(t *testing.T) {
	f := mustOpen(t, pixelCrushersSample)
	tree := f.Doc.(Tree)
	before, _ := f.Doc.Bytes()
	for _, c := range []struct{ path, value string }{
		{"m_list.Inventory.data.gold", "2.5"}, {"m_list.Inventory.data.gold", "1e3"}, {"m_list.Inventory.data.gold", "abc"},
		{"m_list.Inventory.data.gold", "99999999999999999999"}, {"m_list.Inventory.data.gold", ""}, {"m_list.Inventory.data.gold", "007"},
		{"m_list.Inventory.data.speed", "1e999"}, {"m_list.Inventory.data.speed", "abc"},
		{"m_list.Inventory.sceneIndex", "0.5"}, {"m_version", "1.5"},
		{"m_list.Inventory.sceneIndex", "2147483648"}, {"m_version", "-2147483649"},
		{"m_list.Door.data.open", "talvez"},
		{"m_list.Inventory.data", "{}"}, {"m_list.Inventory.data.slots", "x"}, {"m_list.Inventory", "x"}, {"m_list", "x"},
		{"m_list.Inventory.key", "Outro"}, {"m_list.Inventory.key", "Inventory"},
		{"m_list.Nada.data", "x"}, {"m_list.Door (3).data.open", "true"}, {"m_list.1.data.gold", "1"},
		{"m_list.Inventory.data.nada", "1"}, {"m_list.BuildInfo.data.x", "1"}, {"nada", "1"},
	} {
		path := strings.Split(c.path, ".")
		check, set := tree.CheckNode(path, c.value), tree.SetNode(path, c.value)
		if check == nil || set == nil || check.Error() != set.Error() {
			t.Errorf("%s aceitou %q: %v, %v", c.path, c.value, check, set)
		}
	}
	if tree.CheckNode(nil, "x") == nil || tree.SetNode(nil, "x") == nil {
		t.Error("a raiz foi trocada")
	}
	if err := tree.CheckNode([]string{"m_list", "Inventory", "data", "gold"}, "5"); err != nil {
		t.Error(err)
	}
	if out, _ := f.Doc.Bytes(); string(out) != string(before) {
		t.Error("uma edição recusada ou só conferida mudou o save")
	}
}

// Trocar a chave de um registro mudaria o caminho dele e dos iguais: uma edição feita
// junto cairia no registro errado.
func TestPixelCrushersKeyIsReadOnly(t *testing.T) {
	nodes, err := mustOpen(t, pixelCrushersSample).Doc.(Tree).Children([]string{"m_list", "Door"})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if n.ReadOnly != (n.Key == "key") {
			t.Errorf("%+v", n)
		}
	}
	// Um componente pode ter um campo com o mesmo nome.
	d := pixelCrushers(t, `{"m_version":1,"m_sceneName":"","m_list":[{"key":"A","sceneIndex":0,"data":"{\"key\":\"x\"}"}]}`)
	nodes, _ = d.Children([]string{"m_list", "A", "data"})
	if len(nodes) != 1 || nodes[0].ReadOnly || d.SetNode([]string{"m_list", "A", "data", "key"}, "y") != nil {
		t.Errorf("o campo key do componente ficou só para leitura: %+v", nodes)
	}
}

func TestPixelCrushersNamesEveryRepeatedKey(t *testing.T) {
	record := func(key, n string) string { return `{"key":"` + key + `","sceneIndex":0,"data":"{\"n\":` + n + `}"}` }
	d := pixelCrushers(t, `{"m_version":1,"m_sceneName":"","m_list":[`+strings.Join([]string{
		record("A (2)", "0"), record("A", "1"), record("A", "2"), record("A (2)", "3"), record("", "4"), record("", "5"),
	}, ",")+`]}`)
	nodes, _ := d.Children([]string{"m_list"})
	seen := map[string]bool{}
	for i, n := range nodes {
		inner, err := d.Children([]string{"m_list", n.Key, "data"})
		if err != nil || len(inner) != 1 || inner[0].Value != string(rune('0'+i)) || seen[n.Key] {
			t.Errorf("registro %d, %q: %+v, %v", i, n.Key, inner, err)
		}
		seen[n.Key] = true
	}
	if len(seen) != 6 {
		t.Errorf("%d registros", len(seen))
	}
}

func TestPixelCrushersNearMissesStayAsBefore(t *testing.T) {
	const list = `"m_list":[{"key":"A","sceneIndex":0,"data":"{}"}]`
	for name, c := range map[string]struct{ file, text, engine string }{
		"sem versão":            {"a.dat", `{"m_sceneName":"",` + list + `}`, "JSON genérico"},
		"sem cena":              {"a.dat", `{"m_version":1,` + list + `}`, "JSON genérico"},
		"sem lista":             {"a.dat", `{"m_version":1,"m_sceneName":""}`, "JSON genérico"},
		"versão em texto":       {"a.dat", `{"m_version":"1.2.3","m_sceneName":"",` + list + `}`, "JSON genérico"},
		"versão nula":           {"a.dat", `{"m_version":null,"m_sceneName":"",` + list + `}`, "JSON genérico"},
		"cena em número":        {"a.dat", `{"m_version":1,"m_sceneName":2,` + list + `}`, "JSON genérico"},
		"lista em objeto":       {"a.dat", `{"m_version":1,"m_sceneName":"","m_list":{}}`, "JSON genérico"},
		"registro sem chave":    {"a.dat", `{"m_version":1,"m_sceneName":"","m_list":[{"data":"{}"}]}`, "JSON genérico"},
		"registro em número":    {"a.dat", `{"m_version":1,"m_sceneName":"","m_list":[1]}`, "JSON genérico"},
		"só dentro de um nó":    {"a.dat", `{"save":{"m_version":1,"m_sceneName":"",` + list + `}}`, "JSON genérico"},
		"grupo do RPG Maker":    {"a.json", `{"party":{"_gold":7},"m_version":1,"m_sceneName":"",` + list + `}`, "RPG Maker MV/MZ"},
		"Pixel Game Maker":      {"a.json", `{"playData":{"switchList":[],"variableList":[]},"m_version":1,"m_sceneName":"",` + list + `}`, enginePGMMV},
		"lista vazia, sem nada": {"a.dat", `{"m_version":1,"m_sceneName":"","m_list":[]}`, enginePixelCrushers},
	} {
		d, err := Decode(c.file, []byte(c.text), &gamedb.DB{})
		if err != nil || d.Engine() != c.engine {
			t.Errorf("%s: %v (%v), esperava %s", name, d, err, c.engine)
		}
	}
}

// A regra dos inteiros vem dos registros. O que mais houver no arquivo continua editável
// como antes, e a árvore aceita o mesmo que as outras telas.
func TestPixelCrushersKeepsOtherFieldsAsGenericJSON(t *testing.T) {
	d := pixelCrushers(t, `{"m_version":1,"m_sceneName":"","gold":5,"variables":[0,3],"m_list":[{"key":"A","sceneIndex":"x1","data":"{}"}]}`)
	for _, c := range []struct{ path, value string }{
		{"variables.1", "2.5"}, {"gold", "1.5"}, {"m_list.A.sceneIndex", "x2"},
	} {
		path := strings.Split(c.path, ".")
		if err := errors.Join(d.CheckNode(path, c.value), d.SetNode(path, c.value)); err != nil {
			t.Errorf("%s: %v", c.path, err)
		}
	}
	if err := d.SetVariable(1, "3.5"); err != nil {
		t.Error(err)
	}
	want := `{"m_version":1,"m_sceneName":"","gold":1.5,"variables":[0,3.5],"m_list":[{"key":"A","sceneIndex":"x2","data":"{}"}]}`
	if out, _ := d.Bytes(); string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
}

// Uma edição muda o data que estava aberto na memória: depois de desfazer, ele não pode
// reaparecer na árvore nem voltar ao arquivo com a edição seguinte.
func TestPixelCrushersForgetsTheUndoneValue(t *testing.T) {
	raw, err := os.ReadFile(pixelCrushersSample)
	if err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, pixelCrushersSample)
	mustSetNode(t, f, "9999", "m_list", "Inventory", "data", "gold")
	if ok, err := f.Undo(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if n := nodeAt(t, f, "m_list", "Inventory", "data", "gold"); n.Value != "250" {
		t.Errorf("a árvore ainda mostra %s", n.Value)
	}
	mustSetNode(t, f, "2.5", "m_list", "Inventory", "data", "speed")
	if out, _ := f.Doc.Bytes(); string(out) != strings.Replace(string(raw), `\"speed\":1.0`, `\"speed\":2.5`, 1) {
		t.Errorf("o valor desfeito voltou:\n%s", out)
	}
}

func TestPixelCrushersExportsAndImports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	f := mustOpen(t, pixelCrushersSample)
	mustSetNode(t, f, "9", "m_list", "Shop", "data", "gold")
	if err := f.ExportTo(path); err != nil {
		t.Fatal(err)
	}
	exported, _ := os.ReadFile(path)
	out, err := Import(exported, "")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := f.Doc.Bytes()
	if string(out) != strings.TrimSpace(string(want)) {
		t.Errorf("reimportado:\n%s", out)
	}
}

// A árvore é relida a cada tecla: o mesmo registro não pode ser interpretado de novo a
// cada leitura.
func TestPixelCrushersParsesAnOpenRecordOnce(t *testing.T) {
	big := `{\"n\":1,\"list\":[` + strings.Repeat("0,", 200_000) + `0]}`
	d := pixelCrushers(t, `{"m_version":1,"m_sceneName":"","m_list":[{"key":"A","sceneIndex":0,"data":"`+big+`"}]}`)
	path := []string{"m_list", "A"}
	if _, err := d.Children(path); err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(20, func() { d.Children(path); d.CheckNode([]string{"m_list", "A", "data", "n"}, "2") }); n > 1000 {
		t.Errorf("%v alocações por leitura", n)
	}
	// Listar os registros não abre nenhum.
	d.opened.text = ""
	d.Children([]string{"m_list"})
	if d.opened.text != "" {
		t.Error("listar m_list abriu um registro")
	}
}

func FuzzPixelCrushers(f *testing.F) {
	sample, err := os.ReadFile(pixelCrushersSample)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(string(sample), "7")
	f.Add(`{"m_version":1,"m_sceneName":"","m_list":[{"key":"A","sceneIndex":0,"data":"{\u0022a\u0022:1,\"a\":[\"\ud83d\"]}"}]}`, "é\"")
	f.Add(`{"m_version":1,"m_sceneName":"","m_list":[{"key":"A","data":{"key":"x"}},{"key":"A"},{"key":"A (2)","data":"[[1.5]]"}]}`, "2")
	f.Fuzz(func(t *testing.T, text, value string) {
		// Sem passar pelas camadas de compressão, que têm os próprios testes.
		v, err := parseJSON([]byte(text))
		if err != nil {
			return
		}
		d, err := bindJSON([]byte(text), v, container{outer: "none"}, "", &gamedb.DB{})
		doc, ok := d.(*pixelCrushersDoc)
		if err != nil || !ok {
			return
		}
		var leaves [][]string
		var walk func(path []string)
		walk = func(path []string) {
			nodes, err := doc.Children(path)
			if err != nil {
				t.Fatalf("%q: %v", path, err)
			}
			seen := map[string]bool{}
			for _, n := range nodes {
				if seen[n.Key] {
					t.Fatalf("%q repetida em %q", n.Key, path)
				}
				seen[n.Key] = true
				at := append(slices.Clone(path), n.Key)
				if n.Kind == "object" || n.Kind == "array" {
					walk(at)
				} else if len(leaves) < 50 {
					leaves = append(leaves, at)
				}
			}
		}
		walk(nil)
		for _, path := range leaves {
			check, set := doc.CheckNode(path, value), doc.SetNode(path, value)
			if (check == nil) != (set == nil) || check != nil && check.Error() != set.Error() {
				t.Fatalf("%q = %q: %v, %v", path, value, check, set)
			}
			out, _ := doc.Bytes()
			if back, err := Decode("save_1.dat", out, &gamedb.DB{}); err != nil || back.Engine() != enginePixelCrushers {
				t.Fatalf("%q = %q não reabre: %v\n%s", path, value, err, out)
			}
		}
	})
}

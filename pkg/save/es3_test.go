package save

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// O arquivo é sintético, com o leiaute e as chaves numéricas do Easy Save.
const es3Fixture = "testdata/easysave.es3"

func readES3(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(es3Fixture)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func decodeES3(t *testing.T, name, data string) Document {
	t.Helper()
	d, err := Decode(name, []byte(data), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func plain(t *testing.T, d Document) string {
	t.Helper()
	data, err := d.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// O Easy Save perde o save se o tipo sumir; por isso só os bytes do valor mudam.
func TestES3EditChangesOnlyTheValue(t *testing.T) {
	src := readES3(t)
	edits := []struct {
		path     []string
		value    string
		old, new string
	}{
		{[]string{"volume"}, "1.25", `"value" : 0.75`, `"value" : 1.25`},
		{[]string{"alive"}, "false", `"value" : true`, `"value" : false`},
		{[]string{"playerName"}, "Bia\n“x”", `"Ana \"Lua\" \/ 日本"`, `"Bia\n\“x\”"`},
		{[]string{"position", "z"}, "3", `1E-05`, `3`},
		{[]string{"levels", "1"}, "9", `[1,2,3]`, `[1,9,3]`},
		{[]string{"stock", "potion"}, "99", `"potion":3`, `"potion":99`},
		{[]string{"rooms", "2"}, "77", `2:20`, `2:77`},
		{[]string{"hero", "weapon", "damage"}, "70", `"damage" : 7`, `"damage" : 70`},
		{[]string{"hero", "extra"}, "6", `"value" : 5`, `"value" : 6`},
	}
	for _, layer := range []string{"none", "gzip"} {
		t.Run(layer, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "SaveFile.es3")
			if err := os.WriteFile(path, wrapIn(t, layer, []byte(src)), 0o644); err != nil {
				t.Fatal(err)
			}
			f, want := mustOpen(t, path), src
			if f.Doc.Engine() != "Unity (Easy Save 3)" || f.Doc.Container() != layer {
				t.Fatalf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
			}
			mustEdit(t, f, func(d Document) error { return d.SetGold(9999) })
			want = strings.Replace(want, `"value" : 250`, `"value" : 9999`, 1)
			for _, e := range edits {
				if strings.Count(want, e.old) != 1 {
					t.Fatalf("%q não é único no arquivo de teste", e.old)
				}
				mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode(e.path, e.value) })
				want = strings.Replace(want, e.old, e.new, 1)
				if got := plain(t, f.Doc); got != want {
					t.Fatalf("%v: got\n%s\nwant\n%s", e.path, got, want)
				}
			}
			f = saveAndReopen(t, f)
			if got := plain(t, f.Doc); got != want || f.Doc.Container() != layer {
				t.Errorf("após gravar e reabrir em %q:\n%s", f.Doc.Container(), got)
			}
			if n := nodeAt(t, f, "playerName"); n.Value != "Bia\n“x”" || gold(t, f) != 9999 {
				t.Errorf("%+v", n)
			}
		})
	}
}

func TestES3UndoRestoresTheFile(t *testing.T) {
	src := readES3(t)
	f := mustOpen(t, copyFixture(t, es3Fixture))
	mustEdit(t, f, func(d Document) error { return d.SetGold(1) })
	mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode([]string{"levels", "0"}, "8") })
	f.Undo()
	f.Undo()
	if plain(t, f.Doc) != src || f.Dirty() {
		t.Error("desfazer tudo precisa devolver o arquivo original")
	}
	f.Redo()
	if gold(t, f) != 1 {
		t.Error("refazer não reaplicou o ouro")
	}
}

func TestES3TreeShowsTypeAndValueInOneNode(t *testing.T) {
	f := mustOpen(t, es3Fixture)
	for _, c := range []struct {
		path []string
		want Node
	}{
		{[]string{"gold"}, Node{Key: "gold", Kind: "number", Type: "int", Value: "250"}},
		{[]string{"playerName"}, Node{Key: "playerName", Kind: "string", Type: "string", Value: `Ana "Lua" / 日本`}},
		{[]string{"quest"}, Node{Key: "quest", Kind: "null", Type: "string", Value: "null", ReadOnly: true}},
		{[]string{"levels"}, Node{Key: "levels", Kind: "array", Type: "System.Int32[],mscorlib", Children: 3}},
		{[]string{"rooms", "1"}, Node{Key: "1", Kind: "number", Value: "10"}},
		{[]string{"hero", "weapon"}, Node{Key: "weapon", Kind: "object", Children: 2}},
		{[]string{"hero", "weapon", "__type"}, Node{Key: "__type", Kind: "string", Value: "Sword,Assembly-CSharp", ReadOnly: true}},
	} {
		if got := nodeAt(t, f, c.path...); got != c.want {
			t.Errorf("%v: %+v, esperava %+v", c.path, got, c.want)
		}
	}
	if got := f.Doc.Missing(); !reflect.DeepEqual(got, TreeOnly{}.Missing()) {
		t.Errorf("seções que não podem ser editadas apareceriam: %v", got)
	}
}

func TestES3RefusesEditsThatBreakTheSave(t *testing.T) {
	d := decodeES3(t, "a.es3", readES3(t))
	before := plain(t, d)
	for _, c := range []struct{ path, value string }{
		{"gold", "abc"}, {"gold", `1,"x":2`}, {"alive", "talvez"}, {"quest", "x"}, {"levels", "1"},
		{"hero.weapon.__type", "Outra"}, {"hero.nada", "1"}, {"gold.value", "1"},
	} {
		if err := d.(Tree).SetNode(strings.Split(c.path, "."), c.value); err == nil {
			t.Errorf("%s = %q foi aceito", c.path, c.value)
		}
	}
	if err := d.(Tree).SetNode(nil, "1"); err == nil {
		t.Error("a raiz foi trocada")
	}
	if err := decodeES3(t, "a.es3", `{"gold":{"__type":"string","value":"5"}}`).SetGold(1); err == nil {
		t.Error("ouro em texto viraria número")
	}
	if plain(t, d) != before {
		t.Error("uma edição recusada alterou o save")
	}
}

// Os jogos escolhem a extensão do arquivo, e um JSON qualquer pode ter "value".
func TestES3IsRecognisedByContent(t *testing.T) {
	const generic = "JSON genérico"
	for _, c := range []struct{ name, data, engine string }{
		{"a.save", `{"gold":{"__type":"int","value":1}}`, engineES3},
		{"a.dat", "\xEF\xBB\xBF" + `{"d":{"__type":"D","value":{1:2,{"x":1}:3}}}`, engineES3},
		{"a.txt", `{"gold":{"value":1}}`, generic},
		{"a.json", `{"gold":{"__type":"int","value":1},"version":2}`, generic},
		{"a.json", `{"gold":{"__type":"int","value":1,"min":0}}`, generic},
		{"a.json", `{"gold":{"__type":7,"value":1}}`, generic},
		{"a.json", `{}`, generic},
		{"a.es3", `{}`, engineES3},
		{"a.es3", `{"version":2}`, engineES3},
		{"a.sav", `{"party":{"_gold":1},"x":"__type"}`, "RPG Maker MV/MZ"},
	} {
		if got := decodeES3(t, c.name, c.data).Engine(); got != c.engine {
			t.Errorf("%s %s: %q, esperava %q", c.name, c.data, got, c.engine)
		}
	}
}

func TestES3UnreadableFileMentionsEncryption(t *testing.T) {
	rng := rand.New(rand.NewPCG(30, 3))
	for i := range 2000 {
		// AES-CBC: o vetor inicial e blocos de 16 bytes, sem nada reconhecível.
		data := make([]byte, 16*(2+rng.IntN(20)))
		for j := range data {
			data[j] = byte(rng.Uint32())
		}
		if bytes.HasPrefix(data, rubyHeader) {
			continue
		}
		if _, err := Decode("SaveFile.es3", data, &gamedb.DB{}); err == nil || !strings.Contains(err.Error(), "criptografado") {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
	// Um arquivo cortado não está criptografado, e o erro diz onde ele quebrou.
	src := readES3(t)
	for _, layer := range []string{"none", "gzip"} {
		_, err := Decode("SaveFile.es3", wrapIn(t, layer, []byte(src[:len(src)/2])), &gamedb.DB{})
		if err == nil || strings.Contains(err.Error(), "criptografado") || !strings.Contains(err.Error(), "fim inesperado") {
			t.Errorf("%s: %v", layer, err)
		}
	}
}

func TestES3ExportImportKeepsTheWholeFile(t *testing.T) {
	strict := `{"gold":{"__type":"int","value":250},"hero":{"__type":"Hero","value":{"hp":1.50,"n":null}}}`
	for name, src := range map[string]string{
		"json": strict,
		// O JSON não tem chave numérica nem repetida.
		"chave numérica": readES3(t),
		"chave repetida": `{"a":{"__type":"A","value":{"id":1,"id":2}}}`,
	} {
		for _, layer := range []string{"none", "gzip"} {
			f := &File{Doc: decodeES3(t, "a.es3", string(wrapIn(t, layer, []byte(src)))), DB: &gamedb.DB{}}
			exported := f.Export()
			out, err := Import(exported, "")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if d := decodeES3(t, "a.es3", string(out)); plain(t, d) != src || d.Container() != layer {
				t.Errorf("%s em %s: %s", name, d.Container(), plain(t, d))
			}
			if name == "json" && !bytes.Contains(exported, []byte(`"__type": "int"`)) {
				t.Errorf("o JSON exportado precisa ser legível: %s", exported)
			}
		}
	}
	if _, err := Import([]byte(`{"compression":"none","data":"{1:"}`), ""); err == nil {
		t.Error("um texto cortado viraria um save corrompido")
	}
}

func TestES3RepeatedKeysStayReachable(t *testing.T) {
	d := decodeES3(t, "a.es3", `{"a":{"__type":"A","value":{"id":1,"id (2)":5,"id":2}}}`)
	if err := d.(Tree).SetNode([]string{"a", "id (3)"}, "9"); err != nil {
		t.Fatal(err)
	}
	if got := plain(t, d); got != `{"a":{"__type":"A","value":{"id":1,"id (2)":5,"id":9}}}` {
		t.Error(got)
	}
}

func FuzzES3(f *testing.F) {
	src, err := os.ReadFile(es3Fixture)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(src)
	f.Add([]byte(`{"a":{"__type":"\“","value":[NaN,-Infinity,"\u00e9\q",{true:1,{"x":1}:[]}]}}`))
	f.Add([]byte(`{"a":"\`))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := openES3(data, container{outer: "none"}, ".es3")
		if err != nil {
			return
		}
		d := doc.(*es3Doc)
		if out, _ := d.Bytes(); !bytes.Equal(out, data) {
			t.Fatal("o save sem edição mudou")
		}
		d.export()
		var walk func(path []string, depth int)
		walk = func(path []string, depth int) {
			nodes, err := d.Children(path)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, n := range nodes {
				at := append(path[:len(path):len(path)], n.Key)
				if seen[n.Key] {
					t.Fatalf("nó repetido: %q", at)
				}
				seen[n.Key] = true
				if n.Kind == "string" && !n.ReadOnly {
					if err := d.SetNode(at, "x\"\\“"); err != nil {
						t.Fatal(err)
					}
					if _, err := openES3(d.raw, d.box, ".es3"); err != nil {
						t.Fatalf("a edição de %q estragou o save: %v", at, err)
					}
				}
				if n.Children > 0 && depth < 4 {
					walk(at, depth+1)
				}
			}
		}
		walk(nil, 0)
	})
}

package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/marshal"
	"github.com/BGLuis/save-maker/pkg/wolf"
)

const fixtures = "../../tests/fixtures/"

func copyFixture(t *testing.T, src string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "save", filepath.Base(src))
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func mustOpen(t *testing.T, path string) *File {
	t.Helper()
	f, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func mustEdit(t *testing.T, f *File, fn func(Document) error) {
	t.Helper()
	if err := f.Edit(fn); err != nil {
		t.Fatal(err)
	}
}

func saveAndReopen(t *testing.T, f *File) *File {
	t.Helper()
	if err := f.Save(""); err != nil {
		t.Fatal(err)
	}
	return mustOpen(t, f.Path)
}

func gold(t *testing.T, f *File) int {
	t.Helper()
	g, ok := f.Doc.Gold()
	if !ok {
		t.Fatal("ouro não encontrado")
	}
	return g
}

func findItem(items []Item, id string) (Item, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

// Sem edição, os formatos cujo codificador é determinístico precisam sair
// idênticos ao arquivo do motor.
func TestUntouchedSaveIsByteIdentical(t *testing.T) {
	for _, src := range []string{
		fixtures + "file2.rpgsave", fixtures + "sample.rvdata2", fixtures + "sample.rvdata",
		fixtures + "sample.rxdata", "testdata/Save01.lsd", "testdata/easysave.es3", iniSample, nrbfSample, ue4Sample, ue5Sample,
		godotData + "config.cfg", godotData + "dicionario.save", godotData + "objetos.sav", godotData + "sequencia.dat",
		pgmmvSample, pixelCrushersSample, vis4Sample, vis5Sample,
	} {
		raw, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		out, err := mustOpen(t, src).Doc.Bytes()
		if err != nil || !bytes.Equal(out, raw) {
			t.Errorf("%s: %d bytes, esperava %d (%v)", src, len(out), len(raw), err)
		}
	}
}

// Cada motor formata o JSON do seu jeito, e um save só pode diferir do original
// no valor que a pessoa editou.
func TestJSONKeepsItsFormatting(t *testing.T) {
	compact := `{"gold":77,"list":[1,{"a":"b"}],"empty":{}}`
	pretty := "{\n\t\"gold\": 77,\n\t\"list\": [\n\t\t1,\n\t\t{\n\t\t\t\"a\": \"b\"\n\t\t}\n\t],\n\t\"empty\": {}\n}"
	for name, text := range map[string]string{
		"compacto":            compact,
		"LF no fim":           compact + "\n",
		"CRLF no fim":         compact + "\r\n",
		"espaços em volta":    " \n" + compact + "\n\n",
		"BOM":                 "\uFEFF" + pretty,
		"nulos após a quebra": compact + "\n\x00\x00",
		"tabulação":           pretty,
		"2 espaços":           strings.ReplaceAll(pretty, "\t", "  "),
		"4 espaços":           strings.ReplaceAll(pretty, "\t", "    ") + "\n",
		"sem recuo":           strings.ReplaceAll(pretty, "\t", ""),
		"CRLF":                strings.ReplaceAll(pretty, "\n", "\r\n") + "\r\n",
		"uma linha":           `{"gold": 77, "list": [1, 2]}`,
		"escapes":             `{"gold":77,"n":"caf\u00e9 \/"}`,
	} {
		for _, box := range []string{"none", "gzip", "none+base64"} {
			d, err := Decode("a.json", wrapIn(t, box, []byte(text)), &gamedb.DB{})
			if err != nil {
				t.Errorf("%s em %s: %v", name, box, err)
				continue
			}
			if out, _ := d.Bytes(); !bytes.Equal(out, wrapIn(t, box, []byte(text))) {
				t.Errorf("%s em %s: sem edição, o arquivo mudou", name, box)
			}
			if err := d.SetGold(5); err != nil {
				t.Fatal(err)
			}
			want := wrapIn(t, box, []byte(strings.Replace(text, "77", "5", 1)))
			if out, _ := d.Bytes(); !bytes.Equal(out, want) {
				t.Errorf("%s em %s: a edição mudou mais que o valor", name, box)
			}
		}
	}
}

func TestSpaceAroundTextLayersIsKept(t *testing.T) {
	nrbf, err := os.ReadFile(nrbfSample)
	if err != nil {
		t.Fatal(err)
	}
	json := []byte(`{"party":{"_gold":7}}`)
	for name, raw := range map[string][]byte{
		"NRBF em base64":            slices.Concat(toBase64(nrbf), []byte("\r\n")),
		"JSON em base64":            slices.Concat([]byte("\n"), toBase64(json), []byte(" \n")),
		"lzstring":                  slices.Concat(wrapIn(t, "none+lzstring", json), []byte("\n")),
		"base64 dentro de gzip":     wrapIn(t, "gzip", slices.Concat(toBase64(json), []byte("\n"))),
		"base64 dentro de base64":   slices.Concat(toBase64(slices.Concat(toBase64(json), []byte("\r\n"))), []byte("\n")),
		"gzip em base64 com quebra": slices.Concat(toBase64(wrapIn(t, "gzip", json)), []byte("\n")),
	} {
		d, err := Decode("a.dat", raw, &gamedb.DB{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, raw) {
			t.Errorf("%s: sem edição, o arquivo mudou", name)
		}
	}
}

// Muitos codificadores quebram o base64 em linhas de 64 ou 76 colunas, e a edição
// precisa quebrar o texto novo do mesmo jeito.
func TestBase64KeepsItsLineBreaks(t *testing.T) {
	text := `{"gold":77,"s":"` + strings.Repeat("abc", 100) + `"}`
	broken := func(text, eol string, width int) []byte {
		var lines []string
		for line := range slices.Chunk(toBase64([]byte(text)), width) {
			lines = append(lines, string(line))
		}
		return []byte(strings.Join(lines, eol))
	}
	edited := strings.Replace(text, "77", "123456789", 1)
	for name, wrap := range map[string]func(text string) []byte{
		"76 colunas com CRLF": func(text string) []byte { return append(broken(text, "\r\n", 76), "\r\n"...) },
		"64 colunas com LF":   func(text string) []byte { return broken(text, "\n", 64) },
		"CR":                  func(text string) []byte { return broken(text, "\r", 76) },
		"dentro de gzip":      func(text string) []byte { return wrapIn(t, "gzip", broken(text, "\n", 76)) },
		"dentro de base64":    func(text string) []byte { return broken(string(broken(text, "\n", 64)), "\r\n", 76) },
	} {
		d, err := Decode("a.dat", wrap(text), &gamedb.DB{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, wrap(text)) {
			t.Errorf("%s: sem edição, o arquivo mudou", name)
		}
		if err := d.SetGold(123456789); err != nil {
			t.Fatal(err)
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, wrap(edited)) {
			t.Errorf("%s: a edição mudou as quebras de linha", name)
		}
	}
}

// Repetir a quebra de um arquivo hostil a cada linha nova esgotaria a memória.
func TestOddBase64LineBreaksAreNotRepeated(t *testing.T) {
	json := `{"gold":7,"s":"` + strings.Repeat("abc", 100) + `"}`
	text := string(toBase64([]byte(json)))
	for name, raw := range map[string]string{
		"quebra enorme":        text[:40] + strings.Repeat("\n", 1<<16) + text[40:80] + strings.Repeat("\n", 1<<16) + text[80:],
		"primeira linha curta": text[:1] + "\r\n" + text[1:],
	} {
		d, err := Decode("a.dat", []byte(raw), &gamedb.DB{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out, _ := d.Bytes(); string(out) != text {
			t.Errorf("%s: %d bytes, esperava %d", name, len(out), len(text))
		}
	}
}

func toBase64(data []byte) []byte { return layerNamed("base64").wrap(data) }

// Toda edição oferecida pela interface precisa sobreviver a gravar e reabrir.
func TestEditsPersistInEveryFormat(t *testing.T) {
	cases := []struct {
		src           string
		engine, actor string
		stat          string
		item          string
		hasSwitch     bool
	}{
		{fixtures + "file2.rpgsave", "RPG Maker MV", "1", "atk_plus", "3", true},
		{fixtures + "sample.rmmzsave", "RPG Maker MZ", "1", "hp", "3", true},
		{fixtures + "sample.rvdata2", "RPG Maker VX Ace", "1", "hp", "3", true},
		{fixtures + "sample.rvdata", "RPG Maker VX", "1", "hp", "3", true},
		{fixtures + "sample.rxdata", "RPG Maker XP", "1", "hp", "3", true},
		{"testdata/Save01.lsd", "RPG Maker 2000/2003", "3", "hp", "5", true},
	}
	for _, c := range cases {
		t.Run(filepath.Base(c.src), func(t *testing.T) {
			f := mustOpen(t, copyFixture(t, c.src))
			if f.Doc.Engine() != c.engine {
				t.Errorf("motor %q", f.Doc.Engine())
			}
			mustEdit(t, f, func(d Document) error { return d.SetGold(54321) })
			mustEdit(t, f, func(d Document) error { return d.SetItem(gamedb.Items, c.item, 42) })
			mustEdit(t, f, func(d Document) error { return d.SetSwitch(7, true) })
			mustEdit(t, f, func(d Document) error { return d.SetVariable(9, "-12") })
			mustEdit(t, f, func(d Document) error { return d.SetActor(c.actor, "level", 30) })
			mustEdit(t, f, func(d Document) error { return d.SetActor(c.actor, c.stat, 77) })

			f = saveAndReopen(t, f)
			if gold(t, f) != 54321 {
				t.Errorf("ouro %d", gold(t, f))
			}
			if it, _ := findItem(f.Doc.Items(gamedb.Items), c.item); it.Quantity != 42 {
				t.Errorf("item: %+v", it)
			}
			if sw := f.Doc.Switches(); len(sw) < 7 || !sw[6].Value || sw[6].ID != 7 {
				t.Error("switch 7 não ficou ligado")
			}
			if v := f.Doc.Variables(); len(v) < 9 || v[8].Value != "-12" || v[8].ID != 9 {
				t.Error("variável 9 não foi gravada")
			}
			for _, a := range f.Doc.Actors() {
				if a.ID != c.actor {
					continue
				}
				if lv, _ := a.Stat("level"); lv != 30 {
					t.Errorf("nível %d", lv)
				}
				if v, _ := a.Stat(c.stat); v != 77 {
					t.Errorf("%s = %d", c.stat, v)
				}
				return
			}
			t.Error("personagem sumiu")
		})
	}
}

// Valores obtidos com o liblcf, que gravou o arquivo.
func TestLSDMatchesLiblcf(t *testing.T) {
	d := mustOpen(t, "testdata/Save01.lsd").Doc
	if g, _ := d.Gold(); g != 12345 {
		t.Errorf("ouro %d", g)
	}
	if clock, steps := d.Progress(); clock != "01:02:05" || steps != 678 {
		t.Errorf("progresso %s %d", clock, steps)
	}
	want := []Item{{"2", "Item #2", 3}, {"9", "Item #9", 1}}
	if got := d.Items(gamedb.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("itens %+v", got)
	}
	if v := d.Variables(); len(v) != 3 || v[1].Value != "-7" || v[2].Value != "100000" {
		t.Errorf("variáveis %+v", v)
	}
	a := d.Actors()
	if len(a) != 2 || a[0].Name != "Alex" || !a[0].InParty || a[1].Name != "Personagem #3" || a[1].InParty {
		t.Fatalf("personagens %+v", a)
	}
	if hp, _ := a[0].Stat("hp"); hp != 230 {
		t.Errorf("hp %d", hp)
	}
	if err := d.SetItem(gamedb.Items, "2", 100); err == nil {
		t.Error("quantidade é um byte e o motor limita a 99; esperava erro")
	}
}

func TestLevelBringsExperience(t *testing.T) {
	f := mustOpen(t, copyFixture(t, fixtures+"file2.rpgsave"))
	mustEdit(t, f, func(d Document) error { return d.SetActor("1", "level", 2) })
	low, _ := f.Doc.Actors()[0].Stat("exp")
	mustEdit(t, f, func(d Document) error { return d.SetActor("1", "level", 50) })
	high, _ := f.Doc.Actors()[0].Stat("exp")
	if low <= 0 || high <= low {
		t.Errorf("exp do nível 2 = %d, do nível 50 = %d", low, high)
	}
}

func TestVariableKeepsItsType(t *testing.T) {
	d, err := Decode("a.json", []byte(`{"party":{"_gold":1},"variables":{"_data":[null,"12",3,true,[1]]}}`), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetVariable(1, "99"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetVariable(2, "4"); err != nil {
		t.Fatal(err)
	}
	if d.SetVariable(3, "talvez") == nil || d.SetVariable(4, "1") == nil {
		t.Error("troca de tipo deveria falhar")
	}
	out, _ := d.Bytes()
	if want := `{"party":{"_gold":1},"variables":{"_data":[null,"99",4,true,[1]]}}`; string(out) != want {
		t.Errorf("got %s", out)
	}
}

func TestContainersRoundTrip(t *testing.T) {
	// Os "?" viram "/" no base64 e "_" no base64url, o que diferencia os dois.
	text := `{"party":{"_gold":7,"n":"ação 剣  ???"}}`
	for _, name := range []string{"none", "gzip", "zlib", "raw-zlib", "zlib-utf8", "raw-zlib-utf8", "none+lzstring", "zlib+lzstring", "none+base64",
		"zstd", "lz4", "bzip2", "xz", "lzma", "brotli", "none+base64url", "none+base64url-nopad", "zstd+base64url", "none+base64url+brotli",
		"lzf", "lzf+base64", "none+base64+lzf"} {
		raw, err := Import([]byte(text), name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		v, box, err := decodeJSON(raw)
		if err != nil || box.String() != name {
			t.Errorf("%s: detectado %q (%v)", name, box, err)
			continue
		}
		if got := (container{outer: "none"}).encode(v); string(got) != text {
			t.Errorf("%s: %s", name, got)
		}
		doc, err := Decode("a.json", raw, &gamedb.DB{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := doc.SetGold(54321); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if raw, err = doc.Bytes(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		doc, err = Decode("a.json", raw, &gamedb.DB{})
		if err != nil || doc.Container() != name {
			t.Errorf("%s: após editar, %v", name, err)
			continue
		}
		if n, _ := doc.Gold(); n != 54321 {
			t.Errorf("%s: ouro %d após editar", name, n)
		}
	}
}

func wrapIn(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	box, err := parseContainer(name)
	if err != nil {
		t.Fatal(err)
	}
	return box.wrap(data)
}

// O jogo só relê o save se ele voltar com as mesmas camadas, na mesma ordem.
func TestContainerLayersSurviveEdits(t *testing.T) {
	read := func(src string) []byte {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, c := range []struct {
		file, box, engine, container string
		raw                          []byte
	}{
		{"a.json", "none+base64+gzip", "RPG Maker MV/MZ", "none+base64+gzip", []byte(`{"party":{"_gold":7}}`)},
		{"a.json", "gzip+zlib+base64+lzstring", "RPG Maker MV/MZ", "gzip+zlib+base64+lzstring", []byte(`{"party":{"_gold":7}}`)},
		{"a.rvdata2", "gzip", "RPG Maker VX Ace", "gzip + Ruby Marshal 4.8", read(fixtures + "sample.rvdata2")},
		{"a.lsd", "none+base64+zlib", "RPG Maker 2000/2003", "none+base64+zlib + LCF", read("testdata/Save01.lsd")},
		{"a.sav", "gzip", "Wolf RPG Editor", "gzip + XOR", read("../wolf/testdata/v60.sav")},
	} {
		t.Run(c.container, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), c.file)
			if err := os.WriteFile(path, wrapIn(t, c.box, c.raw), 0o644); err != nil {
				t.Fatal(err)
			}
			f := mustOpen(t, path)
			if f.Doc.Engine() != c.engine || f.Doc.Container() != c.container {
				t.Fatalf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
			}
			if out, err := f.Doc.Bytes(); err != nil || !bytes.Equal(out, wrapIn(t, c.box, c.raw)) {
				t.Errorf("sem edição, o arquivo mudou (%v)", err)
			}
			start, ok := f.Doc.Gold()
			if !ok {
				return // o Wolf RPG não localiza o ouro sem os nomes do jogo
			}
			mustEdit(t, f, func(d Document) error { return d.SetGold(54321) })
			if ok, err := f.Undo(); !ok || err != nil || gold(t, f) != start || f.Dirty() {
				t.Errorf("desfazer: ouro %d (%v)", gold(t, f), err)
			}
			if ok, err := f.Redo(); !ok || err != nil {
				t.Errorf("refazer: %v", err)
			}
			f = saveAndReopen(t, f)
			if gold(t, f) != 54321 || f.Doc.Container() != c.container {
				t.Errorf("reaberto com ouro %d em %q", gold(t, f), f.Doc.Container())
			}
		})
	}
}

// Um arquivo pequeno pode se expandir até esgotar a memória.
func TestContainerLimits(t *testing.T) {
	db := &gamedb.DB{}
	data := []byte(`{"gold":1}`)
	for depth := 1; depth <= maxLayers+1; depth++ {
		data = container{outer: "gzip"}.wrap(data)
		if _, err := Decode("a.json", data, db); (err == nil) != (depth <= maxLayers) {
			t.Errorf("%d camadas: %v", depth, err)
		}
	}
	if _, err := parseContainer("gzip+gzip+gzip+gzip+gzip"); err == nil {
		t.Error("importar com 5 camadas criaria um save que não reabre")
	}

	// 600 bytes de base64 e 450 de texto: cada camada cabe em 1000, a soma não.
	twice := wrapIn(t, "gzip+base64", bytes.Repeat([]byte("a"), 450))
	never := func([]byte, container) bool { return false }
	if err := unwrap(twice, 1200, never); err != errNotJSON {
		t.Errorf("dentro do limite: %v", err)
	}
	if err := unwrap(twice, 1000, never); err != errTooLarge {
		t.Errorf("o limite vale para o total: %v", err)
	}

	// Cada byte destes vira dezenas na memória depois de interpretado.
	list := append(bytes.Repeat([]byte("{},"), maxLayer/3), "{}]"...)
	for name, bomb := range map[string][]byte{
		"a.rvdata2": append([]byte{4, 8, '['}, make([]byte, maxLayer)...),
		"a.json":    append([]byte("["), list...),
		"a.rpgsave": append([]byte("["), list...),
	} {
		if _, err := Decode(name, wrapIn(t, "gzip+gzip", bomb), db); err != errTooLarge {
			t.Errorf("bomba em %s: %v", name, err)
		}
	}
}

func TestContainerDoesNotGuessBeyondTheExtension(t *testing.T) {
	db := &gamedb.DB{}
	raw := wrapIn(t, "gzip", []byte(`{"gold":1}`))
	_, err := Decode("a.rvdata2", raw, db)
	if err == nil || !strings.Contains(err.Error(), "cabeçalho 4.8") {
		t.Errorf("JSON não é save do VX Ace: %v", err)
	}
	if _, err := Decode("a.rvdata2", wrapIn(t, "gzip", []byte("\x04\x08[\x00")), db); err == nil || !strings.Contains(err.Error(), "Game_Party") {
		t.Errorf("o erro precisa ser o do formato que está dentro: %v", err)
	}
	if _, err := Import([]byte(`{"party":{"_gold":7}}`), "none+lzstring+gzip"); err == nil {
		t.Error("lzstring não guarda bytes; o save importado estaria corrompido")
	}
}

func TestExportImportRestoresTheOriginal(t *testing.T) {
	raw, _ := os.ReadFile(fixtures + "file2.rpgsave")
	out, err := Import(mustOpen(t, fixtures+"file2.rpgsave").Export(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, bytes.TrimSpace(raw)) {
		t.Error("export + import não devolveu o save original")
	}
	if _, err := Import(mustOpen(t, fixtures+"sample.rvdata2").Export(), ""); err == nil {
		t.Error("resumo de save Ruby não pode ser importado")
	}
	if _, err := Import([]byte(`{"party":{}}`), ""); err == nil {
		t.Error("sem compressão conhecida o jogo não leria o resultado; esperava erro")
	}
}

// bigDoc tem um estado de n bytes, que não ocupa memória por si.
type bigDoc struct {
	Document
	buf []byte
	n   int
}

func (d *bigDoc) snapshot() ([]byte, error) { return d.buf[:d.n], nil }

func TestUndoIsLimitedByMemory(t *testing.T) {
	sizes := func(states [][]byte) (out []int) {
		for _, state := range states {
			out = append(out, len(state))
		}
		return out
	}
	states := [][]byte{make([]byte, 100), make([]byte, 11), make([]byte, 12)}
	for _, c := range []struct {
		most int
		want []int
	}{{200, []int{100, 11, 12}}, {30, []int{11, 12}}, {10, []int{12}}} {
		if got := sizes(trimUndo(slices.Clone(states), c.most)); !slices.Equal(got, c.want) {
			t.Errorf("em %d bytes ficaram %v, esperava %v", c.most, got, c.want)
		}
	}
	var many [][]byte
	for i := range maxUndo + 5 {
		many = append(many, make([]byte, i))
	}
	if got := sizes(trimUndo(many, maxUndoBytes)); len(got) != maxUndo || got[0] != 5 || got[maxUndo-1] != maxUndo+4 {
		t.Errorf("ficaram %v", got)
	}

	// O mesmo limite, por Edit, com um save de 300 MB.
	const size = 300 << 20
	d := &bigDoc{buf: make([]byte, size+10), n: size}
	f := &File{Doc: d}
	for range 6 {
		if err := f.Edit(func(Document) error { d.n++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if got := sizes(f.undo); !slices.Equal(got, []int{size + 3, size + 4, size + 5}) {
		t.Errorf("depois de 6 edições de 300 MB ficaram %v", got)
	}
}

func TestUndoRedoAndFailedEdit(t *testing.T) {
	f := mustOpen(t, copyFixture(t, fixtures+"sample.rvdata2"))
	start := gold(t, f)
	mustEdit(t, f, func(d Document) error { return d.SetGold(1) })
	mustEdit(t, f, func(d Document) error { return d.SetGold(2) })
	f.Undo()
	if gold(t, f) != 1 || !f.Dirty() {
		t.Errorf("após desfazer: %d", gold(t, f))
	}
	f.Undo()
	if gold(t, f) != start || f.Dirty() || f.CanUndo() {
		t.Error("desfazer tudo deveria voltar ao arquivo original")
	}
	f.Redo()
	f.Redo()
	if gold(t, f) != 2 || f.CanRedo() {
		t.Errorf("após refazer: %d", gold(t, f))
	}
	err := f.Edit(func(d Document) error {
		d.SetGold(999)
		return d.SetActor("1", "inexistente", 1)
	})
	if err == nil || gold(t, f) != 2 {
		t.Error("edição que falha no meio não pode deixar metade aplicada")
	}
}

func TestBackupKeepsVersionBeforeTheSession(t *testing.T) {
	path := copyFixture(t, fixtures+"sample.rmmzsave")
	original, _ := os.ReadFile(path)
	f := mustOpen(t, path)
	for _, g := range []int{10, 20, 30} {
		mustEdit(t, f, func(d Document) error { return d.SetGold(g) })
		if err := f.Save(""); err != nil {
			t.Fatal(err)
		}
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil || !bytes.Equal(backup, original) {
		t.Error("o segundo salvamento sobrescreveu o backup do original")
	}
	// Nem temporários nem uma cópia por gravação.
	if left := fileNames(t, filepath.Dir(path)); !slices.Equal(left, []string{"sample.rmmzsave", "sample.rmmzsave.bak"}) {
		t.Errorf("ficaram na pasta: %v", left)
	}
}

func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestInventoryMergesGameDatabase(t *testing.T) {
	f := mustOpen(t, fixtures+"file2.rpgsave")
	if !f.DB.Loaded() {
		t.Fatal("tests/fixtures/data não foi encontrado")
	}
	inSave, all := f.Inventory(gamedb.Items, false), f.Inventory(gamedb.Items, true)
	if len(all) <= len(inSave) {
		t.Fatalf("catálogo não acrescentou itens: %d e %d", len(inSave), len(all))
	}
	seen := map[string]bool{}
	for _, it := range all {
		if seen[it.ID] {
			t.Errorf("item %s repetido", it.ID)
		}
		seen[it.ID] = true
	}
}

func TestRejectsFilesThatAreNotSaves(t *testing.T) {
	db := &gamedb.DB{}
	for name, data := range map[string]string{
		"vazio.rpgsave":  "",
		"lixo.rpgsave":   "isto não é um save",
		"global.rpgsave": `[null,{"title":"x"}]`,
		"config.rpgsave": `{"alwaysDash":true}`,
		"a.sav":          "texto",
		"a.txt":          "Era uma vez um texto comum, sem nenhum save dentro.",
		"palavra.txt":    "savegame_01",
		"a.dat":          "\x0b\x02\x80lixo\x03",
		"b.dat":          "\x5d\x00\x00\x80\x00\xff\xff\xff\xff\xff\xff\xff\xff\x00lixo",
		"a.rvdata2":      "\x04\x08[\x00",
		"a.lsd":          "\x0bLcfSaveData\x64\x7f",
	} {
		if _, err := Decode(name, []byte(data), db); err == nil {
			t.Errorf("%s deveria falhar", name)
		}
	}
}

func TestTreeEditsAnyValue(t *testing.T) {
	d, err := Decode("a.json", []byte(`{"party":{"_gold":1,"list":["a",2]}}`), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	tree := d.(Tree)
	if err := tree.SetNode([]string{"party", "list", "1"}, "5.5"); err != nil {
		t.Fatal(err)
	}
	if tree.SetNode([]string{"party", "list", "1"}, "abc") == nil || tree.SetNode([]string{"party", "nada"}, "1") == nil {
		t.Error("esperava erro")
	}
	nodes, _ := tree.Children([]string{"party", "list"})
	want := []Node{{Key: "0", Kind: "string", Value: "a"}, {Key: "1", Kind: "number", Value: "5.5"}}
	if !reflect.DeepEqual(nodes, want) {
		t.Errorf("got %+v", nodes)
	}
}

func aceSave(t *testing.T) *File {
	t.Helper()
	ivar := func(kv ...any) (out []marshal.Ivar) {
		for i := 0; i < len(kv); i += 2 {
			out = append(out, marshal.Ivar{Name: marshal.Symbol(kv[i].(string)), Value: kv[i+1]})
		}
		return out
	}
	ints := func(v ...int64) *marshal.Array {
		a := &marshal.Array{}
		for _, x := range v {
			a.Items = append(a.Items, x)
		}
		return a
	}
	// Nomes de variáveis como nos scripts padrão do VX Ace (Game_Actor,
	// Game_BattlerBase, Game_Party, Game_System).
	actor := &marshal.Object{Class: "Game_Actor", Ivars: ivar(
		"@hp", int64(100), "@mp", int64(20), "@tp", int64(0), "@param_plus", ints(0, 0, 0, 0, 0, 0, 0, 0),
		"@actor_id", int64(1), "@name", &marshal.String{Bytes: []byte("Eric"), Ivars: ivar("E", true)},
		"@class_id", int64(2), "@level", int64(1),
		"@exp", &marshal.Hash{Pairs: []marshal.Pair{{Key: int64(2), Value: int64(0)}}})}
	contents := &marshal.Hash{Pairs: []marshal.Pair{
		{Key: marshal.Symbol("system"), Value: &marshal.Object{Class: "Game_System", Ivars: ivar("@frames_on_save", int64(60*3661))}},
		{Key: marshal.Symbol("actors"), Value: &marshal.Object{Class: "Game_Actors", Ivars: ivar("@data", &marshal.Array{Items: []any{nil, actor}})}},
		{Key: marshal.Symbol("party"), Value: &marshal.Object{Class: "Game_Party", Ivars: ivar("@gold", int64(5), "@steps", int64(8), "@actors", ints(1), "@items", &marshal.Hash{})}},
	}}
	raw, err := marshal.WriteAll([]any{&marshal.Hash{}, contents})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Save01.rvdata2")
	os.WriteFile(path, raw, 0o644)
	return mustOpen(t, path)
}

func TestVXAceRealLayout(t *testing.T) {
	f := aceSave(t)
	if clock, steps := f.Doc.Progress(); clock != "01:01:01" || steps != 8 {
		t.Errorf("progresso %s %d", clock, steps)
	}
	mustEdit(t, f, func(d Document) error { return d.SetActor("1", "level", 10) })
	mustEdit(t, f, func(d Document) error { return d.SetActor("1", "atk_plus", 15) })
	f = saveAndReopen(t, f)
	a := f.Doc.Actors()[0]
	exp, _ := a.Stat("exp")
	atk, _ := a.Stat("atk_plus")
	if a.Name != "Eric" || !a.InParty || atk != 15 || exp != f.DB.ExpForLevel(2, 10) {
		t.Errorf("%+v", a)
	}
	if f.Edit(func(d Document) error { return d.SetActor("1", "maxhp", 9999) }) == nil {
		t.Error("o VX Ace não tem @maxhp: gravar não teria efeito, então precisa ser erro")
	}
}

func TestWolfHeuristics(t *testing.T) {
	raw, err := os.ReadFile("../wolf/testdata/v92.sav")
	if err != nil {
		t.Fatal(err)
	}
	db := &gamedb.DB{Wolf: gamedb.Wolf{Variable: []wolf.Type{
		{Name: "所持アイテム", Fields: []string{"所持数", "名前"}, Rows: []string{"", ""}},
		{Name: "パーティ", Fields: []string{"所持金"}, Rows: []string{""}},
	}, Fixed: []wolf.Type{{Name: "アイテム", Rows: []string{"Poção", "Espada velha"}}}}}
	doc, err := Decode("SaveData01.sav", raw, db)
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := doc.Gold(); !ok || g != 3 {
		t.Errorf("ouro %d %v", g, ok)
	}
	// O Wolf RPG não tem switches, e este jogo só dá nome à tabela de itens.
	if got, want := doc.Missing(), []Section{SectionSwitches, SectionWeapons, SectionArmors, SectionParty}; !reflect.DeepEqual(got, want) {
		t.Errorf("seções sem dados: %v, esperava %v", got, want)
	}
	want := []Item{{"0", "Poção", 500}, {"1", "Espada velha", -7}}
	if got := doc.Items(gamedb.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("itens %+v", got)
	}
	if err := doc.SetGold(777); err != nil {
		t.Fatal(err)
	}
	if err := doc.SetItem(gamedb.Items, "1", 9); err != nil {
		t.Fatal(err)
	}
	out, _ := doc.Bytes()
	doc, err = Decode("SaveData01.sav", out, db)
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := doc.Gold(); g != 777 || doc.Items(gamedb.Items)[1].Quantity != 9 {
		t.Error("edição não persistiu")
	}

	// Sem os nomes do jogo não há como saber onde está o ouro.
	blind, _ := Decode("SaveData01.sav", raw, &gamedb.DB{})
	if _, ok := blind.Gold(); ok || blind.SetGold(1) == nil {
		t.Error("sem CDataBase.project o ouro não pode ser localizado")
	}
}

// O autor do jogo escolhe os nomes dos campos, e a quantidade pode não ser
// reconhecida: os itens ainda aparecem, mas a edição é recusada.
func TestWolfInventoryWithoutQuantityField(t *testing.T) {
	raw, err := os.ReadFile("../wolf/testdata/v92.sav")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Decode("SaveData01.sav", raw, &gamedb.DB{Wolf: gamedb.Wolf{Variable: []wolf.Type{
		{Name: "アイテム", Fields: []string{"効果", "名前"}, Rows: []string{"Poção", "Éter"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{{"0", "Poção", 1}, {"1", "Éter", 1}}
	if got := doc.Items(gamedb.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("itens %+v", got)
	}
	if err := doc.SetItem(gamedb.Items, "0", 9); !errors.Is(err, ErrUnsupported) {
		t.Errorf("editar sem saber onde fica a quantidade: %v", err)
	}
	if err := doc.SetActor("-1", "hp", 9); err == nil {
		t.Error("personagem -1 não existe")
	}
}

func TestErrorsNameTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ruim.rpgsave")
	os.WriteFile(path, []byte("x"), 0o644)
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "ruim.rpgsave") {
		t.Errorf("got %v", err)
	}
}

func TestQuickActionsOnlyTouchTheParty(t *testing.T) {
	f := mustOpen(t, copyFixture(t, "testdata/Save01.lsd"))
	if err := f.Quick(MaxStats); err != nil {
		t.Fatal(err)
	}
	if err := f.Quick(LevelUp); err != nil {
		t.Fatal(err)
	}
	a := f.Doc.Actors()
	inAtk, _ := a[0].Stat("atk_plus")
	outAtk, _ := a[1].Stat("atk_plus")
	level, _ := a[0].Stat("level")
	hpBonus, _ := a[0].Stat("mhp_plus")
	if inAtk != 999 || outAtk != 0 || level != 17 || hpBonus != 0 {
		t.Errorf("%+v", a)
	}
	if f.Quick(Heal) == nil {
		t.Error("sem HP máximo conhecido, curar precisa avisar")
	}
}

func TestHealUsesClassCurve(t *testing.T) {
	src, _ := filepath.Abs(fixtures + "file2.rpgsave")
	f := mustOpen(t, src)
	if err := f.Quick(Heal); err != nil {
		t.Fatal(err)
	}
	a := f.Doc.Actors()[0]
	hp, _ := a.Stat("hp")
	full, _ := a.Stat("mhp")
	if hp != full || hp != 261 {
		t.Errorf("hp %d de %d, esperava 261", hp, full)
	}
}

// Exportar por cima do save trocaria o jogo salvo por um JSON que o jogo não lê.
func TestExportRefusesTheSaveItself(t *testing.T) {
	path := copyFixture(t, "../../tests/fixtures/file2.rpgsave")
	f := mustOpen(t, path)
	link := filepath.Join(t.TempDir(), "atalho.json")
	if err := os.Link(path, link); err != nil {
		t.Skip("sem links neste sistema:", err)
	}
	want, _ := os.ReadFile(path)
	for _, dst := range []string{path, link} {
		if f.ExportTo(dst) == nil {
			t.Errorf("exportou para %s", dst)
		}
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, want) {
		t.Error("o save foi trocado")
	}
	if err := f.ExportTo(path + ".json"); err != nil {
		t.Error(err)
	}
}

func TestQuickForOnlyTouchesTheChosenActor(t *testing.T) {
	f := mustOpen(t, copyFixture(t, "testdata/Save01.lsd"))
	other := f.Doc.Actors()[1].ID
	if err := f.QuickFor(MaxStats, other); err != nil {
		t.Fatal(err)
	}
	a := f.Doc.Actors()
	outAtk, _ := a[0].Stat("atk_plus")
	inAtk, _ := a[1].Stat("atk_plus")
	if outAtk != 5 || inAtk != 999 {
		t.Errorf("%+v", a)
	}
	if ok, err := f.Undo(); !ok || err != nil || f.CanUndo() {
		t.Errorf("a ação é uma edição só: %v %v", ok, err)
	}
	if !Applies(a[1], MaxStats) || Applies(a[1], Heal) {
		t.Error("sem máximo conhecido não há o que curar")
	}
}

// Base só existe quando o banco conhece a classe: senão o total seria inventado.
func TestStatBaseNeedsTheClassCurve(t *testing.T) {
	f := mustOpen(t, copyFixture(t, fixtures+"file2.rpgsave"))
	for _, s := range f.Doc.Actors()[0].Stats {
		if strings.HasSuffix(s.Key, "_plus") && s.Base != nil {
			t.Errorf("sem banco, %s não tem base", s.Key)
		}
	}
	src, _ := filepath.Abs(fixtures + "file2.rpgsave")
	a := mustOpen(t, src).Doc.Actors()[0]
	full, _ := a.Stat("mhp")
	for _, s := range a.Stats {
		if s.Key == "mhp_plus" && (s.Base == nil || *s.Base+s.Value != full) {
			t.Errorf("base de HP %v não fecha com o máximo %d", s.Base, full)
		}
	}
}

// O máximo do MV é calculado sem o equipamento, que pode ter levado o HP além.
func TestHealNeverLowersHP(t *testing.T) {
	src, _ := filepath.Abs(fixtures + "file2.rpgsave")
	f := mustOpen(t, src)
	a := f.Doc.Actors()[0]
	full, _ := a.Stat("mhp")
	if err := f.Edit(func(d Document) error {
		return errors.Join(d.SetActor(a.ID, "hp", full+50), d.SetActor(a.ID, "mp", 0))
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.QuickFor(Heal, a.ID); err != nil {
		t.Fatal(err)
	}
	healed := f.Doc.Actors()[0]
	hp, _ := healed.Stat("hp")
	mp, _ := healed.Stat("mp")
	most, _ := healed.Stat("mmp")
	if hp != full+50 || mp != most {
		t.Errorf("HP %d, esperava %d; MP %d, esperava %d", hp, full+50, mp, most)
	}
}

// Um número como 007 não é JSON: gravado assim, o jogo não abriria o save.
func TestTypedNumbersStayReadableByTheGame(t *testing.T) {
	for _, text := range []string{"007", "-01", "1."} {
		f := mustOpen(t, copyFixture(t, fixtures+"file2.rpgsave"))
		if err := f.Edit(func(d Document) error { return d.SetVariable(4, text) }); err != nil {
			t.Fatal(err)
		}
		if err := f.Doc.(Tree).SetNode([]string{"party", "_gold"}, text); err == nil {
			t.Errorf("a árvore aceitou %q como número", text)
		}
		if out := f.Export(); !json.Valid(out) {
			t.Errorf("%q deixou o save ilegível", text)
		}
	}
}

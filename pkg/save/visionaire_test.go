package save

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/visionaire"
)

// Saves sintéticos montados por pkg/visionaire/visionaire_test.go. O segundo tem o
// float32 que só o Visionaire 5 grava.
const (
	vis4Sample = "testdata/visionaire/savegame01.dat"
	vis5Sample = "testdata/visionaire/savegame02.dat"
)

func TestVisionaireShowsConditionsAndValues(t *testing.T) {
	f := mustOpen(t, vis4Sample)
	if f.Doc.Engine() != "Visionaire Studio" || f.Doc.Container() != "VIS3" {
		t.Errorf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
	}
	for _, c := range []struct {
		sample, group, name, kind, value string
		readOnly                         bool
	}{
		{vis4Sample, "condições", "1001_porta_aberta", "bool", "false", false},
		// Com o mesmo nome, a edição de uma condição cairia na outra.
		{vis4Sample, "condições", "tem_chave", "bool", "true", false},
		{vis4Sample, "condições", "tem_chave (2)", "bool", "false", false},
		{vis4Sample, "condições", "tem_chave (2) (2)", "bool", "true", false},
		{vis4Sample, "condições", "falou com João", "bool", "true", false},
		{vis4Sample, "valores", "moedas", "number", "150", false},
		{vis4Sample, "valores", "GameVersion", "number", "-1", false},
		{vis4Sample, "valores", "volume (2)", "number", "98", false},
		{vis4Sample, "textos dos valores", "GameVersion", "string", "1.0.0", true},
		{vis4Sample, "textos dos valores", "herói", "string", "Zé", true},
		{vis5Sample, "valores", "escala", "number", "2", false},
		{vis5Sample, "decimais dos valores", "escala", "number", "2.5", true},
		{vis5Sample, "decimais dos valores", "moedas", "number", "-1.0", true},
	} {
		n := nodeAt(t, mustOpen(t, c.sample), c.group, c.name)
		if n.Kind != c.kind || n.Value != c.value || n.ReadOnly != c.readOnly {
			t.Errorf("%s/%s: %+v", c.group, c.name, n)
		}
	}
	tree := f.Doc.(Tree)
	if texts, _ := tree.Children([]string{"textos dos valores"}); len(texts) != 2 {
		t.Errorf("os textos vazios só atrapalham: %+v", texts)
	}
	if groups, _ := tree.Children(nil); len(groups) != 3 {
		t.Errorf("sem o campo 0x325 não há decimais: %+v", groups)
	}
	for _, sample := range []string{vis4Sample, vis5Sample} {
		tree := mustOpen(t, sample).Doc.(Tree)
		groups, _ := tree.Children(nil)
		for _, g := range groups {
			if nodes, err := tree.Children([]string{g.Key}); err != nil || len(nodes) != g.Children {
				t.Errorf("%s: %s anuncia %d filhos e tem %d (%v)", sample, g.Key, g.Children, len(nodes), err)
			}
		}
	}
	// A janela mostraria um float32 sem casas decimais como um inteiro.
	if n := nodeAt(t, mustOpen(t, vis5Sample), "decimais dos valores", "volume"); n.Value != "41.0" || n.Type != "float32" {
		t.Errorf("%+v", n)
	}
	if err := tree.SetNode([]string{"decimais dos valores", "moedas"}, "1"); err == nil || !strings.Contains(err.Error(), "não existe") {
		t.Errorf("um grupo que o save não tem: %v", err)
	}
	for _, path := range [][]string{{"nada"}, {"decimais dos valores"}, {"valores", "moedas"}, {"valores", "moedas", "x"}} {
		if _, err := tree.Children(path); err == nil {
			t.Errorf("%v tem filhos", path)
		}
	}
}

// O resto do arquivo é do jogo, inclusive um índice cifrado com as posições.
func TestVisionaireEditChangesOnlyItsBytes(t *testing.T) {
	for _, sample := range []string{vis4Sample, vis5Sample} {
		raw := readSample(t, sample)
		for _, c := range []struct {
			group, name, value string
			after              string // o que vem antes do valor no arquivo
			from, to           []byte
		}{
			{"condições", "falou com João", "false", "João\x00", []byte{1}, []byte{0}},
			{"condições", "1001_porta_aberta", "true", "aberta\x00", []byte{0}, []byte{1}},
			{"valores", "moedas", "16909060", "moedas\x00", []byte{150, 0, 0, 0}, []byte{4, 3, 2, 1}},
			{"valores", "moedas", " -2147483648 ", "moedas\x00", []byte{150, 0, 0, 0}, []byte{0, 0, 0, 0x80}},
		} {
			f := mustOpen(t, copyFixture(t, sample))
			mustSetNode(t, f, c.value, c.group, c.name)
			at := bytes.Index(raw, []byte(c.after)) + len(c.after) + 12 // id, ordem e pai
			if !bytes.HasPrefix(raw[at:], c.from) {
				t.Fatalf("%s: o teste procura no lugar errado", c.name)
			}
			want := slices.Concat(raw[:at], c.to, raw[at+len(c.to):])
			if got := bytesOf(t, saveAndReopen(t, f)); got != string(want) {
				t.Errorf("%s = %s mudou outros bytes", c.name, c.value)
			}
			if f.Undo(); bytesOf(t, f) != string(raw) {
				t.Errorf("%s: desfazer não voltou ao original", c.name)
			}
			if f.Redo(); bytesOf(t, f) != string(want) {
				t.Errorf("%s: refazer não voltou à edição", c.name)
			}
		}
	}
}

func TestVisionaireCountsTextsAgainAfterUndo(t *testing.T) {
	f := mustOpen(t, copyFixture(t, vis4Sample))
	mustSetNode(t, f, "7", "valores", "moedas")
	for i, travel := range []func() (bool, error){f.Undo, f.Redo} {
		if ok, err := travel(); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if n := nodeAt(t, f, "textos dos valores"); n.Children != 2 {
			t.Errorf("passo %d: %d textos, esperava 2", i, n.Children)
		}
	}
}

func TestVisionaireShowsDecimalsAsTheGameStoresThem(t *testing.T) {
	raw := readSample(t, vis5Sample)
	at := bytes.Index(raw, []byte{0, 0, 0x20, 0x40}) // 2.5
	for want, v := range map[string]float32{"0.1": 0.1, "1e+06": 1e6, "3.0": 3, "NaN": float32(math.NaN()), "-Inf": float32(math.Inf(-1))} {
		data := slices.Clone(raw)
		binary.LittleEndian.PutUint32(data[at:], math.Float32bits(v))
		d, err := Decode("a.dat", data, &gamedb.DB{})
		if err != nil {
			t.Fatal(err)
		}
		if n := nodeAt(t, &File{Doc: d}, "decimais dos valores", "escala"); n.Value != want {
			t.Errorf("%v aparece como %q, esperava %q", v, n.Value, want)
		}
	}
}

func TestVisionaireRefusesWhatCannotBeEdited(t *testing.T) {
	f := mustOpen(t, copyFixture(t, vis5Sample))
	for _, c := range [][]string{
		{"1", "condições", "tem_chave"}, {"", "condições", "tem_chave"}, {"sim", "condições", "tem_chave"},
		{"2147483648", "valores", "moedas"}, {"-2147483649", "valores", "moedas"}, {"1.5", "valores", "moedas"},
		{"1e3", "valores", "moedas"}, {"", "valores", "moedas"}, {"abc", "valores", "moedas"},
		{"2.0", "textos dos valores", "GameVersion"}, {"5.0.0", "textos dos valores", "GameVersion"}, {"3", "decimais dos valores", "escala"},
		{"1", "valores", "nada"}, {"true", "condições", "nada"}, {"1", "nada", "moedas"}, {"x", "textos dos valores", "moedas"},
		{"1"}, {"1", "valores"}, {"1", "valores", "moedas", "x"},
	} {
		check := f.Doc.(Tree).CheckNode(c[1:], c[0])
		if set := setNode(f, c[0], c[1:]...); set == nil || check == nil || set.Error() != check.Error() {
			t.Errorf("%v: SetNode deu %v, e CheckNode, %v", c, set, check)
		}
	}
	if err := f.Doc.(Tree).CheckNode([]string{"valores", "moedas"}, "7"); err != nil || f.Dirty() ||
		bytesOf(t, f) != string(readSample(t, vis5Sample)) {
		t.Errorf("uma conferência ou uma edição recusada mudou o save (%v)", err)
	}
}

func TestVisionaireIsFoundByItsContent(t *testing.T) {
	raw := readSample(t, vis4Sample)
	for _, name := range []string{"savegame01.dat", "a.sav", "a", "a.json", "a.rvdata2"} {
		if d, err := Decode(name, raw, &gamedb.DB{}); err != nil || d.Engine() != "Visionaire Studio" {
			t.Errorf("%s: %v %v", name, d, err)
		}
	}
	d, err := Decode("a.dat", wrapIn(t, "gzip", raw), &gamedb.DB{})
	if err != nil || d.Container() != "gzip + VIS3" {
		t.Fatalf("%v %v", d, err)
	}
	if err := d.(Tree).SetNode([]string{"valores", "moedas"}, "7"); err != nil {
		t.Fatal(err)
	}
	out, _ := d.Bytes()
	if d, err = Decode("a.dat", out, &gamedb.DB{}); err != nil {
		t.Fatal(err)
	}
	if d.Container() != "gzip + VIS3" {
		t.Errorf("o save editado saiu sem a compressão: %q", d.Container())
	}
	if n := nodeAt(t, &File{Doc: d}, "valores", "moedas"); n.Value != "7" {
		t.Errorf("%+v", n)
	}
}

func TestVisionaireErrorsAreItsOwnAndOnlyItsOwn(t *testing.T) {
	encrypted := readSample(t, vis4Sample)
	for i := 0x2E; i < len(encrypted); i++ {
		encrypted[i] ^= 0x59
	}
	for _, data := range [][]byte{encrypted, wrapIn(t, "gzip", encrypted)} {
		if _, err := Decode("savegame01.dat", data, &gamedb.DB{}); !errors.Is(err, visionaire.ErrEncrypted) {
			t.Errorf("save cifrado: %v", err)
		}
	}
	// Um texto que começa com as mesmas letras não é um VIS3.
	for _, data := range []string{"VIS3", "VIS3 é o nome do jogo", "VIS30000", "VIS5\x00\x00\x00\x02", "xVIS3\x00\x00\x00\x02"} {
		if _, err := Decode("a.dat", []byte(data), &gamedb.DB{}); err != errNotJSON {
			t.Errorf("%q: %v", data, err)
		}
	}
	pack := zipOf(t, archived{"save.json", `{"gold":1}`}, archived{"savegame01.dat", string(encrypted)})
	if d, err := Decode("a.zip", pack, &gamedb.DB{}); err != nil || d.Engine() != "JSON genérico" {
		t.Errorf("um save cifrado ao lado impediu de abrir o JSON: %v", err)
	}
}

func TestVisionaireExportShowsEveryRepeatedName(t *testing.T) {
	out := string(mustOpen(t, vis5Sample).Export())
	for _, want := range []string{`"tem_chave (2) (2)": true`, `"moedas": 150`, `"GameVersion": "5.0.0"`, `"escala": 2.5`} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %s em %s", want, out)
		}
	}
}

// Achar um nome livre comparando com todos os outros levaria minutos num arquivo que,
// comprimido, tem poucos KB.
func TestVisionaireManyRepeatedNamesStayCheap(t *testing.T) {
	raw := readSample(t, vis4Sample)
	mark := []byte("\xB5\x4A\x05\x06")
	start := bytes.Index(raw, append(slices.Clone(mark), 7, 0, 0, 0))
	end := start + 4 + bytes.Index(raw[start+4:], mark)
	record := func(name string) []byte {
		out := binary.LittleEndian.AppendUint32(nil, uint32(len(name)+1))
		return append(append(append(out, name...), 0), make([]byte, 13)...)
	}
	const n = 300_000
	table := binary.LittleEndian.AppendUint32(slices.Clone(mark), 2*n)
	for i := range n {
		table = append(table, record("x ("+strconv.Itoa(i+2)+")")...)
	}
	table = append(table, bytes.Repeat(record("x"), n)...)
	data := slices.Concat(raw[:start], table, raw[end:])
	size := binary.LittleEndian.Uint32(raw[0x36:]) + uint32(len(data)-len(raw))
	binary.LittleEndian.PutUint32(data[0x36:], size)
	binary.LittleEndian.PutUint32(data[0x3A:], size)

	path := filepath.Join(t.TempDir(), "savegame01.dat")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	f := mustOpen(t, path)
	nodes, _ := f.Doc.(Tree).Children([]string{"condições"})
	names := map[string]bool{}
	for _, c := range nodes {
		names[c.Key] = true
	}
	if len(names) != 2*n {
		t.Errorf("%d nomes diferentes, esperava %d", len(names), 2*n)
	}
	mustSetNode(t, f, "true", "condições", nodes[2*n-1].Key)
	if spent := time.Since(begin); spent > 10*time.Second {
		t.Errorf("levou %v", spent)
	}
}

func FuzzVisionaire(f *testing.F) {
	for _, sample := range []string{vis4Sample, vis5Sample} {
		f.Add(readSample(f, sample))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := openVisionaire(data, container{outer: "none"})
		if err != nil {
			return
		}
		if out, err := d.Bytes(); err != nil || !bytes.Equal(out, data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		(&File{Doc: d}).Export()
		tree := d.(Tree)
		for _, leaf := range nrbfLeaves(t, tree, nil) {
			value := map[string]string{"bool": "true", "number": "100813493", "string": "x"}[leaf.Kind]
			if err := tree.SetNode(leaf.path, value); (err == nil) == leaf.ReadOnly {
				t.Fatalf("%v: %v", leaf.path, err)
			}
		}
		out, _ := d.Bytes()
		if _, err := openVisionaire(out, container{outer: "none"}); err != nil {
			t.Fatalf("o arquivo editado não abre: %v", err)
		}
	})
}

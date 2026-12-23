package save

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Gerado por testdata/nrbf/Program.cs com o .NET 8.
const nrbfSample = "testdata/nrbf/save.bin"

func setNode(t *testing.T, f *File, value string, path ...string) {
	t.Helper()
	if err := f.Edit(func(d Document) error { return d.(Tree).SetNode(path, value) }); err != nil {
		t.Fatalf("%v: %v", path, err)
	}
}

func TestNRBFShowsEveryKindOfValue(t *testing.T) {
	f := mustOpen(t, nrbfSample)
	if f.Doc.Engine() != "Unity/.NET (BinaryFormatter)" || f.Doc.Container() != "NRBF" {
		t.Errorf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
	}
	for _, c := range []struct{ path, kind, value string }{
		{"Gold", "number", "1500"}, // <Gold>k__BackingField
		{"Alive", "bool", "true"},
		{"Level", "number", "12"},
		{"Karma", "number", "-5"},
		{"Small", "number", "-300"},
		{"Port", "number", "65000"},
		{"Seed", "number", "4000000000"},
		{"Score", "number", "9007199254740993"},
		{"Mask", "number", "18446744073709551615"},
		{"Speed", "number", "0.1"},
		{"Ratio", "number", "2.5"},
		{"Price", "number", "19.90"},
		{"Rank", "string", "Ç"},
		{"Code", "string", "aé😀"},
		{"SavedAt", "string", "2024-12-31T23:59:58.1234567Z"},
		{"PlayTime", "string", "1.02:03:04"},
		{"Difficulty", "number", "2"},
		{"Nothing", "null", "null"},
		{"Player/Entity+Name", "string", "Ana"}, // campo da classe base
		{"Player/Position/Y", "number", "-2"},
		{"Player/Rival/Rival", "string", "→ Player"}, // ciclo
		{"Scores/2", "number", "30"},
		{"Party/1", "null", "null"},
		{"Party/3", "string", "Rui"},
		{"Slots/299/Id", "string", "key"}, // depois de 299 nulos em um registro só
		{"Mixed/3", "number", "1.5"},
		{"Map/1,2", "number", "6"},
		{"Jagged/1/0", "number", "2"},
		{"Unlocked/1", "number", "5"},
		{"Bag/0", "string", "→ Player.Weapon"}, // o mesmo objeto nos dois lugares
		{"Bag/1/Id", "string", "potion"},
		{"Flags/intro", "number", "1"},
		{"Chests/40/Count", "number", "3"},
	} {
		n := nodeAt(t, f, strings.Split(c.path, "/")...)
		if n.Kind != c.kind || n.Value != c.value {
			t.Errorf("%s: %s %q, esperava %s %q", c.path, n.Kind, n.Value, c.kind, c.value)
		}
	}
	// O List guarda um vetor maior que ele, com sobras que o jogo ignora.
	if n := nodeAt(t, f, "Unlocked"); n.Kind != "array" || n.Children != 3 {
		t.Errorf("lista: %+v", n)
	}
	if n := nodeAt(t, f, "Empty"); n.Kind != "object" || n.Children != 0 {
		t.Errorf("dicionário vazio: %+v", n)
	}
}

func TestNRBFEditsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save") // é comum o save não ter extensão
	raw, err := os.ReadFile(nrbfSample)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	long := strings.Repeat("ação ", 100) // o prefixo de tamanho passa a ter 2 bytes
	edits := map[string]string{
		"Gold": "999999", "Title": long, "Price": "0.5", "Rank": "S", "Code": "wxyz", "SavedAt": "2025-01-02T03:04:05Z",
		"PlayTime": "-00:00:01.5000000", "Difficulty": "0", "Player/Weapon/Count": "7", "Mixed/0": "8", "Flags/boss": "1",
	}
	for p, v := range edits {
		setNode(t, f, v, strings.Split(p, "/")...)
	}
	f = saveAndReopen(t, f)
	for p, v := range edits {
		if n := nodeAt(t, f, strings.Split(p, "/")...); n.Value != v {
			t.Errorf("%s: %q, esperava %q", p, n.Value, v)
		}
	}
}

type leafNode struct {
	path []string
	Node
}

func nrbfLeaves(t testing.TB, d Tree, path []string) (out []leafNode) {
	nodes, err := d.Children(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		at := append(slices.Clone(path), n.Key)
		if n.Kind == "object" || n.Kind == "array" {
			out = append(out, nrbfLeaves(t, d, at)...)
		} else {
			out = append(out, leafNode{at, n})
		}
	}
	return out
}

// O .NET grava uma vez só o texto que se repete, e os campos numéricos são
// vizinhos sem separação: trocar um valor não pode mudar nenhum outro.
func TestNRBFEditChangesOnlyThatValue(t *testing.T) {
	f := mustOpen(t, nrbfSample)
	start := nrbfLeaves(t, f.Doc.(Tree), nil)
	raw, _ := f.Doc.Bytes()
	for i, leaf := range start {
		if leaf.ReadOnly {
			continue
		}
		var value string
		for _, v := range []string{"2", "3", "true", "false", "wxyz", "2001-02-03T04:05:06Z", "05:06:07", "novo texto"} {
			if v != leaf.Value && f.Edit(func(d Document) error { return d.(Tree).SetNode(leaf.path, v) }) == nil {
				value = v
				break
			}
		}
		want := slices.Clone(start)
		want[i].Value = value
		if got := nrbfLeaves(t, f.Doc.(Tree), nil); value == "" || !reflect.DeepEqual(got, want) {
			t.Errorf("trocar %v por %q mudou outros valores", leaf.path, value)
		}
		f.Undo()
		if out, _ := f.Doc.Bytes(); !bytes.Equal(out, raw) {
			t.Fatalf("desfazer %v não restaurou o arquivo", leaf.path)
		}
	}
}

func TestNRBFRefusesWrongType(t *testing.T) {
	f := mustOpen(t, nrbfSample)
	raw, _ := f.Doc.Bytes()
	for _, c := range [][2]string{
		{"Gold", "2147483648"}, {"Gold", "1.5"}, {"Gold", "abc"}, {"Level", "256"}, {"Level", "-1"}, {"Karma", "128"},
		{"Small", "32768"}, {"Port", "65536"}, {"Seed", "4294967296"}, {"Score", "9223372036854775808"},
		{"Mask", "18446744073709551616"}, {"Speed", "1e39"}, {"Speed", "NaN"}, {"Ratio", "1e400"},
		{"Price", "79228162514264337593543950336"}, {"Price", "1e5"}, {"Alive", "talvez"}, {"Rank", "AB"}, {"Rank", "😀"},
		{"Code", "abc"}, {"SavedAt", "ontem"}, {"SavedAt", "0000-01-01T00:00:00Z"}, {"PlayTime", "25:00:00"},
		{"PlayTime", "10675200.00:00:00"}, {"Nothing", "x"}, {"Bag/0", "x"}, {"Player", "x"}, {"Player/Rival/Rival", "x"},
		{"Difficulty", "x"}, {"Nada", "1"}, {"Scores/3", "1"}, {"Scores/01", "1"}, {"Scores/-1", "1"},
	} {
		if err := f.Edit(func(d Document) error { return d.(Tree).SetNode(strings.Split(c[0], "/"), c[1]) }); err == nil {
			t.Errorf("%s aceitou %q", c[0], c[1])
		}
	}
	if out, _ := f.Doc.Bytes(); !bytes.Equal(out, raw) {
		t.Error("uma edição recusada mudou o arquivo")
	}
}

func TestNRBFInsideCompression(t *testing.T) {
	raw, err := os.ReadFile(nrbfSample)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.dat", "a.sav", "a.rpgsave", "a"} {
		if _, err := Decode(name, raw, &gamedb.DB{}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	path := filepath.Join(t.TempDir(), "a.dat")
	if err := os.WriteFile(path, wrapIn(t, "gzip", raw), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	setNode(t, f, "7", "Gold")
	f = saveAndReopen(t, f)
	if n := nodeAt(t, f, "Gold"); n.Value != "7" || f.Doc.Container() != "gzip + NRBF" {
		t.Errorf("reaberto com %q em %q", n.Value, f.Doc.Container())
	}
}

func TestNRBFTruncated(t *testing.T) {
	raw, err := os.ReadFile(nrbfSample)
	if err != nil {
		t.Fatal(err)
	}
	for n := range raw {
		if _, err := Decode("a.bin", raw[:n], &gamedb.DB{}); err == nil {
			t.Fatalf("abriu com %d dos %d bytes", n, len(raw))
		}
	}
}

func FuzzNRBF(f *testing.F) {
	raw, err := os.ReadFile(nrbfSample)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Add(raw[:len(raw)/2])
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := openNRBF(data, container{outer: "none"})
		if err != nil {
			return
		}
		if out, err := d.Bytes(); err != nil || !bytes.Equal(out, data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		leaves := nrbfLeaves(t, d.(Tree), nil)
		(&File{Doc: d}).Export()
		edited := 0
		for _, leaf := range leaves {
			if leaf.ReadOnly || edited == 8 {
				continue
			}
			edited++
			for _, v := range []string{"1", "wxyz"} {
				if d.(Tree).SetNode(leaf.path, v) != nil {
					continue
				}
				out, _ := d.Bytes()
				if _, err := openNRBF(out, container{outer: "none"}); err != nil {
					t.Fatalf("trocar %v deixou o arquivo ilegível: %v", leaf.path, err)
				}
			}
		}
	})
}

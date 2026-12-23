package save

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/gvas"
)

// Gerados pelo uesave 0.7.1 a partir dos .json ao lado:
//
//	uesave from-json -i ue4.json -o ue4.sav
const (
	ue4Sample = "testdata/gvas/ue4.sav"
	ue5Sample = "testdata/gvas/ue5.sav"
)

func readSample(t testing.TB, path string) []byte {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestGVASShowsEveryKindOfValue(t *testing.T) {
	common := [][3]string{
		{"Gold", "number", "1500"},
		{"Karma", "number", "-5"},
		{"Small", "number", "-300"},
		{"Score", "number", "-9007199254740993"},
		{"Port", "number", "65000"},
		{"Seed", "number", "4000000000"},
		{"Mask", "number", "18446744073709551615"},
		{"Speed", "number", "0.1"},
		{"Ratio", "number", "2.5"},
		{"Alive", "bool", "true"},
		{"Hard", "bool", "false"},
		{"Level", "number", "12"},
		{"Class", "string", "EClass::Mage"},
		{"Rank", "string", "ERank::Gold"},
		{"Title", "string", "Heroína 勇者"}, // UTF-16
		{"Empty", "string", ""},
		{"MapName", "string", "Vila_01"},
		{"Weapon", "string", "/Game/Itens/Espada.Espada_C"},
		{"Nick", "string", "Aninha"},
		{"Motto", "string", "Avante"},
		{"NoText", "null", "null"},
		{"Position/Z", "number", "300.25"},
		{"Facing/Yaw", "number", "90"},
		{"Spawn/Rotation/W", "number", "1"},
		{"SavedAt", "string", "2024-12-31T19:59:58.1234567"},
		{"PlayTime", "string", "1.02:03:04.1230000"},
		{"Id", "string", "0A1B2C3D-4E5F-6071-8293-A4B5C6D7E8F9"},
		{"Tint/G", "number", "0.5"},
		{"Cell/X", "number", "-4"},
		{"Bounds/IsValid", "bool", "true"},
		{"Tags/1", "string", "Classe.Mago"},
		{"Slots", "number", "10"},
		{"Slots[2]", "number", "30"}, // vetor estático
		{"Bag/1/Stats/Note", "string", "nota Chave"},
		{"Scores/2", "number", "30"},
		{"Party/1", "string", "Zé"},
		{"Fog/2", "number", "255"},
		{"Switches/0", "bool", "true"},
		{"Path/1/Y", "number", "5"},
		{"Flags/intro", "bool", "true"},
		{"Chests/40/Coins", "number", "70"},
		{"Seasons/0A1B2C3D-4E5F-6071-8293-A4B5C6D7E8F9/Xp", "number", "900"},
		{"Unlocked/1", "string", "Machado"},
	}
	for _, c := range []struct {
		file, engine string
		values       [][3]string
	}{
		{ue4Sample, "Unreal Engine 4.27", [][3]string{
			{"Skin/AssetPathName", "string", "/Game/Trajes/Azul.Azul"},
			{"Marked", "number", "8"}, // propriedade com GUID
		}},
		{ue5Sample, "Unreal Engine 5.4", [][3]string{
			{"Skin/AssetName", "string", "Azul"},
			{"Grid/1,3", "string", "b"},
			{"Ranks/1", "string", "ERank::Silver"},
			{"Native", "string", "(7 bytes)"},
		}},
	} {
		f := mustOpen(t, c.file)
		if f.Doc.Engine() != c.engine || f.Doc.Container() != "GVAS" {
			t.Errorf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
		}
		for _, v := range slices.Concat(common, c.values) {
			if n := nodeAt(t, f, strings.Split(v[0], "/")...); n.Kind != v[1] || n.Value != v[2] {
				t.Errorf("%s: %s: %s %q, esperava %s %q", c.engine, v[0], n.Kind, n.Value, v[1], v[2])
			}
		}
		if n := nodeAt(t, f, "Gold"); n.Type != "IntProperty" {
			t.Errorf("tipo %q", n.Type)
		}
	}
}

func TestGVASEditsPersist(t *testing.T) {
	edits := map[string]string{
		"Gold": "999999", "Karma": "127", "Mask": "0", "Speed": "2.75", "Ratio": "-1.5", "Alive": "false", "Hard": "true",
		"Level": "255", "Rank": "ERank::Silver", "PlayerName": strings.Repeat("ação ", 100), "Title": "x", "Empty": "cheio",
		"Weapon": "/Game/Itens/Arco.Arco_C", "Nick": "Zé", "Motto": "Recuar", "Position/Z": "-0.5", "SavedAt": "2025-01-02T03:04:05",
		"PlayTime": "00:00:01", "Id": "00000000-0000-0000-0000-000000000001", "Bounds/IsValid": "false", "Tags/0": "Estado.Morto",
		"Slots[1]": "21", "Bag/0/Stats/Note": "uma nota bem mais longa", "Scores/0": "-1", "Party/2": "Mariana", "Fog/0": "9",
		"Switches/1": "true", "Path/0/X": "8", "Flags/chefe": "true", "Chests/41/Coins": "6", "Unlocked/0": "Lança",
	}
	for _, sample := range []string{ue4Sample, ue5Sample} {
		f := mustOpen(t, copyFixture(t, sample))
		for p, v := range edits {
			mustSetNode(t, f, v, strings.Split(p, "/")...)
		}
		f = saveAndReopen(t, f)
		for p, v := range edits {
			if n := nodeAt(t, f, strings.Split(p, "/")...); n.Value != v {
				t.Errorf("%s: %s: %q, esperava %q", sample, p, n.Value, v)
			}
		}
	}
}

func TestGVASIntegerEditChangesOnlyItsBytes(t *testing.T) {
	for _, sample := range []string{ue4Sample, ue5Sample} {
		raw := readSample(t, sample)
		f := mustOpen(t, sample)
		mustSetNode(t, f, "16909060", "Gold") // 0x01020304
		out, _ := f.Doc.Bytes()
		at := bytes.Index(raw, []byte{0xDC, 5, 0, 0}) // 1500
		want := slices.Concat(raw[:at], []byte{4, 3, 2, 1}, raw[at+4:])
		if !bytes.Equal(out, want) {
			t.Errorf("%s: a edição mudou outros bytes", sample)
		}
	}
}

func TestGVASEditChangesOnlyThatValue(t *testing.T) {
	for _, sample := range []string{ue4Sample, ue5Sample} {
		f := mustOpen(t, sample)
		raw := readSample(t, sample)
		start := nrbfLeaves(t, f.Doc.(Tree), nil)
		for i, leaf := range start {
			if leaf.ReadOnly {
				continue
			}
			var value string
			for _, v := range []string{"2", "3", "true", "false", "2001-02-03T04:05:06", "05:06:07", "00000000-0000-0000-0000-00000000000A"} {
				if v != leaf.Value && setNode(f, v, leaf.path...) == nil {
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
}

func TestGVASUnknownPropertyIsKept(t *testing.T) {
	for _, sample := range []string{ue4Sample, ue5Sample} {
		// Um tipo que nenhuma versão tem, com o conteúdo do ouro.
		raw := bytes.Replace(readSample(t, sample), []byte("Gold\x00\x0C\x00\x00\x00Int"), []byte("Gold\x00\x0C\x00\x00\x00Foo"), 1)
		path := filepath.Join(t.TempDir(), "a.sav")
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		f := mustOpen(t, path)
		if n := nodeAt(t, f, "Gold"); !n.ReadOnly || n.Type != "FooProperty" || n.Value != "(4 bytes)" {
			t.Errorf("%+v", n)
		}
		if setNode(f, "1", "Gold") == nil {
			t.Error("um valor de tipo desconhecido foi alterado")
		}
		mustSetNode(t, f, "Beatriz", "PlayerName")
		f = saveAndReopen(t, f)
		out, _ := f.Doc.Bytes()
		if !bytes.Contains(out, []byte{0xDC, 5, 0, 0}) || nodeAt(t, f, "PlayerName").Value != "Beatriz" {
			t.Error("a propriedade desconhecida se perdeu")
		}
	}
}

func TestGVASRefusesWrongType(t *testing.T) {
	for _, sample := range []string{ue4Sample, ue5Sample} {
		f := mustOpen(t, sample)
		for _, c := range [][2]string{
			{"Gold", "2147483648"}, {"Gold", "1.5"}, {"Gold", "abc"}, {"Gold", ""}, {"Karma", "128"}, {"Small", "-32769"},
			{"Port", "65536"}, {"Port", "-1"}, {"Seed", "4294967296"}, {"Score", "9223372036854775808"}, {"Mask", "18446744073709551616"},
			{"Level", "256"}, {"Speed", "1e39"}, {"Speed", "NaN"}, {"Ratio", "1e400"}, {"Alive", "talvez"}, {"SavedAt", "ontem"},
			{"PlayTime", "25:00:00"}, {"Id", "123"}, {"NoText", "x"}, {"PlayerName", "a\x00b"}, {"PlayerName", "\xFF"},
			{"MapName", strings.Repeat("a", 1024)}, {"Position", "1"}, {"Bag", "1"}, {"Scores/3", "1"}, {"Scores/01", "1"},
			{"Unlocked/0", "Machado"}, {"OnChanged", "x"}, {"Nada", "1"},
		} {
			if setNode(f, c[1], strings.Split(c[0], "/")...) == nil {
				t.Errorf("%s aceitou %q", c[0], c[1])
			}
		}
		if out, _ := f.Doc.Bytes(); !bytes.Equal(out, readSample(t, sample)) {
			t.Error("uma edição recusada mudou o arquivo")
		}
	}
}

func TestGVASInsideCompression(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.sav")
	if err := os.WriteFile(path, wrapIn(t, "zlib", readSample(t, ue5Sample)), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	mustSetNode(t, f, "7", "Gold")
	f = saveAndReopen(t, f)
	if n := nodeAt(t, f, "Gold"); n.Value != "7" || f.Doc.Container() != "zlib + GVAS" {
		t.Errorf("reaberto com %q em %q", n.Value, f.Doc.Container())
	}
}

// Os dois motores usam .sav, e a mensagem de um não pode culpar o outro.
func TestWolfAndUnrealShareTheExtension(t *testing.T) {
	doc, err := Decode("a.sav", readSample(t, "../wolf/testdata/v92.sav"), &gamedb.DB{})
	if err != nil || doc.Engine() != "Wolf RPG Editor" {
		t.Errorf("save do Wolf RPG: %v %v", doc, err)
	}
	wrapped := append([]byte("\x00\x10\x00\x00\x00\x08\x00\x00PlZ1"), bytes.Repeat([]byte{0x7F, 3}, 100)...)
	if _, err := Decode("Level.sav", wrapped, &gamedb.DB{}); !errors.Is(err, gvas.ErrWrapped) {
		t.Errorf("save comprimido pelo jogo: %v", err)
	}
}

func FuzzGVAS(f *testing.F) {
	for _, sample := range []string{ue4Sample, ue5Sample} {
		raw := readSample(f, sample)
		f.Add(raw)
		f.Add(raw[:len(raw)/2])
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := openGVAS(data, container{outer: "none"})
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
			for _, v := range []string{"1", "wxyz ç"} {
				if d.(Tree).SetNode(leaf.path, v) != nil {
					continue
				}
				out, _ := d.Bytes()
				if _, err := openGVAS(out, container{outer: "none"}); err != nil {
					t.Fatalf("trocar %v deixou o arquivo ilegível: %v", leaf.path, err)
				}
			}
		}
	})
}

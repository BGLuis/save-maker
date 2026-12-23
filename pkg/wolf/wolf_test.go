package wolf

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Os saves de testdata vêm do escritor Python, com todas as seções preenchidas
// em cinco versões do formato. Nenhum save real de jogo está no repositório.
func TestParseMatchesPythonWriter(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.sav")
	if len(files) != 5 {
		t.Fatalf("esperava 5 saves, achei %d", len(files))
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var want struct {
				Version int
				Name    string
				Values  []any
			}
			meta, _ := os.ReadFile(strings.TrimSuffix(f, ".sav") + ".json")
			if err := json.Unmarshal(meta, &want); err != nil {
				t.Fatal(err)
			}
			s, err := Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			if s.Version != want.Version || s.GameName != want.Name {
				t.Errorf("cabeçalho: %x %q", s.Version, s.GameName)
			}
			// O Python expõe as variáveis de evento sem sinal; as três são positivas.
			var got []any
			for _, c := range s.EventVars {
				got = append(got, float64(c.Int))
			}
			for _, c := range s.Strings {
				got = append(got, s.Text(c))
			}
			for _, c := range s.Globals {
				got = append(got, float64(c.Int))
			}
			if !reflect.DeepEqual(got, want.Values) {
				t.Errorf("variáveis: got %v want %v", got, want.Values)
			}
			if len(s.Tables) != 3 || s.Tables[0].Rows[0][0].Int != 500 || s.Tables[0].Rows[1][0].Int != -7 || s.Tables[0].Rows[0][2] != nil {
				t.Errorf("tabelas: %+v", s.Tables)
			}

			_, before, _ := decode(raw)
			_, after, err := decode(s.Bytes())
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("round-trip sem edição mudou o conteúdo (%v)", err)
			}

			s.Tables[0].Rows[0][0].Int = 9999
			if err := s.SetText(s.Strings[0], "texto bem mais longo"); err != nil {
				t.Fatal(err)
			}
			edited, err := Parse(s.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if edited.Tables[0].Rows[0][0].Int != 9999 || edited.Text(edited.Strings[0]) != "texto bem mais longo" || edited.Globals[0].Int != 1 {
				t.Error("a edição não sobreviveu à regravação")
			}
		})
	}
}

func TestShiftJISRejectsUnencodableText(t *testing.T) {
	raw, _ := os.ReadFile("testdata/v60.sav")
	s, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetText(s.Strings[0], "ação"); err == nil {
		t.Error("trocar 'ç' por '?' em silêncio estragaria o texto; esperava erro")
	}
}

func TestCorruptSaveIsRejected(t *testing.T) {
	raw, _ := os.ReadFile("testdata/v92.sav")
	flipped := bytes.Clone(raw)
	flipped[len(flipped)/2] ^= 0x40
	for _, in := range [][]byte{nil, []byte("texto qualquer que não é um save"), flipped, raw[:len(raw)-3]} {
		if _, err := Parse(in); !errors.Is(err, ErrNotSave) {
			t.Errorf("%d bytes: got %v", len(in), err)
		}
	}
}

func str(s string) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(s)+1)), s+"\x00"...)
}

func u32s(v ...uint32) (out []byte) {
	for _, x := range v {
		out = binary.LittleEndian.AppendUint32(out, x)
	}
	return out
}

func buildDat(tables ...[]string) []byte {
	out := append([]byte("W\x00\x00OL\x55FM\x00\x6d"), u32s(uint32(len(tables)))...)
	for _, rows := range tables {
		out = append(out, u32s(0xFFFFFFFE, 0, 2, 1000, 2000, uint32(len(rows)))...)
		for _, r := range rows {
			out = append(append(out, u32s(7)...), str(r)...)
		}
	}
	return append(out, 0xC3)
}

func buildProject(types ...Type) []byte {
	out := u32s(uint32(len(types)))
	for _, t := range types {
		out = append(append(out, str(t.Name)...), u32s(uint32(len(t.Fields)))...)
		for _, f := range t.Fields {
			out = append(out, str(f)...)
		}
		out = append(out, u32s(uint32(len(t.Rows)))...)
		for _, r := range t.Rows {
			out = append(out, str(r)...)
		}
		out = append(append(out, str("")...), u32s(1)...)
		out = append(append(out, 0), u32s(0, 0, 0, 0)...)
	}
	return out
}

func TestFixedNamesPreferTranslation(t *testing.T) {
	dat := buildDat([]string{"", "Lecia", "比較元装備用"}, []string{"Poção", "img/a.png"}, []string{"Sword"})
	project := buildProject(
		Type{"主人公", []string{"f"}, []string{"", "レイシア", "比較元装備用"}},
		Type{"Items", []string{"f"}, []string{"", ""}},
		Type{"Weapons", []string{"f"}, []string{"Blade"}},
	)
	got, err := ParseFixed(dat, project)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"", "Lecia", ""}, {"Poção", "img/a.png"}, {"Blade"}}
	for i, w := range want {
		if !reflect.DeepEqual(got[i].Rows, w) {
			t.Errorf("tipo %d: got %q want %q", i, got[i].Rows, w)
		}
	}
}

func TestEncryptedProject(t *testing.T) {
	plain := buildProject(Type{"アイテム", []string{"所持数"}, []string{"剣"}})
	for _, seed := range []int8{5, -56} {
		enc := bytes.Clone(plain)
		s := uint32(seed)
		for i := range enc {
			s = lcg(s)
			enc[i] ^= byte(s >> 16)
		}
		types, err := ParseProject(enc)
		if err != nil || len(types) != 1 || types[0].Name != "アイテム" || types[0].RowName(0) != "剣" {
			t.Errorf("semente %d: %+v, %v", seed, types, err)
		}
	}
}

func TestRowsWithoutDataAreLimited(t *testing.T) {
	u32 := func(b []byte, values ...uint32) []byte {
		for _, v := range values {
			b = binary.LittleEndian.AppendUint32(b, v)
		}
		return b
	}
	dat := append(bytes.Clone(datMagic), 0x55, 'F', 'M', 0, 0)
	r := u32(dat, 1, 0xFFFFFFFE, 0, 0, 0xFFFFFFFF)
	if _, err := parseDatNames(r); err == nil {
		t.Error(".dat: bilhões de linhas vazias deveriam falhar")
	}
	// Um tipo com um campo sem valor (0): a linha não ocupa bytes no save.
	w := &walker{reader: reader{data: u32([]byte{0}, 1, 1, 0, 0xFFFFFFFF)}, save: &Save{}}
	if w.database(); w.err == nil {
		t.Error("save: bilhões de linhas vazias deveriam falhar")
	}
}

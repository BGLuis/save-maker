package save

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

func TestLZFReadsTheFormat(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"literal":                    {"\x02abc", "abc"},
		"cópia curta":                {"\x02abc\x20\x02", "abcabc"},
		"cópia de si mesma":          {"\x00a\xe0\x00\x00", "a" + strings.Repeat("a", 9)},
		"a maior cópia":              {"\x00a\xe0\xff\x00", "a" + strings.Repeat("a", 264)},
		"vazio":                      {"", ""},
		"literal cortado":            {"\x02ab", ""},
		"cópia sem a distância":      {"\x02abc\x20", ""},
		"cópia longa cortada":        {"\x02abc\xe0", ""},
		"longa sem a distância":      {"\x02abc\xe0\x01", ""},
		"referência antes do início": {"\x02abc\x20\x03", ""},
		"começa por uma cópia":       {"\x20\x00", ""},
	} {
		if got := unlzf([]byte(c.in), 1000); string(got) != c.want {
			t.Errorf("%s: %q, esperava %q", name, got, c.want)
		}
	}
}

func TestLZFRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewPCG(48, 1))
	far := make([]byte, 20000)
	for i := range far {
		far[i] = byte(rng.Uint32())
	}
	copy(far[8192:], far[:300])         // a maior distância que o formato alcança
	copy(far[18193:], far[10000:10300]) // um byte além dela
	for name, data := range map[string][]byte{
		"um byte": {0}, "zeros": make([]byte, 100000), "aleatório": far[:33], "distante": far,
		"texto": []byte(strings.Repeat(`{"party":{"_gold":7,"n":"ação"}},`, 5000)),
	} {
		out := toLZF(data)
		if back := unlzf(out, len(data)+1); !bytes.Equal(back, data) {
			t.Errorf("%s: %d bytes voltaram %d", name, len(data), len(back))
		}
		if len(out) > len(data)+len(data)/32+1 {
			t.Errorf("%s: %d bytes viraram %d", name, len(data), len(out))
		}
	}
}

// O tamanho é conferido antes de reservar memória: um arquivo minúsculo pode declarar
// uma expansão enorme.
func TestLZFRespectsTheLimit(t *testing.T) {
	bomb := append([]byte("\x00a"), bytes.Repeat([]byte("\xe0\xff\x00"), 4)...)
	size := 1 + 4*264
	if out := unlzf(bomb, size+1); len(out) != size {
		t.Errorf("%d bytes, esperava %d", len(out), size)
	}
	if out := unlzf(bomb, size); out != nil {
		t.Errorf("passou do limite com %d bytes", len(out))
	}
	bomb = append([]byte("\x00a"), bytes.Repeat([]byte("\xe0\xff\x00"), 1<<18)...)
	if n := testing.AllocsPerRun(5, func() { unlzf(bomb, maxLayer+1) }); n > 0 {
		t.Errorf("reservou memória para uma expansão recusada: %v", n)
	}
	if _, err := Decode("sandbox1", bomb, &gamedb.DB{}); err != errNotJSON {
		t.Errorf("bomba: %v", err)
	}
}

// Fora do The Long Dark, o LZF é só mais uma camada, e o save abre como o JSON que é.
func TestLZFKeepsTheOriginalBytesWhenNothingChanges(t *testing.T) {
	plain := []byte(`{"party":{"_gold":7},"a":"aaaaaaaaaaaaaaaaaaaaaaaa"}`)
	stored := []byte{} // só literais, como nenhum compressor escreveria
	for run := range slices.Chunk(plain, 5) {
		stored = append(append(stored, byte(len(run)-1)), run...)
	}
	d, err := Decode("a.dat", stored, &gamedb.DB{})
	if err != nil || d.Container() != "lzf" {
		t.Fatal(d, err)
	}
	if out, _ := d.Bytes(); !bytes.Equal(out, stored) {
		t.Error("o arquivo sem edição mudou")
	}
	if err := d.SetGold(9); err != nil {
		t.Fatal(err)
	}
	out, _ := d.Bytes()
	if want := bytes.Replace(plain, []byte("7"), []byte("9"), 1); !bytes.Equal(unlzf(out, 1000), want) {
		t.Errorf("editado: %q", unlzf(out, 1000))
	}
}

// Todo arquivo desconhecido também é tentado como LZF, e isso não pode trocar a
// mensagem que explica por que ele não abre.
func TestLZFKeepsTheErrorsOfOtherFormats(t *testing.T) {
	files := notNew(t)
	rng := rand.New(rand.NewPCG(48, 2))
	for i := range 3000 {
		data := make([]byte, 1+rng.IntN(40))
		for j := range data {
			data[j] = byte(rng.Uint32())
		}
		data[0] &= 31 // o começo de um LZF
		files[string(rune('a'+i%26))+strings.Repeat("x", i)] = data
	}
	all := layers
	defer func() { layers = all }()
	for path, data := range files {
		for _, name := range []string{"a.sav", "a.dat", "a.es3", "a.ini", "a.json", "a.rpgsave", "a.rvdata2"} {
			layers = all[:len(all)-1]
			_, before := Decode(name, data, &gamedb.DB{})
			layers = all
			_, after := Decode(name, data, &gamedb.DB{})
			if (before == nil) != (after == nil) || before != nil && before.Error() != after.Error() {
				t.Errorf("%.20q como %s: antes %v, agora %v", path, name, before, after)
			}
		}
	}
}

func FuzzLZF(f *testing.F) {
	for _, s := range []string{"", "\x02abc\x20\x02", "\x00a\xe0\xff\x00", "\x02abc\xe0", "\x20\x00", `{"a":1}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		const limit = 1 << 16
		if out := unlzf(data, limit); len(out) >= limit {
			t.Fatalf("passou do limite: %d", len(out))
		}
		if back := unlzf(toLZF(data), len(data)+1); !bytes.Equal(back, data) {
			t.Fatalf("%q voltou %q", data, back)
		}
	})
}

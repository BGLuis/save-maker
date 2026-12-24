package save

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

func words(values ...int32) []byte {
	var out []byte
	for _, v := range values {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	return out
}

func sized(data ...[]byte) []byte {
	body := slices.Concat(data...)
	return append(words(int32(len(body))), body...)
}

// sgbSample imita o layout medido em um save real, com um personagem a mais. before
// são as duas palavras antes do dinheiro.
func sgbSample(before ...int32) []byte {
	hero := func(id byte, extra int, stats ...int32) []byte {
		guid := append([]byte{0xcf, 0x6a, 0xfd, 0x21, 0xd3, 0x67, 0x22, 0x49, 0x92, 0x99, 0, 0, 0, 0, 0}, id)
		return sized(guid, words(stats...), bytes.Repeat([]byte{0xEE}, extra))
	}
	if before == nil {
		before = []int32{0, 0}
	}
	return slices.Concat([]byte("YUKRDATA"), words(1),
		sized(words(2), hero(1, 156, 3, 30, 20, 25, 10), hero(2, 7, 4, 41, 21, 40, 0), words(before...), words(500), []byte{9, 9, 9}),
		sized(words(4), []byte{1, 0, 2, 0}, words(3), words(7, -8, 0), []byte("resto")),
		sized([]byte{0xFF, 0, 0xFF}))
}

func openSample(t testing.TB, data []byte) *File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Save_00.sgs")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSGBShowsTheUsualSections(t *testing.T) {
	f := openSample(t, sgbSample())
	if f.Doc.Engine() != "Smile Game Builder" || gold(t, f) != 500 {
		t.Errorf("%s com %d de dinheiro", f.Doc.Engine(), gold(t, f))
	}
	actors := f.Doc.Actors()
	if len(actors) != 2 || actors[0].Name != "Personagem 1" || !actors[1].InParty {
		t.Fatalf("personagens: %+v", actors)
	}
	for key, want := range map[string]int{"hp": 40, "maxhp": 41, "mp": 0, "maxmp": 21} {
		if got, ok := actors[1].Stat(key); !ok || got != want {
			t.Errorf("%s = %d, esperava %d", key, got, want)
		}
	}
	if s := f.Doc.Switches(); len(s) != 4 || !s[0].Value || s[1].Value || !s[2].Value || s[0].ID != 1 {
		t.Errorf("switches: %+v", s)
	}
	if v := f.Doc.Variables(); len(v) != 3 || v[1].ID != 2 || v[1].Value != "-8" {
		t.Errorf("variáveis: %+v", v)
	}
	if m := f.Doc.Missing(); slices.Contains(m, SectionParty) || !slices.Contains(m, SectionItems) {
		t.Errorf("seções ausentes: %v", m)
	}
	if n := nodeAt(t, f, "Personagens", "1", "GUID"); n.Value != "21fd6acf-67d3-4922-9299-000000000001" || !n.ReadOnly {
		t.Errorf("GUID: %+v", n)
	}
}

// O jogo não abre um save com tamanhos trocados, e o que não é interpretado precisa
// voltar como estava.
func TestSGBEditChangesOnlyItsBytes(t *testing.T) {
	data := sgbSample()
	const (
		hero1     = 24
		hero2     = hero1 + 192 + 4
		money     = hero2 + 43 + 8
		switches  = money + 4 + 3 + 8
		variables = switches + 4 + 4
	)
	for _, c := range []struct {
		name  string
		at    int
		want  []byte
		set   func(Document) error
		path  []string
		value string
	}{
		{"dinheiro", money, words(777), func(d Document) error { return d.SetGold(777) }, []string{"Dinheiro"}, "777"},
		// O jogo mostrou 88/77 e regravou os dois, então HP acima do máximo é aceito.
		{"HP", hero2 + 28, words(88), func(d Document) error { return d.SetActor("2", "hp", 88) }, []string{"Personagens", "2", "HP"}, "88"},
		{"HP máx.", hero2 + 20, words(math.MaxInt32), func(d Document) error { return d.SetActor("2", "maxhp", math.MaxInt32) }, []string{"Personagens", "2", "HP máx."}, "2147483647"},
		{"MP", hero1 + 32, words(66), func(d Document) error { return d.SetActor("1", "mp", 66) }, []string{"Personagens", "1", "MP"}, "66"},
		{"MP máx.", hero1 + 24, words(55), func(d Document) error { return d.SetActor("1", "maxmp", 55) }, []string{"Personagens", "1", "MP máx."}, "55"},
		{"switch ligado", switches + 1, []byte{1}, func(d Document) error { return d.SetSwitch(2, true) }, []string{"Switches", "2"}, "true"},
		{"switch desligado", switches + 2, []byte{0}, func(d Document) error { return d.SetSwitch(3, false) }, []string{"Switches", "3"}, "false"},
		{"switch como estava", switches + 2, []byte{2}, func(d Document) error { return d.SetSwitch(3, true) }, []string{"Switches", "3"}, "true"},
		{"variável", variables + 8, words(math.MinInt32), func(d Document) error { return d.SetVariable(3, "-2147483648") }, []string{"Variáveis", "3"}, "-2147483648"},
	} {
		want := slices.Clone(data)
		copy(want[c.at:], c.want)
		byNode := func(d Document) error { return d.(Tree).SetNode(c.path, c.value) }
		for _, set := range []func(Document) error{c.set, byNode} {
			f := openSample(t, data)
			mustEdit(t, f, set)
			if got, _ := saveAndReopen(t, f).Doc.Bytes(); !bytes.Equal(got, want) {
				t.Errorf("%s: a edição não mudou só o campo dela", c.name)
			}
			f.Undo()
			if got, _ := f.Doc.Bytes(); !bytes.Equal(got, data) {
				t.Errorf("%s: desfazer não voltou ao original", c.name)
			}
			f.Redo()
			if got, _ := f.Doc.Bytes(); !bytes.Equal(got, want) {
				t.Errorf("%s: refazer não voltou à edição", c.name)
			}
		}
	}
}

func TestSGBUntouchedInsideLayers(t *testing.T) {
	data := sgbSample()
	// Os jogos exportados para a web guardam o save em base64.
	for _, raw := range [][]byte{data, toBase64(data), append(slices.Clone(data), "no fim"...)} {
		doc, err := Decode("Save_00.sgs", raw, &gamedb.DB{})
		if err != nil {
			t.Fatal(err)
		}
		if out, _ := doc.Bytes(); !bytes.Equal(out, raw) {
			t.Errorf("sem edição, o arquivo mudou")
		}
	}
}

// Com itens ou outra lista antes do dinheiro, a posição dele não é conhecida: mudar o
// que está lá estragaria o save.
func TestSGBMoneyIsAbsentWhenItsPlaceIsUnknown(t *testing.T) {
	data := sgbSample()
	end := 16 + int(binary.LittleEndian.Uint32(data[12:]))
	// O bloco 1 sem os últimos cut bytes: o que vem depois dele já é o bloco 2.
	shorter := func(cut int) []byte {
		return slices.Concat(data[:12], sized(data[16:end-cut]), data[end:])
	}
	for before, data := range map[string][]byte{
		"primeira palavra":        sgbSample(1, 0),
		"segunda palavra":         sgbSample(0, 1),
		"fim depois das palavras": shorter(7),
		"fim no meio do dinheiro": shorter(4),
		"fim nos personagens":     shorter(15),
	} {
		f := openSample(t, data)
		if n, ok := f.Doc.Gold(); ok {
			t.Errorf("%s: dinheiro %d", before, n)
		}
		if f.Doc.SetGold(1) == nil || f.Doc.(Tree).SetNode([]string{"Dinheiro"}, "1") == nil {
			t.Errorf("%s: o dinheiro foi gravado", before)
		}
		nodes, _ := f.Doc.(Tree).Children(nil)
		if slices.ContainsFunc(nodes, func(n Node) bool { return n.Key == "Dinheiro" }) {
			t.Errorf("%s: o dinheiro aparece na árvore", before)
		}
		if got := f.Doc.Actors(); len(got) != 2 {
			t.Errorf("%s: os personagens sumiram", before)
		}
	}
}

func TestSGBRefusesWhatDoesNotFit(t *testing.T) {
	data := sgbSample()
	f := openSample(t, data)
	tree := f.Doc.(Tree)
	for _, c := range []struct{ path, value string }{
		{"Dinheiro", "2147483648"}, {"Dinheiro", "-1"}, {"Dinheiro", "1.5"}, {"Dinheiro", ""},
		{"Personagens/1/HP", "2147483648"}, {"Personagens/1/HP", "-1"}, {"Personagens/3/HP", "1"}, {"Personagens/0/HP", "1"},
		{"Personagens/1/Nível", "5"}, {"Personagens/1/GUID", "x"}, {"Personagens/1", "1"},
		{"Switches/1", "talvez"}, {"Switches/5", "true"}, {"Switches/01", "true"},
		{"Variáveis/1", "2147483648"}, {"Variáveis/1", "-2147483649"}, {"Variáveis/4", "1"}, {"Variáveis", "1"}, {"Outro", "1"},
	} {
		path := strings.Split(c.path, "/")
		check, set := tree.CheckNode(path, c.value), tree.SetNode(path, c.value)
		if check == nil || set == nil || check.Error() != set.Error() {
			t.Errorf("%s = %q: conferir deu %v e gravar deu %v", c.path, c.value, check, set)
		}
	}
	if tree.CheckNode(nil, "1") == nil || tree.CheckNode([]string{"Dinheiro"}, "9") != nil {
		t.Error("CheckNode")
	}
	for name, err := range map[string]error{
		"dinheiro grande":   f.Doc.SetGold(math.MaxInt32 + 1),
		"dinheiro negativo": f.Doc.SetGold(-1),
		"HP grande":         f.Doc.SetActor("1", "hp", math.MaxInt32+1),
		"HP negativo":       f.Doc.SetActor("1", "hp", -1),
		"nível":             f.Doc.SetActor("1", "level", 5),
		"personagem":        f.Doc.SetActor("3", "hp", 1),
		"switch zero":       f.Doc.SetSwitch(0, true),
		"switch novo":       f.Doc.SetSwitch(5, true),
		"variável grande":   f.Doc.SetVariable(1, "2147483648"),
		"variável nova":     f.Doc.SetVariable(4, "1"),
	} {
		if err == nil {
			t.Errorf("%s: aceito", name)
		}
	}
	if out, _ := f.Doc.Bytes(); !bytes.Equal(out, data) {
		t.Error("uma edição recusada mudou o save")
	}
}

func TestSGBRefusesDamagedFiles(t *testing.T) {
	data := sgbSample()
	for n := 1; n < len(data); n++ {
		if _, err := Decode("Save_00.sgs", data[:n], &gamedb.DB{}); err == nil {
			t.Fatalf("aberto com só %d bytes", n)
		}
	}
	patched := func(at int, v int32) []byte {
		out := slices.Clone(data)
		copy(out[at:], words(v))
		return out
	}
	block2 := 12 + 4 + int(binary.LittleEndian.Uint32(data[12:]))
	many := make([]byte, 1<<20+1)
	party := words(1025)
	for range 1025 {
		party = append(party, sized(make([]byte, 36))...)
	}
	army := slices.Concat([]byte("YUKRDATA"), words(1), sized(party), sized(words(0, 0)), sized())
	crowded := slices.Concat([]byte("YUKRDATA"), words(1), sized(words(0)), sized(sized(many), words(0)), sized())
	loaded := slices.Concat([]byte("YUKRDATA"), words(1), sized(words(0)), sized(words(0, 1<<20+1), make([]byte, 4<<20+4)), sized())
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"versão 2", patched(8, 2), "Bakin"},
		{"versão 3", patched(8, 3), "Bakin"},
		{"versão 4", patched(8, 4), "versão 4"},
		{"versão negativa", patched(8, -1), "versão -1"},
		{"bloco negativo", patched(12, -1), "bloco 1"},
		{"bloco maior que o arquivo", patched(12, math.MaxInt32), "bloco 1"},
		{"personagens demais", patched(16, math.MaxInt32), "personagens"},
		{"personagens bem formados demais", army, "personagens"},
		{"personagens negativos", patched(16, -1), "personagens"},
		{"personagem negativo", patched(20, -1), "personagem 1"},
		{"personagem curto", patched(20, 35), "personagem 1"},
		{"personagem que entra no bloco 2", patched(216, 60), "personagem 2"},
		{"switches negativos", patched(block2+4, -1), "switches"},
		{"variáveis demais", patched(block2+4+4+4, 1<<30), "variáveis"},
		{"variáveis que entram no bloco 3", patched(block2+12, 5), "variáveis"},
		{"switches demais", crowded, "switches"},
		{"variáveis bem formadas demais", loaded, "variáveis"},
		{"outra assinatura", append([]byte("YUKRDATB"), data[8:]...), "cabeçalho"},
	} {
		if _, err := Decode("Save_00.sgs", c.data, &gamedb.DB{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestSGBDetectionLeavesOtherFormatsAlone(t *testing.T) {
	for _, c := range []struct{ name, data, engine string }{
		{"a.ini", "[YUKRDATA]\na=1\n", "INI genérico"},
		{"Save_00.sgs", `{"gold":1}`, "JSON genérico"},
		{"a.sav", string(sgbSample()), "Smile Game Builder"},
	} {
		doc, err := Decode(c.name, []byte(c.data), &gamedb.DB{})
		if err != nil || doc.Engine() != c.engine {
			t.Errorf("%s: %v, %v", c.name, doc, err)
		}
	}
	// Um texto que começa com as mesmas letras não é um save de versão estranha.
	if _, err := Decode("a.txt", []byte("YUKRDATA é uma palavra"), &gamedb.DB{}); err != errNotJSON {
		t.Errorf("texto: %v", err)
	}
}

func FuzzSGB(f *testing.F) {
	f.Add(sgbSample())
	f.Add(sgbSample(1, 0))
	f.Add(sgbSample()[:300])
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := openSGB(data, container{outer: "none"})
		if err != nil {
			return
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		(&File{Doc: d}).Export()
		for _, leaf := range nrbfLeaves(t, d.(Tree), nil) {
			value := map[string]string{"number": "123456", "bool": "true"}[leaf.Kind]
			if err := d.(Tree).SetNode(leaf.path, value); (err != nil) != leaf.ReadOnly {
				t.Fatalf("%v: %v", leaf.path, err)
			}
		}
		out, _ := d.Bytes()
		if len(out) != len(data) {
			t.Fatal("o tamanho mudou")
		}
		if _, err := openSGB(out, container{outer: "none"}); err != nil {
			t.Fatalf("o save editado não abre: %v", err)
		}
	})
}

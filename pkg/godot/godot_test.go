package godot

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

func read(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustParse(t testing.TB, data []byte) *File {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// leaves chama fn com cada valor simples e o caminho dele.
func leaves(t testing.TB, f *File, path []string, fn func(path []string, n Node)) {
	t.Helper()
	children, err := f.Children(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range children {
		at := append(slices.Clone(path), c.Key)
		if c.Kind == "object" || c.Kind == "array" {
			leaves(t, f, at, fn)
		} else {
			fn(at, c)
		}
	}
}

func valueAt(t testing.TB, f *File, path ...string) Node {
	t.Helper()
	children, err := f.Children(path[:len(path)-1])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range children {
		if c.Key == path[len(path)-1] {
			return c
		}
	}
	t.Fatalf("%v não existe", path)
	return Node{}
}

var samples = []string{"config.cfg", "dicionario.save", "objetos.sav", "sequencia.dat"}

// Trocar cada valor e desfazer à mão tem de devolver os bytes que o Godot
// gravou: é o que mostra que o tipo, o tamanho e a forma de escrever não mudam.
func TestEveryValueSurvivesARoundTrip(t *testing.T) {
	other := map[string]string{"number": "7", "string": "um texto \"diferente\"\\", "bool": "true"}
	for _, name := range samples {
		data := read(t, name)
		edited := 0
		leaves(t, mustParse(t, data), nil, func(path []string, n Node) {
			f := mustParse(t, data)
			value := other[n.Kind]
			if n.Value == "true" {
				value = "false"
			}
			err := f.Set(path, value)
			if n.ReadOnly {
				if !errors.Is(err, ErrReadOnly) {
					t.Errorf("%s %v: %v", name, path, err)
				}
				return
			}
			if err != nil {
				t.Errorf("%s %v: %v", name, path, err)
				return
			}
			if got := strings.TrimSuffix(valueAt(t, f, path...).Value, ".0"); got != value || valueAt(t, f, path...).Kind != n.Kind {
				t.Errorf("%s %v: %q, esperava %q", name, path, got, value)
			}
			if err := f.Set(path, n.Value); err != nil || !bytes.Equal(f.Bytes(), data) {
				t.Errorf("%s %v: voltar a %q não devolveu o arquivo original (%v)", name, path, n.Value, err)
			}
			edited++
		})
		if edited == 0 {
			t.Errorf("%s: nenhum valor editável", name)
		}
	}
}

// O jogo lê 1 e 1.0 como tipos diferentes, e o tamanho faz parte do arquivo.
func TestNumbersKeepTypeAndWidth(t *testing.T) {
	word := func(v ...uint32) (out []byte) {
		for _, x := range v {
			out = binary.LittleEndian.AppendUint32(out, x)
		}
		return out
	}
	for _, c := range []struct {
		name      string
		in        []byte
		value     string
		want      []byte
		forbidden []string
	}{
		{"int de 32 bits", word(8, 2, 1500), "-1", word(8, 2, 0xFFFFFFFF), []string{"2147483648", "1.5", "1.0", "x", ""}},
		{"int de 64 bits", word(12, 2|flag64, 1, 1), "1", word(12, 2|flag64, 1, 0), []string{"9223372036854775808", "1.0"}},
		{"float de 32 bits", word(8, 3, 0), "1", word(8, 3, 0x3F800000), []string{"1e300", "x", ""}},
		{"float de 64 bits", word(12, 3|flag64, 1, 1), "1", word(12, 3|flag64, 0, 0x3FF00000), []string{"1e400"}},
		{"int em texto", []byte("a=1\n"), " 2 ", []byte("a=2\n"), []string{"2.0", "9223372036854775808", "nan"}},
		{"float em texto", []byte("a=1.5 ; nota\n"), "2", []byte("a=2.0 ; nota\n"), []string{"x", "1 2"}},
		{"infinito em texto", []byte("a=1.5"), "-inf", []byte("a=inf_neg"), nil},
	} {
		f := mustParse(t, c.in)
		key := "a"
		if f.Binary {
			key = "0"
		}
		for _, v := range c.forbidden {
			if f.Set([]string{key}, v) == nil || !bytes.Equal(f.Bytes(), c.in) {
				t.Errorf("%s: %q deveria ser recusado sem mudar o arquivo", c.name, v)
			}
		}
		if err := f.Set([]string{key}, c.value); err != nil || !bytes.Equal(f.Bytes(), c.want) {
			t.Errorf("%s: %q, esperava %q (%v)", c.name, f.Bytes(), c.want, err)
		}
	}
}

func TestConfigEditTouchesOnlyTheValue(t *testing.T) {
	const text = "; feito à mão\r\n\r\n  volume =  0.50   ; nota\r\n[a]\n\n\"chave = 1\"=[ 1 ,2, ; dois\n 3, ]\n" +
		"pos=Vector2( 1,2 )\nvelho=PoolIntArray(1,  2)\n\n\n[b]\nx=true\n[a]\ncor=#ff0000\nrepetida=1\nrepetida=2"
	f := mustParse(t, []byte(text))
	for _, e := range []struct{ value, old, new string }{
		{"9", "2, ; dois", "9, ; dois"},
		{"8", "( 1,2 )", "( 8,2 )"},
		{"7", "(1,  2)", "(1,  7)"},
		{"6", "repetida=2", "repetida=6"},
	} {
		path := map[string][]string{
			"9": {"a", "chave = 1", "1"}, "8": {"a", "pos", "x"}, "7": {"a", "velho", "1"}, "6": {"a", "repetida"},
		}[e.value]
		before := string(f.Bytes())
		if err := f.Set(path, e.value); err != nil {
			t.Fatal(err)
		}
		if want := strings.Replace(before, e.old, e.new, 1); string(f.Bytes()) != want {
			t.Errorf("%v:\n%s\nesperava\n%s", path, f.Bytes(), want)
		}
	}
	if n := valueAt(t, f, "a", "cor"); !n.ReadOnly || n.Value != "#ff0000" {
		t.Errorf("%+v", n)
	}
}

func TestObjectsAreReadOnlyData(t *testing.T) {
	config := []byte(`[a]
o=Object(Node,"script":Resource("res://mal.gd"),"lista":[1, Vector2(1, 2)])
r=SubResource("x")
t=Array[ExtResource("1_a")]([null])
`)
	for _, data := range [][]byte{config, read(t, "objetos.sav")} {
		f := mustParse(t, data)
		path := []string{"objeto"}
		if !f.Binary {
			path = []string{"a", "o"}
		}
		found := 0
		leaves(t, f, path, func(at []string, n Node) {
			found++
			if !n.ReadOnly || !errors.Is(f.Set(at, "1"), ErrReadOnly) {
				t.Errorf("%v pode ser editado", at)
			}
		})
		if found == 0 || valueAt(t, f, append(path, classKey)...).Value == "" {
			t.Error("o objeto deveria aparecer com a classe e as propriedades")
		}
	}
}

// 1 e "1" são chaves diferentes em um Dictionary; com o mesmo nome, a edição de
// uma cairia na outra.
func TestKeysAreUnique(t *testing.T) {
	f := mustParse(t, []byte("a=0\n[a]\n\nm={1: 10, \"1\": 20, \"1 (2)\": 30, [1]: 40, [2]: 50}\n"))
	for path, want := range map[string]string{"1": "10", "1 (2)": "20", "1 (2) (2)": "30", "Array": "40", "Array (2)": "50"} {
		if n := valueAt(t, f, "a (2)", "m", path); n.Value != want {
			t.Errorf("%q: %+v, esperava %s", path, n, want)
		}
	}
}

func TestTextEscapes(t *testing.T) {
	f := mustParse(t, []byte(`a="\t\u00e9\U01F600\ud83d\ude00\'\\"`))
	if got := valueAt(t, f, "a").Value; got != "\té😀😀'\\" {
		t.Errorf("%q", got)
	}
	if f.Set([]string{"a"}, "a\x00b") == nil || f.Set([]string{"a"}, "\xff") == nil {
		t.Error("texto que o Godot não lê deveria ser recusado")
	}
}

func TestParseRefusesOtherText(t *testing.T) {
	for _, text := range []string{
		"", "\n", "; só comentário\n", "[a]\n", "olá", "a=1\nresto", "a=1 2", "a=", "a=\n1", "a=,", "a=[1", "a=[1 2]", "a=[,]",
		"a={1}", "a={1:}", "a=\"x", "a=\"\\", `a="\ud800"`, `a="\u12"`, "a=Vector2(1)", "a=Vector2(1, x)", "a=bool(1)", "a=-", "a=1e",
		"a=PackedVector2Array(1)", "a=PackedByteArray(\"*\")", "a=Object(1)", "a=Resource()", "a=Array[int](1)", "a=nome",
		"minha chave=1", "# nota\na=1", "\xef\xbb\xbfa=1", "ção=1", "a=1\x00", "\v\"=1", "a=\"\xff\"",
		"[a]\nb=\"1\"\n", "[a]\nb=1\nc=-2.5\nd=true\n", // qualquer INI pode ter estes valores
	} {
		if _, err := Parse([]byte(text)); !errors.Is(err, ErrNotGodot) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// A linha em branco depois da seção é do Godot.
	mustParse(t, []byte("[a]\n\nb=\"1\"\n"))
	// Estes valores só o Godot escreve assim.
	for _, value := range []string{"Vector2(1, 2)", `&"a"`, "null", "inf", `"a \"b\""`, "\"a\nb\""} {
		mustParse(t, []byte("[a]\nx=1\nb="+value+"\n"))
	}
}

func TestParseRefusesDamagedBinary(t *testing.T) {
	data := read(t, "dicionario.save")
	for n := range data {
		if _, err := Parse(data[:n]); err == nil {
			t.Errorf("abriu com %d de %d bytes", n, len(data))
		}
	}
	if _, err := Parse(append(slices.Clone(data), 0)); err == nil {
		t.Error("abriu com um byte sobrando")
	}
	word := func(v ...uint32) (out []byte) {
		for _, x := range v {
			out = binary.LittleEndian.AppendUint32(out, x)
		}
		return append(binary.LittleEndian.AppendUint32(nil, uint32(len(out))), out...)
	}
	for name, in := range map[string][]byte{
		"só nulos":                word(uint32(kNil)),
		"contagem absurda":        word(uint32(kArray), 0x7FFFFFFF),
		"vetor absurdo":           word(uint32(kPackedVector2), 0xFFFFFFFF),
		"textos absurdos":         word(uint32(kPackedString), 0xFFFFFFFF),
		"texto absurdo":           word(uint32(kString), 0xFFFFFFFF),
		"caminho absurdo":         word(uint32(kNodePath), 0xFFFFFFFF, 0xFFFFFFFF, 0),
		"tipo desconhecido":       word(uint32(kindCount)),
		"bits desconhecidos":      word(uint32(kString)|flag64, 0),
		"lógico com outro valor":  word(uint32(kBool), 2),
		"preenchimento com dados": word(uint32(kString), 1, 0x01000041),
		"aninhamento sem fim":     word(slices.Repeat([]uint32{uint32(kArray), 1}, 100_000)...),
	} {
		if _, err := Parse(in); err == nil {
			t.Errorf("%s abriu", name)
		}
	}
	if _, err := Parse([]byte("a=" + strings.Repeat("[", 1_000_000))); err == nil {
		t.Error("aninhamento sem fim abriu em texto")
	}
}

// O formato não tem assinatura, e quem o distingue são os tamanhos e os tipos. Só
// se confunde o arquivo minúsculo que começa com o próprio tamanho e segue com um
// tipo de tamanho fixo, como [12, Color, 16 bytes quaisquer].
func TestRandomDataIsNotGodot(t *testing.T) {
	const files = 200_000
	for _, c := range []struct {
		name    string
		sized   bool
		allowed int
	}{{"ao acaso", false, 0}, {"com o tamanho certo no começo", true, files / 10_000}} {
		r := rand.New(rand.NewPCG(1, 2))
		opened := 0
		for range files {
			data := make([]byte, 8+r.IntN(200))
			for i := range data {
				// Metade de zeros, como nos binários de outros motores.
				if r.IntN(2) == 0 {
					data[i] = byte(r.Uint32())
				}
			}
			if c.sized {
				binary.LittleEndian.PutUint32(data, uint32(len(data)-4))
			}
			if _, err := Parse(data); err == nil {
				opened++
			}
		}
		if opened > c.allowed {
			t.Errorf("%s: %d de %d abriram, esperava até %d", c.name, opened, files, c.allowed)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range append(samples, "cifrado.cfg") {
		f.Add(read(f, name))
	}
	for _, text := range []string{
		"[a]\n\nb=\"\\u00e9\"\n", "a={1: [Vector2(1, inf), &\"b\"], \"1\": nan}", "a=Object(B,\"c\":-1.5e+3)", "a=Array[int]([1]) ; b",
	} {
		f.Add([]byte(text))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Parse(data)
		if err != nil {
			return
		}
		type leaf struct {
			path []string
			n    Node
		}
		var all []leaf
		leaves(t, file, nil, func(path []string, n Node) { all = append(all, leaf{path, n}) })
		if !bytes.Equal(file.Bytes(), data) {
			t.Fatal("abrir mudou os dados")
		}
		for _, l := range all[:min(len(all), 20)] {
			// Um número em texto pode ser maior do que o tipo comporta.
			if l.n.ReadOnly || !file.Binary && l.n.Kind == "number" || strings.ContainsRune(l.n.Value, 0) {
				continue
			}
			if err := file.Set(l.path, l.n.Value); err != nil {
				t.Fatalf("%v = %q: %v", l.path, l.n.Value, err)
			}
			if got := valueAt(t, file, l.path...); got != l.n {
				t.Fatalf("%v: %+v, esperava %+v", l.path, got, l.n)
			}
		}
	})
}

// Um arquivo comprimido de poucos KB pode guardar milhões de valores, e abri-lo
// tomaria vários GB.
func TestTooManyValuesAreRefused(t *testing.T) {
	array := func(k kind, count int) []byte {
		body := binary.LittleEndian.AppendUint32(nil, uint32(k))
		body = binary.LittleEndian.AppendUint32(body, uint32(count))
		body = append(body, make([]byte, 4*count)...)
		return append(binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body...)
	}
	for name, data := range map[string][]byte{
		"Array":              array(kArray, maxValues),
		"PackedFloat32Array": array(kPackedFloat32, maxValues),
		"PackedStringArray":  array(kPackedString, maxValues),
		"PackedColorArray":   array(kPackedColor, maxValues),
		"texto":              []byte("a=[" + strings.Repeat("1,", maxValues) + "]"),
		"números no texto":   []byte("a=PackedInt32Array(" + strings.Repeat("1,", maxValues) + ")"),
	} {
		if _, err := Parse(data); !errors.Is(err, errTooMany) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Parse(array(kPackedFloat32, 1000)); err != nil {
		t.Errorf("um vetor comum foi recusado: %v", err)
	}
}

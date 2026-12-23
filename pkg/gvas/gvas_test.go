package gvas

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func pack(parts ...any) []byte {
	var out []byte
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			if v == "" {
				out = append(out, 0, 0, 0, 0)
				break
			}
			out = append(binary.LittleEndian.AppendUint32(out, uint32(len(v)+1)), v...)
			out = append(out, 0)
		case []uint16:
			out = binary.LittleEndian.AppendUint32(out, uint32(-len(v)-1))
			for _, u := range append(v, 0) {
				out = binary.LittleEndian.AppendUint16(out, u)
			}
		case []byte:
			out = append(out, v...)
		case int:
			out = binary.LittleEndian.AppendUint32(out, uint32(v))
		default:
			out, _ = binary.Append(out, binary.LittleEndian, v)
		}
	}
	return out
}

// prop monta uma propriedade no formato anterior à 5.4.
func prop(name, typ string, inner []string, body ...any) []byte {
	out, data := pack(name, typ), pack(body...)
	out = pack(out, len(data), 0)
	for _, s := range inner {
		out = pack(out, s)
	}
	if typ == "StructProperty" {
		out = append(out, make([]byte, 16)...)
	}
	return pack(out, byte(0), data)
}

// structs monta um vetor de estruturas, que repete o tipo e o tamanho.
func structs(name, typ string, items ...[]byte) []byte {
	return prop(name, "ArrayProperty", []string{"StructProperty"}, len(items),
		prop(name, "StructProperty", []string{typ}, bytes.Join(items, nil)))
}

func file(props ...[]byte) []byte {
	return pack([]byte("GVAS"), 2, 522, uint16(4), uint16(27), uint16(2), 0, "++UE4", 3, 0, "Save", bytes.Join(props, nil), "None", 0)
}

func mustParse(t *testing.T, data []byte) *File {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func at(t *testing.T, f *File, path ...string) Node {
	t.Helper()
	nodes, err := f.Children(path[:len(path)-1])
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.Key == path[len(path)-1] })
	if i < 0 {
		t.Fatalf("%v não existe", path)
	}
	return nodes[i]
}

// O texto está dentro de quatro propriedades, e cada uma guarda o próprio tamanho.
func TestEditFixesEveryEnclosingSize(t *testing.T) {
	build := func(text string) []byte {
		item := pack(prop("Stats", "StructProperty", []string{"Stats"}, prop("Note", "StrProperty", nil, text), "None"), "None")
		other := pack(prop("N", "IntProperty", nil, 7), "None")
		return file(
			prop("Before", "IntProperty", nil, 1),
			prop("Player", "StructProperty", []string{"Player"}, structs("Bag", "Item", other, item), "None"),
			prop("After", "IntProperty", nil, 2),
		)
	}
	f := mustParse(t, build("oi"))
	for _, text := range []string{strings.Repeat("longo ", 200), "", "x"} {
		if err := f.Set([]string{"Player", "Bag", "1", "Stats", "Note"}, text); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(f.Bytes(), build(text)) {
			t.Errorf("com %d caracteres, o arquivo difere do que a engine gravaria", len(text))
		}
	}
}

func TestUnknownContentIsKeptReadOnly(t *testing.T) {
	junk := []byte{1, 2, 3, 0xFF, 0}
	f := mustParse(t, file(
		prop("Type", "FooProperty", nil, junk),
		prop("Struct", "StructProperty", []string{"NativeThing"}, junk),
		prop("Items", "ArrayProperty", []string{"FooProperty"}, 1, junk),
		structs("Things", "NativeThing", junk),
		prop("Map", "MapProperty", []string{"NameProperty", "StructProperty"}, 0, 1, "a", junk),
		prop("Size", "IntProperty", nil, int64(1)), // a engine grava 4 bytes
		prop("Text", "TextProperty", nil, 0, byte(1), junk),
		prop("Inner", "StructProperty", []string{"Known"}, prop("Bad", "FooProperty", nil, junk), prop("Good", "IntProperty", nil, 5), "None"),
		prop("Name", "StrProperty", nil, "Ana"),
	))
	for _, path := range [][]string{{"Type"}, {"Struct"}, {"Items"}, {"Things"}, {"Map"}, {"Size"}, {"Text"}, {"Inner", "Bad"}} {
		if n := at(t, f, path...); !n.ReadOnly || !strings.HasSuffix(n.Value, " bytes)") {
			t.Errorf("%v: %+v", path, n)
		}
		if err := f.Set(path, "1"); err == nil {
			t.Errorf("%v foi alterado", path)
		}
	}
	if n := at(t, f, "Inner", "Good"); n.ReadOnly || n.Value != "5" {
		t.Errorf("um valor desconhecido escondeu o vizinho: %+v", n)
	}
	if err := f.Set([]string{"Name"}, "Beatriz"); err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(f.Bytes(), junk); n != 7 {
		t.Errorf("sobraram %d dos 7 trechos desconhecidos", n)
	}
}

func TestTextKeepsItsEncoding(t *testing.T) {
	wide := func(s string) []uint16 { return utf16.Encode([]rune(s)) }
	for _, c := range []struct {
		name string
		old  any
		new  string
		want any
	}{
		{"ASCII continua com um byte por caractere", "Ana", "Bia", "Bia"},
		{"o que não é ASCII passa a UTF-16", "Ana", "Zé 😀", wide("Zé 😀")},
		{"UTF-16 continua UTF-16", wide("Zé"), "Ana", wide("Ana")},
		{"vazio não tem codificação", "", "Zé", wide("Zé")},
		{"vazio é só o tamanho", wide("Zé"), "", ""},
	} {
		f := mustParse(t, file(prop("S", "StrProperty", nil, c.old)))
		if err := f.Set([]string{"S"}, c.new); err != nil {
			t.Fatal(err)
		}
		if at(t, f, "S").Value != c.new || !bytes.Equal(f.Bytes(), file(prop("S", "StrProperty", nil, c.want))) {
			t.Error(c.name)
		}
	}
	latin := mustParse(t, file(prop("S", "StrProperty", nil, "Z\xE9")))
	if !at(t, latin, "S").ReadOnly {
		t.Error("não dá para saber a codificação de um byte fora do ASCII")
	}
	long := mustParse(t, file(prop("N", "NameProperty", nil, "a")))
	if long.Set([]string{"N"}, strings.Repeat("a", 1024)) == nil {
		t.Error("a Unreal encerra o jogo ao ler um FName com mais de 1023 caracteres")
	}
}

func TestSpecialFloatsSurvive(t *testing.T) {
	nan := math.Float32frombits(0xFFC12345)
	build := func(gold int) []byte {
		return file(prop("NaN", "FloatProperty", nil, nan), prop("Inf", "DoubleProperty", nil, math.Inf(-1)), prop("Gold", "IntProperty", nil, gold))
	}
	f := mustParse(t, build(1))
	if a, b := at(t, f, "NaN"), at(t, f, "Inf"); a.Value != "NaN" || b.Value != "-Inf" {
		t.Errorf("%+v %+v", a, b)
	}
	if err := f.Set([]string{"NaN"}, "NaN"); err != nil {
		t.Error(err)
	}
	if err := f.Set([]string{"Gold"}, "2"); err != nil || !bytes.Equal(f.Bytes(), build(2)) {
		t.Errorf("os bits do NaN mudaram (%v)", err)
	}
	for _, v := range []string{"NaN", "Inf", "1e39", "1,5", ""} {
		if f.Set([]string{"NaN"}, "1") != nil || f.Set([]string{"NaN"}, v) == nil {
			t.Errorf("aceitou %q", v)
		}
	}
}

func TestKeysAreUnique(t *testing.T) {
	second := prop("A", "IntProperty", nil, 3)
	binary.LittleEndian.PutUint32(second[len(pack("A", "IntProperty"))+4:], 1) // posição em um vetor estático
	f := mustParse(t, file(
		prop("A", "IntProperty", nil, 1), prop("A", "IntProperty", nil, 2), second, prop("A#2", "IntProperty", nil, 4),
		prop("M", "MapProperty", []string{"IntProperty", "IntProperty"}, 0, 2, 7, 10, 7, 20),
	))
	for key, value := range map[string]string{"A": "1", "A#2": "2", "A[1]": "3", "A#2#2": "4"} {
		if n := at(t, f, key); n.Value != value {
			t.Errorf("%s: %q, esperava %q", key, n.Value, value)
		}
	}
	if err := f.Set([]string{"M", "7#2"}, "99"); err != nil {
		t.Fatal(err)
	}
	if a, b := at(t, f, "M", "7"), at(t, f, "M", "7#2"); a.Value != "10" || b.Value != "99" {
		t.Errorf("%q e %q", a.Value, b.Value)
	}
}

// Até a 5.3, o save não diz o que há dentro de um mapa ou conjunto.
func TestUntypedContainers(t *testing.T) {
	guid := make([]byte, 16)
	guid[0] = 7
	entry := pack(prop("Xp", "IntProperty", nil, 9), "None")
	f := mustParse(t, file(
		prop("ByGuid", "MapProperty", []string{"StructProperty", "StructProperty"}, 0, 1, guid, entry),
		prop("ByStruct", "MapProperty", []string{"StructProperty", "IntProperty"}, 0, 1, entry, 5),
		prop("ByByte", "MapProperty", []string{"ByteProperty", "ByteProperty"}, 0, 2, []byte{1, 2, 3, 4}),
		prop("ByEnum", "MapProperty", []string{"ByteProperty", "IntProperty"}, 0, 1, "E::A", 6),
		prop("Enums", "ArrayProperty", []string{"ByteProperty"}, 1, "E::A"),
		prop("Set", "SetProperty", []string{"NameProperty"}, 0, 2, "a", "b"),
	))
	for _, c := range []struct {
		path  []string
		value string
	}{
		{[]string{"ByGuid", "00000007-0000-0000-0000-000000000000", "Xp"}, "9"},
		{[]string{"ByStruct", "0", "Key", "Xp"}, "9"},
		{[]string{"ByStruct", "0", "Value"}, "5"},
		{[]string{"ByByte", "3"}, "4"},
		{[]string{"ByEnum", "E::A"}, "6"},
		{[]string{"Enums", "0"}, "E::A"},
	} {
		if n := at(t, f, c.path...); n.Value != c.value {
			t.Errorf("%v: %+v", c.path, n)
		}
	}
	for path, value := range map[string]string{
		"ByStruct/0/Key/Xp": "1", // a chave poderia repetir outra
		"Set/0":             "b",
		"Enums/0":           "", // os elementos passariam a parecer números
	} {
		before := slices.Clone(f.Bytes())
		if f.Set(strings.Split(path, "/"), value) == nil || !bytes.Equal(f.Bytes(), before) {
			t.Errorf("%s aceitou %q", path, value)
		}
	}
}

// Antes da 4.12 as propriedades não têm o byte do GUID, e o vetor de estruturas
// não repete o tipo.
func TestOldEngine(t *testing.T) {
	bare := func(name, typ string, extra []byte, body ...any) []byte {
		data := pack(body...)
		return pack(name, typ, len(data), 0, extra, data)
	}
	gold := func(n int) []byte { return bare("Gold", "IntProperty", nil, n) }
	build := func(n int) []byte {
		return pack([]byte("GVAS"), 1, 482, uint16(4), uint16(9), uint16(0), 0, "", "Save", bare("Alive", "BoolProperty", []byte{1}),
			bare("Bag", "ArrayProperty", pack("StructProperty"), 2, gold(1), "None", gold(n), "None"), "None", 0)
	}
	f := mustParse(t, build(2))
	if n := at(t, f, "Alive"); n.Kind != "bool" || n.Value != "true" {
		t.Errorf("%+v", n)
	}
	if err := f.Set([]string{"Bag", "1", "Gold"}, "77"); err != nil || !bytes.Equal(f.Bytes(), build(77)) {
		t.Error(err)
	}
}

func TestDamagedFilesAreRefused(t *testing.T) {
	good := file(prop("Gold", "IntProperty", nil, 1))
	for n := range good {
		if _, err := Parse(good[:n]); err == nil {
			t.Fatalf("abriu com %d dos %d bytes", n, len(good))
		}
	}
	size := prop("Gold", "IntProperty", nil, 1)
	binary.LittleEndian.PutUint32(size[len(pack("Gold", "IntProperty")):], 1<<30)
	extension := pack([]byte("GVAS"), 3, 522, 1012, uint16(5), uint16(4), uint16(0), 0, "", 3, 0, "Save", byte(0),
		"Gold", "IntProperty", 0, 4, byte(4), byte(0), 1, "None", 0)
	for name, data := range map[string][]byte{
		"tamanho maior que o arquivo": file(size),
		"nome sem zero no fim":        file(pack(4, []byte("Gold"))),
		"extensão da UE5":             extension,
		"sem None":                    good[:len(good)-13],
	} {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: abriu", name)
		}
	}
	extra := append(slices.Clone(good), "dados do jogo"...)
	f := mustParse(t, extra)
	if n := at(t, f, "(dados no fim do arquivo)"); !n.ReadOnly || !bytes.Equal(f.Bytes(), extra) {
		t.Errorf("%+v", n)
	}
}

func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestHostileCountsAndSizes(t *testing.T) {
	const huge = math.MaxInt32
	none := pack("None")
	deep := none
	for range 5000 {
		deep = pack(prop("A", "StructProperty", []string{"S"}, deep), "None")
	}
	tree := bytes.Repeat(pack("ArrayProperty", 1), 5000)
	for name, data := range map[string][]byte{
		"texto":        file(prop("A", "StrProperty", nil, huge)),
		"texto UTF-16": file(prop("A", "StrProperty", nil, math.MinInt32)),
		"vetor":        file(prop("A", "ArrayProperty", []string{"IntProperty"}, -1, 1)),
		"estruturas":   file(prop("A", "ArrayProperty", []string{"StructProperty"}, huge, prop("A", "StructProperty", []string{"S"}, none))),
		"mapa":         file(prop("A", "MapProperty", []string{"IntProperty", "IntProperty"}, 0, huge, 1, 1)),
		"etiquetas":    file(prop("A", "StructProperty", []string{"GameplayTagContainer"}, huge)),
		"aninhamento":  file(deep),
		"módulos":      pack([]byte("GVAS"), 2, 522, uint16(4), uint16(27), uint16(2), 0, "", 3, huge),
		"tipo da 5.4":  pack([]byte("GVAS"), 3, 522, 1012, uint16(5), uint16(4), uint16(0), 0, "", 3, 0, "Save", byte(0), "A", tree),
	} {
		var f *File
		var err error
		if used := allocated(func() { f, err = Parse(data) }); used > 1<<20 {
			t.Errorf("%s: %d KiB pedidos para %d bytes", name, used>>10, len(data))
		}
		if err == nil && !bytes.Equal(f.Bytes(), data) {
			t.Errorf("%s: o arquivo mudou", name)
		}
	}
}

func TestTooManyValuesAreRefused(t *testing.T) {
	const n = maxValues + 1
	list := func(typ string, item []byte) []byte {
		return file(prop("A", "ArrayProperty", []string{typ}, n, bytes.Repeat(item, n)))
	}
	for name, data := range map[string][]byte{
		"textos":     list("StrProperty", pack("")),
		"estruturas": file(structs("A", "S", slices.Repeat([][]byte{pack("None")}, n)...)),
		"mapa":       file(prop("A", "MapProperty", []string{"BoolProperty", "BoolProperty"}, 0, n, bytes.Repeat([]byte{1}, 2*n))),
		"etiquetas":  file(prop("A", "StructProperty", []string{"GameplayTagContainer"}, n, bytes.Repeat(pack(""), n))),
		"descartada": file(prop("A", "StructProperty", []string{"S"}, prop("B", "ArrayProperty", []string{"StrProperty"}, n, bytes.Repeat(pack(""), n)), "None")),
	} {
		if _, err := Parse(data); !errors.Is(err, errTooMany) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Cada posição mostrada custa dezenas de bytes, e um vetor de bytes de um save
// costuma ser uma imagem.
func TestLargeArraysAreNotListed(t *testing.T) {
	blob := prop("Blob", "ArrayProperty", []string{"ByteProperty"}, maxListed, make([]byte, maxListed))
	f := mustParse(t, file(bytes.Repeat(blob, 100)))
	nodes, err := f.Children(nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, n := range nodes {
		listed += n.Children
	}
	if listed != maxShown {
		t.Errorf("%d posições mostradas, esperava %d", listed, maxShown)
	}
	one := mustParse(t, file(prop("A", "ArrayProperty", []string{"IntProperty"}, maxListed+1, make([]byte, 4*(maxListed+1)))))
	if n := at(t, one, "A"); !n.ReadOnly || n.Value != "(262148 bytes)" {
		t.Errorf("%+v", n)
	}
}

func TestRepeatedNamesAreStoredOnce(t *testing.T) {
	name, typ := strings.Repeat("n", 1<<16), strings.Repeat("t", 1<<16)
	items := slices.Repeat([][]byte{pack(prop(name, "StructProperty", []string{typ}, "None"), "None")}, 200)
	data := file(structs("A", "S", items...))
	if used := allocated(func() { mustParse(t, data) }); used > 40<<20 {
		t.Errorf("%d MiB pedidos para %d MiB", used>>20, len(data)>>20)
	}
}

func TestWrappedByTheGame(t *testing.T) {
	for data, want := range map[string]bool{
		"\x10\x00\x00\x00\x08\x00\x00\x00PlZ1x\x9c": true,
		"HEADGVAS\x02\x00\x00\x00":                  true,
		"PlZ":                                       false,
		"":                                          false,
		"um texto qualquer":                         false,
	} {
		if Wrapped([]byte(data)) != want {
			t.Errorf("%q", data)
		}
	}
	if HasHeader([]byte("GVAS = 1\nx = 2")) {
		t.Error("um texto não é um GVAS")
	}
}

func TestTypeLabels(t *testing.T) {
	f := mustParse(t, file(
		prop("Pos", "ArrayProperty", []string{"StructProperty"}, 1, prop("Pos", "StructProperty", []string{"Vector"}, 1, 2, 3)),
		prop("Ints", "ArrayProperty", []string{"IntProperty"}, 1, 5),
		prop("Kind", "EnumProperty", []string{"EKind"}, "EKind::A"),
	))
	var got []string
	for _, path := range [][]string{{"Pos"}, {"Pos", "0"}, {"Pos", "0", "X"}, {"Ints", "0"}, {"Kind"}} {
		got = append(got, at(t, f, path...).Type)
	}
	want := []string{"ArrayProperty<StructProperty<Vector>>", "StructProperty<Vector>", "FloatProperty", "IntProperty", "EnumProperty<EKind>"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

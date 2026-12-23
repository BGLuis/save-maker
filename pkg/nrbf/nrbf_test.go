package nrbf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// stream monta uma mensagem com o objeto 1 na raiz. int32 e byte são escritos
// como estão e string, com o prefixo de tamanho.
func stream(parts ...any) []byte {
	out := pack(byte(recHeader), int32(1), int32(-1), int32(1), int32(0))
	return append(append(out, pack(parts...)...), recEnd)
}

func pack(parts ...any) (out []byte) {
	for _, p := range parts {
		switch v := p.(type) {
		case byte:
			out = append(out, v)
		case int32:
			out = binary.LittleEndian.AppendUint32(out, uint32(v))
		case string:
			out = appendText(out, v)
		case []byte:
			out = append(out, v...)
		default:
			panic(fmt.Sprintf("%T", p))
		}
	}
	return out
}

// classOf descreve uma classe com campos de tipo Object.
func classOf(id int32, name string, fields ...string) []byte {
	out := pack(byte(recSystemClass), id, name, int32(len(fields)))
	for _, f := range fields {
		out = append(out, pack(f)...)
	}
	return append(out, bytes.Repeat([]byte{2}, len(fields))...)
}

func ref(id int32) []byte { return pack(byte(recReference), id) }

func children(t *testing.T, data []byte, path ...string) []Node {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := f.Children(path)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

// Um arquivo minúsculo pode declarar bilhões de valores. O teste falharia por
// falta de memória se a contagem fosse aceita.
func TestForgedSizes(t *testing.T) {
	const huge = int32(0x7FFFFFFF)
	nested := []byte{}
	for id := range int32(100_000) {
		nested = append(nested, pack(byte(recArrayOfObject), id+1, int32(1))...)
	}
	for name, data := range map[string][]byte{
		"vetor de números":       stream(byte(recArrayOfPrimitive), int32(1), huge, byte(primInt64)),
		"vetor de textos":        stream(byte(recArrayOfString), int32(1), huge),
		"tamanho negativo":       stream(byte(recArrayOfObject), int32(1), int32(-1)),
		"nulos demais":           stream(byte(recArrayOfObject), int32(1), huge, byte(recNulls), huge),
		"nulos além do vetor":    stream(byte(recArrayOfObject), int32(1), int32(2), byte(recNulls256), byte(3)),
		"nulos negativos":        stream(byte(recArrayOfObject), int32(1), int32(2), byte(recNulls), int32(-1)),
		"dimensões que estouram": stream(byte(recBinaryArray), int32(1), byte(2), int32(3), huge, huge, huge, byte(0), byte(primByte)),
		"dimensões demais":       stream(byte(recBinaryArray), int32(1), byte(2), huge),
		"campos":                 stream(byte(recSystemClass), int32(1), "A", huge),
		"texto":                  stream(byte(recString), int32(1), []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x07}),
		"prefixo de texto":       stream(byte(recString), int32(1), []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x01}),
		"char[]":                 stream(byte(recArrayOfPrimitive), int32(1), huge, byte(primChar), []byte("ab")),
		"aninhamento":            stream(nested),
		"referência":             stream(classOf(1, "A", "a"), ref(9)),
		"raiz":                   stream(byte(recString), int32(2), "a"),
		"id repetido":            stream(byte(recString), int32(1), "a", byte(recString), int32(1), "b"),
		"classe não descrita":    stream(byte(recClassWithID), int32(1), int32(5)),
		"classe sem tipos":       stream(byte(recSystemClassBare), int32(1), "A", int32(0)),
		"chamada remota":         stream(byte(recMethodCall), int32(0)),
	} {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: deveria falhar", name)
		}
	}
}

// 60 níveis em que cada objeto aponta duas vezes para o seguinte, e o último para
// o primeiro, têm 2^60 caminhos e um ciclo.
func TestSharedObjectsDoNotExplode(t *testing.T) {
	parts := []any{classOf(1, "N", "a", "b"), ref(2), ref(2)}
	for id := int32(2); id <= 60; id++ {
		parts = append(parts, byte(recClassWithID), id, int32(1), ref(id%60+1), ref(id%60+1))
	}
	f, err := Parse(stream(parts...))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	var walk func(path []string)
	walk = func(path []string) {
		nodes, err := f.Children(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range nodes {
			if total++; n.Kind == "object" {
				walk(append(slices.Clone(path), n.Key))
			}
		}
	}
	walk(nil)
	if total != 120 {
		t.Errorf("%d nós na árvore, esperava 2 por objeto", total)
	}
	if n := children(t, f.Bytes(), "a"); n[1].Value != "→ a.a" || !n[1].ReadOnly {
		t.Errorf("segunda posição do mesmo objeto: %+v", n[1])
	}
}

// Uma referência de 5 bytes repete na tela um texto de qualquer tamanho.
func TestRepeatedTextIsBounded(t *testing.T) {
	const n = 1000
	refs := bytes.Repeat(ref(2), n-1)
	text := strings.Repeat("a", maxText/n+1000)
	if _, err := Parse(stream(byte(recArrayOfObject), int32(1), int32(n), byte(recString), int32(2), text, refs)); err == nil {
		t.Error("a árvore teria mais de 256 MiB de texto")
	}
}

// allocated mede a memória pedida por fn, inclusive a que já foi liberada.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// O limite precisa valer antes de copiar as chaves, e não depois.
func TestRepeatedDictionaryKeysAreBounded(t *testing.T) {
	const n = 2000
	parts := []any{
		classOf(1, "System.Collections.Generic.Dictionary`2[A,B]", "KeyValuePairs"), byte(recArrayOfObject), int32(2), int32(n),
		classOf(3, "P", "key", "value"), byte(recString), int32(4), strings.Repeat("a", 1<<20), byte(recNull),
	}
	for id := range int32(n - 1) {
		parts = append(parts, byte(recClassWithID), id+5, int32(3), ref(4), byte(recNull))
	}
	data := stream(parts...)
	var err error
	if used := allocated(func() { _, err = Parse(data) }); err != errTooMuchText || used > 2*maxText {
		t.Errorf("%d MiB pedidos antes de recusar (%v)", used>>20, err)
	}
}

// Um dicionário que não pode ser aberto como tal não pode custar a cópia das chaves.
func TestAbandonedDictionariesCopyNothing(t *testing.T) {
	const dicts, pairs = 4, 50
	id := int32(4)
	parts := []any{byte(recArrayOfObject), int32(1), int32(dicts + 1), byte(recString), int32(2), strings.Repeat("a", 1<<20)}
	for d := range int32(dicts) {
		dict, array := id+1, id+2
		if id += 2; d == 0 {
			parts = append(parts, classOf(3, "System.Collections.Generic.Dictionary`2[A,B]", "KeyValuePairs"))
		} else {
			parts = append(parts, byte(recClassWithID), dict, int32(3))
		}
		parts = append(parts, byte(recArrayOfObject), array, int32(pairs))
		for p := range pairs {
			key := ref(2)
			if p == pairs-1 {
				key = []byte{recNull}
			}
			if d == 0 && p == 0 {
				parts = append(parts, classOf(4, "P", "key", "value"), key, byte(recNull))
				continue
			}
			id++
			parts = append(parts, byte(recClassWithID), id, int32(4), key, byte(recNull))
		}
	}
	data := stream(parts...)
	var f *File
	var err error
	if used := allocated(func() { f, err = Parse(data) }); err != nil || used > 64<<20 {
		t.Fatalf("%d MiB pedidos (%v)", used>>20, err)
	}
	if n, err := f.Children([]string{"1"}); err != nil || len(n) != 1 || n[0].Key != "KeyValuePairs" {
		t.Errorf("o dicionário deveria aparecer como objeto comum: %+v (%v)", n, err)
	}
}

func TestTooManyValuesAreRefused(t *testing.T) {
	refs := bytes.Repeat(ref(1), maxValues+1)
	loose := make([]byte, 0, 6*(maxValues+1))
	for id := range int32(maxValues + 1) {
		loose = append(loose, pack(byte(recString), id+1, "")...)
	}
	const fields = maxValues + 1
	for name, data := range map[string][]byte{
		"posições de um vetor": stream(byte(recArrayOfObject), int32(1), int32(maxValues+1), refs),
		"registros soltos":     stream(loose),
		"campos de uma classe": stream(byte(recSystemClass), int32(1), "A", int32(fields), make([]byte, 2*fields)),
	} {
		if _, err := Parse(data); err != errTooMany {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Um enum é compartilhado por referência, então o texto dele poderia se repetir
// em cada chave de um dicionário.
func TestLongDecimalIsRefused(t *testing.T) {
	decimal := func(text string) []byte {
		return stream(byte(recSystemClass), int32(1), "A", int32(1), "d", byte(binPrimitive), byte(primDecimal), text)
	}
	if _, err := Parse(decimal(strings.Repeat("1", 1<<20))); err == nil {
		t.Error("aceitou um decimal de 1 MiB")
	}
	const smallest = "-0.0000000000000000000000000001"
	if n := children(t, decimal(smallest)); n[0].Value != smallest {
		t.Errorf("%+v", n[0])
	}
}

func TestLongPathsAreCutBeforeCopying(t *testing.T) {
	const n = 2000
	for _, size := range []int{1, maxLabel - 1, maxLabel, maxLabel + 1, 1 << 20} {
		name := strings.Repeat("a", size)
		data := stream(classOf(1, "A", name), classOf(2, "B", "x", "y"), classOf(3, "C", "z"), byte(recNull),
			byte(recArrayOfObject), int32(4), int32(n), bytes.Repeat(ref(3), n))
		f, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		var nodes []Node
		if used := allocated(func() { nodes, err = f.Children([]string{name, "y"}) }); err != nil || used > 64<<20 {
			t.Fatalf("nome de %d bytes: %d MiB pedidos (%v)", size, used>>20, err)
		}
		want := "→ " + name + ".x"
		if len(name+".x") > maxLabel {
			want = "→ " + (name + ".x")[:maxLabel] + "…"
		}
		if nodes[0].Value != want {
			t.Errorf("nome de %d bytes: %.300q", size, nodes[0].Value)
		}
	}
}

func TestLinkedListStopsAtMaxDepth(t *testing.T) {
	parts := []any{classOf(1, "N", "n"), ref(2)}
	for id := int32(2); id < 5000; id++ {
		parts = append(parts, byte(recClassWithID), id, int32(1), ref(id+1))
	}
	parts = append(parts, byte(recClassWithID), int32(5000), int32(1), byte(recNull))
	path := slices.Repeat([]string{"n"}, maxDepth)
	if n := children(t, stream(parts...), path...); !n[0].ReadOnly || n[0].Kind != "string" {
		t.Errorf("além do limite: %+v", n[0])
	}
}

func TestMemberNamesStayUnique(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"<Gold>k__BackingField", "hp"}, []string{"Gold", "hp"}},
		{[]string{"Base+<Gold>k__BackingField"}, []string{"Base+Gold"}},
		{[]string{"<Gold>k__BackingField", "Gold"}, []string{"<Gold>k__BackingField", "Gold"}},
		{[]string{"a", "a", "a#2", "a"}, []string{"a", "a#2", "a#2#2", "a#3"}},
	} {
		if got := memberNames(slices.Clone(c.in)).keys; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %q, esperava %q", c.in, got, c.want)
		}
	}
}

// O jogo pode chamar Serialize várias vezes no mesmo arquivo e gravar um save
// menor por cima de um maior, deixando a sobra no fim.
func TestSeveralMessagesAndLeftovers(t *testing.T) {
	first, second := stream(byte(recString), int32(1), "a"), stream(classOf(1, "A", "x"), byte(recString), int32(2), "b")
	leftover := second[:len(second)-3]
	f, err := Parse(slices.Concat(first, second, leftover))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set([]string{"1", "x"}, "novo"); err != nil {
		t.Fatal(err)
	}
	want := slices.Concat(first, stream(classOf(1, "A", "x"), byte(recString), int32(2), "novo"), leftover)
	if !bytes.Equal(f.Bytes(), want) {
		t.Errorf("got  %q\nwant %q", f.Bytes(), want)
	}
	if err := f.Set([]string{"0"}, "c"); err != nil {
		t.Fatal(err)
	}
	if n := children(t, f.Bytes()); n[0].Value != "c" || n[1].Kind != "object" {
		t.Errorf("got %+v", n)
	}
}

// O List só vira vetor se o vetor interno for só dele; senão os mesmos valores
// seriam repetidos por lista.
func TestListsSharingAnArray(t *testing.T) {
	list := func(id int32) []byte {
		return pack(byte(recSystemClass), id, "System.Collections.Generic.List`1[[System.Int32]]", int32(2), "_items", "_size",
			byte(binPrimitiveArray), byte(binPrimitive), byte(primInt32), byte(primInt32), ref(4), int32(2))
	}
	data := stream(classOf(1, "A", "x", "y"), ref(2), ref(3), list(2), list(3),
		byte(recArrayOfPrimitive), int32(4), int32(3), byte(primInt32), int32(7), int32(8), int32(0))
	if n := children(t, data); n[0].Kind != "array" || n[0].Children != 2 || n[1].Kind != "object" {
		t.Errorf("got %+v", n)
	}
	if n := children(t, data, "y"); n[0].Value != "→ x" {
		t.Errorf("vetor repetido: %+v", n[0])
	}
}

func TestHeaderIsNotStolen(t *testing.T) {
	ok := stream(byte(recString), int32(1), "a")
	if !HasHeader(ok) {
		t.Error("não reconheceu o cabeçalho")
	}
	for name, data := range map[string][]byte{
		"zeros": make([]byte, 64), "curto": ok[:headerSize], "json": []byte(`{"a":"bbbbbbbbbbbbbbbbbbbbbbb"}`),
		"versão 2": append(pack(byte(0), int32(1), int32(-1), int32(2), int32(0)), 12),
		"registro": append(pack(byte(0), int32(1), int32(-1), int32(1), int32(0)), 99),
	} {
		if HasHeader(data) {
			t.Errorf("%s: tomado por NRBF", name)
		}
	}
}

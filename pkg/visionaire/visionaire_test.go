package visionaire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "grava de novo os saves sintéticos")

// Os saves de exemplo são sintéticos: não se conhece a licença dos que a Daedalic
// publica, com os quais o formato foi conferido.
const samples = "../save/testdata/visionaire/"

type condition struct {
	name string
	on   byte
}

type value struct {
	name   string
	number int32
	text   string
	float  float32
}

type synthetic struct {
	conditions []condition
	values     []value
	float      bool // campo 0x325, visto só no Visionaire 5
}

var v4 = synthetic{
	conditions: []condition{{"1001_porta_aberta", 0}, {"tem_chave", 1}, {"- Seção -", 0}, {"tem_chave", 0}, {"tem_chave (2)", 1}, {"", 0}, {"falou com João", 1}},
	values:     []value{{name: "GameVersion", number: -1, text: "1.0.0"}, {name: "moedas", number: 150}, {name: "volume", number: 41}, {name: "volume", number: 98}, {name: "herói", number: 0, text: "Zé"}},
}

var v5 = synthetic{
	conditions: v4.conditions,
	values:     []value{{"GameVersion", -1, "5.0.0", -1}, {"moedas", 150, "", -1}, {"volume", 41, "", 41}, {"escala", 2, "", 2.5}},
	float:      true,
}

func u32(v int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(v)) }

func text(s string) []byte {
	if s == "" {
		return u32(0)
	}
	return slices.Concat(u32(len(s)+1), []byte(s), []byte{0})
}

// tags monta um nó do esquema: a etiqueta, a quantidade de filhos e os filhos.
func tags(tag uint16, children ...[]byte) []byte {
	out := binary.LittleEndian.AppendUint16(nil, tag)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(children)))
	return append(out, bytes.Join(children, nil)...)
}

func fields(list ...uint16) [][]byte {
	var out [][]byte
	for _, f := range list {
		out = append(out, tags(f))
	}
	return out
}

func table(count int, records ...[]byte) []byte {
	return slices.Concat([]byte(mark), u32(count), bytes.Join(records, nil))
}

func (s synthetic) valueFields() []uint16 {
	if s.float {
		return append(slices.Clone(valueFields), fieldFloat)
	}
	return valueFields
}

func (s synthetic) schema() []byte {
	return tags(tagRoot, tags(0x35), tags(0x36), tags(0x11), tags(0x74, fields(0x219, 0xF4)...),
		tags(0x69, tags(0x94, fields(0xC, 0xD)...)),
		tags(tagConditions, tags(0xC0, fields(conditionFields...)...)),
		tags(0x71, tags(0xC9, fields(0xC, 0xD)...)),
		tags(tagValues, tags(0x147, fields(s.valueFields()...)...)),
		tags(0x2C0, tags(0x2C1, fields(0xC)...)))
}

func (s synthetic) conditionTable() []byte {
	var out [][]byte
	for i, c := range s.conditions {
		out = append(out, slices.Concat(text(c.name), u32(i), u32(4), u32(-1), []byte{c.on}))
	}
	return table(len(out), out...)
}

func (s synthetic) valueTable() []byte {
	var out [][]byte
	for i, v := range s.values {
		r := slices.Concat(text(v.name), u32(i), u32(0), u32(-1), u32(int(v.number)), text(v.text))
		if s.float {
			r = append(r, u32(int(math.Float32bits(v.float)))...)
		}
		out = append(out, r)
	}
	return table(len(out), out...)
}

// wrap põe o conteúdo depois do índice cifrado, e a miniatura depois dele.
func wrap(content []byte) []byte {
	index := bytes.Repeat([]byte{0xA5}, 38)
	return slices.Concat([]byte("VIS3\x00\x00\x00\x02"), index, []byte("VBIN\xC4\x26\x00\x00"),
		u32(len(content)), u32(len(content)), content, []byte("RIFF\x04\x00\x00\x00WEBP"))
}

func (s synthetic) build() []byte {
	return wrap(slices.Concat(s.schema(), u32(-1), u32(204), []byte("dados do jogo"),
		table(1, text("Cena"), u32(1)), s.conditionTable(), table(0), s.valueTable(), table(0)))
}

func sampleFiles() map[string]synthetic {
	return map[string]synthetic{"savegame01.dat": v4, "savegame02.dat": v5}
}

func TestSamplesAreWhatThisFileBuilds(t *testing.T) {
	for name, s := range sampleFiles() {
		if *update {
			if err := os.WriteFile(samples+name, s.build(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := os.ReadFile(samples + name)
		if err != nil || !bytes.Equal(raw, s.build()) {
			t.Errorf("%s não é o que o teste monta (%v); refaça com go test ./pkg/visionaire -update", name, err)
		}
	}
}

func mustParse(t *testing.T, data []byte) *File {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestReadsBothVersions(t *testing.T) {
	for name, s := range sampleFiles() {
		f := mustParse(t, s.build())
		if len(f.Conditions) != len(s.conditions) || len(f.Values) != len(s.values) || f.HasFloat != s.float {
			t.Fatalf("%s: %d condições, %d valores, float %v", name, len(f.Conditions), len(f.Values), f.HasFloat)
		}
		for i, c := range s.conditions {
			if r := f.Conditions[i]; r.Name != c.name || f.On(r) != (c.on == 1) {
				t.Errorf("%s: condição %d: %q %v", name, i, r.Name, f.On(r))
			}
		}
		for i, v := range s.values {
			r := f.Values[i]
			if r.Name != v.name || f.Number(r) != v.number || f.Text(r) != v.text || s.float && f.Float(r) != v.float {
				t.Errorf("%s: valor %d: %q %d %q", name, i, r.Name, f.Number(r), f.Text(r))
			}
		}
	}
}

// Só a marca separa as tabelas, e ela também é um inteiro que a pessoa pode digitar.
func TestMarkInsideAValueIsNotATable(t *testing.T) {
	f := mustParse(t, v4.build())
	f.SetNumber(f.Values[1], 0x06054AB5)
	if !bytes.Contains(f.Bytes()[bytes.Index(f.Bytes(), []byte("moedas")):], []byte("\xFF\xFF\xFF\xFF"+mark)) {
		t.Fatal("o teste deveria pôr a marca dentro do valor")
	}
	again := mustParse(t, f.Bytes())
	if again.Number(again.Values[1]) != 0x06054AB5 || len(again.Values) != len(v4.values) {
		t.Error("a marca dentro de um valor foi lida como o início de outra tabela")
	}
}

// Quem guardou os bytes para desfazer não pode vê-los mudar.
func TestEditsDoNotTouchEarlierBytes(t *testing.T) {
	raw := v5.build()
	f := mustParse(t, raw)
	before := f.Bytes()
	f.SetOn(f.Conditions[0], true)
	f.SetNumber(f.Values[0], 7)
	if !bytes.Equal(before, v5.build()) || !f.On(f.Conditions[0]) || f.Number(f.Values[0]) != 7 {
		t.Error("a edição mudou os bytes já entregues ou não foi feita")
	}
}

func TestRefusesWhatDoesNotAddUp(t *testing.T) {
	content := func(schema []byte, tables ...[]byte) []byte { return wrap(append(schema, bytes.Join(tables, nil)...)) }
	conditions, values, empty := v4.conditionTable(), v4.valueTable(), table(0)
	good := [][]byte{empty, conditions, empty, values, empty}
	if _, err := Parse(content(v4.schema(), good...)); err != nil {
		t.Fatal(err)
	}
	with := func(i int, table []byte) []byte {
		tables := slices.Clone(good)
		tables[i] = table
		return content(v4.schema(), tables...)
	}
	count := func(table []byte, n int) []byte { return slices.Concat(table[:4], u32(n), table[8:]) }
	only := func(tables ...[]byte) []byte { return tags(tagRoot, tables...) }
	conditionTags := tags(tagConditions, tags(0xC0, fields(conditionFields...)...))
	valueTags := tags(tagValues, tags(0x147, fields(valueFields...)...))
	sized := content(v4.schema(), good...)
	for name, data := range map[string][]byte{
		"condições a mais":         with(1, count(conditions, len(v4.conditions)+1)),
		"condições a menos":        with(1, count(conditions, len(v4.conditions)-1)),
		"quantidade enorme":        with(1, count(conditions, -1)),
		"valores a mais":           with(3, count(values, len(v4.values)+1)),
		"valores a menos":          with(3, count(values, len(v4.values)-1)),
		"sobra depois dos valores": with(3, append(slices.Clone(values), 0)),
		"bool que não é 0 nem 1":   with(1, table(1, text("a"), u32(1), u32(1), u32(-1), []byte{2})),
		"texto sem o nulo":         with(1, table(1, u32(1), []byte("a"), u32(1), u32(1), u32(-1), []byte{1})),
		"texto maior que o save":   with(1, table(1, u32(-1), []byte("a"), u32(1), u32(1), u32(-1), []byte{1})),
		"tabela a menos":           content(v4.schema(), good[:4]...),
		"tabela a mais":            content(v4.schema(), append(slices.Clone(good), empty)...),
		"sem as tabelas":           content(v4.schema()),
		"campo desconhecido": content(only(tags(tagConditions, tags(0xC0, fields(append(slices.Clone(conditionFields), 0x999)...)...)), valueTags),
			conditions, values),
		"condições repetidas": content(only(conditionTags, conditionTags, valueTags), conditions, conditions, values),
		"sem os valores":      content(only(conditionTags), conditions),
		// Sem a conferência, o resto do arquivo ainda seria lido até o fim.
		"tamanhos diferentes": slices.Concat(sized[:0x3A], u32(1), sized[0x3E:]),
		"campo com subcampos": bytes.Replace(sized, tags(0x94, fields(0xC, 0xD)...), append(tags(0x94, fields(0xC, 0xD)...)[:10], 1, 0), 1),
		"raiz de outro tipo":  content(append([]byte{0x65, 0}, v4.schema()[2:]...), good...),
		"sétimo campo que não é o decimal": content(only(conditionTags, tags(tagValues, tags(0x147, fields(append(slices.Clone(valueFields), 0x326)...)...))),
			conditions, v5.valueTable()),
		// Juntos, os campos dos dois registros são os de uma condição.
		"condições com dois registros": content(only(tags(tagConditions, tags(0xC0, fields(conditionFields[:3]...)...), tags(0xC1, fields(conditionFields[3:]...)...)), valueTags),
			conditions, values),
	} {
		if _, err := Parse(data); err == nil || errors.Is(err, ErrEncrypted) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Os dados do jogo não têm marca, mesmo que tenham um campo só, como uma tabela tem
	// um registro só.
	if _, err := Parse(content(only(tags(0x74, fields(0x219)...), conditionTags, valueTags), conditions, values)); err != nil {
		t.Errorf("jogo com um campo: %v", err)
	}
	// Sem a tabela seguinte para conferir, vale o fim do conteúdo.
	if _, err := Parse(content(only(conditionTags, valueTags), conditions, values)); err != nil {
		t.Errorf("valores na última tabela: %v", err)
	}
	if _, err := Parse(content(only(conditionTags, valueTags), conditions, values, []byte{0})); err == nil {
		t.Error("sobra depois da última tabela")
	}
}

// O JSON exportado e as chaves da árvore precisam ser UTF-8.
func TestInvalidTextIsReplaced(t *testing.T) {
	f := mustParse(t, synthetic{conditions: []condition{{"Jo\xE3o", 1}}, values: []value{{name: "a", text: "\xE9"}}}.build())
	if name, text := f.Conditions[0].Name, f.Text(f.Values[0]); name != "Jo\uFFFDo" || text != "\uFFFD" {
		t.Errorf("%q %q", name, text)
	}
}

func TestTruncatedSavesFail(t *testing.T) {
	raw := v5.build()
	end := len(raw) - len("RIFF\x04\x00\x00\x00WEBP")
	for n := range end {
		if _, err := Parse(raw[:n]); err == nil {
			t.Fatalf("cortado em %d de %d bytes, abriu", n, len(raw))
		}
	}
}

func TestEncryptedContentHasItsOwnError(t *testing.T) {
	raw := v4.build()
	for i := 0x2E; i < len(raw); i++ {
		raw[i] ^= 0x59
	}
	if _, err := Parse(raw); err != ErrEncrypted {
		t.Errorf("%v", err)
	}
	// O bloco só fica em 0x2E quando o índice tem dois arquivos. Com outra quantidade,
	// não estar lá não prova que o conteúdo é cifrado.
	raw[7] = 3
	if _, err := Parse(raw); err != errIndex {
		t.Errorf("índice de três arquivos: %v", err)
	}
}

// Um arquivo comprimido de poucos KB pode chegar aqui com dezenas de MB.
func TestHostileSizesStayCheap(t *testing.T) {
	const size = 32 << 20
	record := slices.Concat(text(""), u32(0), u32(0), u32(0), []byte{0})
	n := size / len(record)
	manyRecords := wrap(slices.Concat(v4.schema(), table(0), table(n, bytes.Repeat(record, n)), table(0), table(0), table(0)))
	begin := time.Now()
	if _, err := Parse(manyRecords); err != errTooMany {
		t.Errorf("%d condições: %v", n, err)
	}
	const half = maxRecords/2 + 1
	valueRecord := slices.Concat(text(""), make([]byte, 16), text(""))
	both := wrap(slices.Concat(v4.schema(), table(0), table(half, bytes.Repeat(record, half)), table(0),
		table(half, bytes.Repeat(valueRecord, half)), table(0)))
	if _, err := Parse(both); err != errTooMany {
		t.Errorf("o limite vale para as duas tabelas somadas: %v", err)
	}
	for name, data := range map[string][]byte{
		"tabelas vazias":     wrap(slices.Concat(tags(tagRoot), bytes.Repeat([]byte(mark), size/4))),
		"esquema sem fim":    wrap(append([]byte{tagRoot, 0, 0xFF, 0xFF}, bytes.Repeat([]byte{0x69, 0, 0xFF, 0xFF}, size/4)...)),
		"esquema só com nós": wrap(append([]byte{tagRoot, 0, 0xFF, 0xFF, 0x69, 0, 0xFF, 0xFF}, make([]byte, 64)...)),
	} {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: abriu", name)
		}
	}
	if spent := time.Since(begin); spent > 10*time.Second {
		t.Errorf("levou %v", spent)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range sampleFiles() {
		f.Add(s.build())
	}
	f.Add([]byte(strings.Repeat("VIS3\x00", 20)))
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Parse(data)
		if err != nil {
			return
		}
		if !bytes.Equal(file.Bytes(), data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		for _, r := range file.Conditions {
			file.SetOn(r, !file.On(r))
		}
		for _, r := range file.Values {
			file.SetNumber(r, file.Number(r)+1)
			file.Text(r)
			if file.HasFloat {
				file.Float(r)
			}
		}
		again, err := Parse(file.Bytes())
		if err != nil || len(again.Conditions) != len(file.Conditions) || len(again.Values) != len(file.Values) {
			t.Fatalf("o arquivo editado não abre igual: %v", err)
		}
	})
}

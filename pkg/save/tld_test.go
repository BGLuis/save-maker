package save

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// O save é inventado, gerado por testdata/tld/gerar.py.
const tldSample = "testdata/tld/sandbox1"

var tldUnits = []string{"m_Dict", "global", "m_Inventory_Serialized", "m_SerializedItems", "1", "m_SerializedGear", "m_StackableItemSerialized", "m_UnitsProxy"}

func readTLD(t testing.TB) []byte {
	t.Helper()
	raw, err := os.ReadFile(tldSample)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func treeNode(t *testing.T, tree Tree, path ...string) Node {
	t.Helper()
	return nodeAt(t, &File{Doc: tree.(Document)}, path...)
}

// sectionsOf devolve o texto de m_Dict em raw e o JSON de cada seção dele.
func sectionsOf(t *testing.T, raw []byte) (packed, plain map[string]string, outer string) {
	t.Helper()
	text := unlzf(raw, maxLayer)
	v, err := ojson.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	dict := v.(*ojson.Object).Object("m_Dict")
	packed, plain, outer = map[string]string{}, map[string]string{}, string(text)
	for _, key := range dict.Keys() {
		s, _ := field(dict, key).(string)
		data, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		packed[key], plain[key] = s, string(unlzf(data, maxLayer))
		outer = strings.Replace(outer, s, "<"+key+">", 1)
	}
	return packed, plain, outer
}

func TestTLDOpensTheSectionsInTheTree(t *testing.T) {
	d := mustOpen(t, tldSample).Doc
	if d.Engine() != engineTLD || d.Container() != "lzf" || len(d.Missing()) != 6 {
		t.Fatalf("motor %q em %q, sem %v", d.Engine(), d.Container(), d.Missing())
	}
	tree := d.(Tree)
	for path, want := range map[string]Node{
		"m_DisplayName":                               {Kind: "string", Value: "Sobrevivência"},
		"m_Dict/boot":                                 {Kind: "object", Children: 2},
		"m_Dict/boot/m_SceneName":                     {Kind: "string", Value: "LakeRegion"},
		"m_Dict/info/m_Title":                         {Kind: "string", Value: "{sem fim"},
		"m_Dict/LakeRegion/m_Snow":                    {Kind: "array", Children: 2000},
		"m_Dict/global/m_Version":                     {Kind: "number", Value: "77"},
		strings.Join(tldUnits, "/"):                   {Kind: "number", Value: "12"},
		"m_Dict/global/m_LogSerialized":               {Kind: "object", Children: 2},
		"m_Dict/global/m_Condition_Serialized/m_Last": {Kind: "number", Value: "NaN"},
		"m_Dict/global/m_StoryManagerSerialized":      {Kind: "null", Value: "null", ReadOnly: true},
	} {
		keys := strings.Split(path, "/")
		want.Key = keys[len(keys)-1]
		for range 2 { // a segunda vez vem dos textos já abertos
			if got := treeNode(t, tree, keys...); got != want {
				t.Errorf("%s: %+v, esperava %+v", path, got, want)
			}
		}
	}
}

func TestTLDUntouchedSaveIsIdentical(t *testing.T) {
	raw := readTLD(t)
	f := mustOpen(t, tldSample)
	if out, _ := f.Doc.Bytes(); !bytes.Equal(out, raw) {
		t.Error("o save sem edição mudou")
	}
	mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode(tldUnits, "50") })
	if ok, err := f.Undo(); !ok || err != nil || f.Dirty() {
		t.Fatal("não desfez", err)
	}
	if out, _ := f.Doc.Bytes(); !bytes.Equal(out, raw) {
		t.Error("o save com a edição desfeita não é o original")
	}
	if ok, _ := f.Redo(); !ok || treeNode(t, f.Doc.(Tree), tldUnits...).Value != "50" {
		t.Error("não refez")
	}
}

// As outras seções são cenas e o inventário inteiro: reescrever qualquer uma por causa
// de um número arriscaria o que o usuário não tocou.
func TestTLDEditsOnlyTheChosenValue(t *testing.T) {
	packed, plain, outer := sectionsOf(t, readTLD(t))
	for _, c := range []struct {
		path             string
		value, old, next string
	}{
		{strings.Join(tldUnits, "/"), "50", `m_UnitsProxy\\\\\\\":12}`, `m_UnitsProxy\\\\\\\":50}`},
		{"m_Dict/global/m_Condition_Serialized/m_CurrentHPProxy", "100", `Proxy\":63.5`, `Proxy\":100.0`},
		{"m_Dict/global/m_Condition_Serialized/m_Last", "1.5", `NaN`, `1.5`},
		{"m_Dict/global/m_LogSerialized/m_Day", "4", `m_Day\":3`, `m_Day\":4`},
		{"m_Dict/global/m_LogSerialized/m_Note", `diz "oi" / ação`, `\"caf\\u00e9 / a\\u00e7\\u00e3o\"`, `\"diz \\\"oi\\\" / a\\u00e7\\u00e3o\"`},
	} {
		f := mustOpen(t, tldSample)
		path := strings.Split(c.path, "/")
		mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode(path, c.value) })
		out, err := f.Doc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		newPacked, newPlain, newOuter := sectionsOf(t, out)
		if newOuter != outer {
			t.Errorf("%s: mudou fora das seções", c.path)
		}
		for key := range packed {
			if key != "global" && newPacked[key] != packed[key] {
				t.Errorf("%s: a seção %s mudou", c.path, key)
			}
		}
		if n := strings.Count(plain["global"], c.old); n != 1 {
			t.Fatalf("%s: %q aparece %d vezes", c.path, c.old, n)
		}
		if want := strings.Replace(plain["global"], c.old, c.next, 1); newPlain["global"] != want {
			t.Errorf("%s:\n got %s\nwant %s", c.path, newPlain["global"], want)
		}
	}
}

func TestTLDSavesAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sandbox1")
	if err := os.WriteFile(path, readTLD(t), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode(tldUnits, "50") })
	mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode([]string{"m_DisplayName"}, "Outra") })
	f = saveAndReopen(t, f)
	tree := f.Doc.(Tree)
	if f.Doc.Engine() != engineTLD || treeNode(t, tree, tldUnits...).Value != "50" || treeNode(t, tree, "m_DisplayName").Value != "Outra" {
		t.Errorf("reaberto como %q", f.Doc.Engine())
	}
}

// Um valor que o tipo do campo não aceita faria o jogo recusar o save inteiro.
func TestTLDRefusesWhatTheGameCannotRead(t *testing.T) {
	version, hp := []string{"m_Dict", "global", "m_Version"}, []string{"m_Dict", "global", "m_Condition_Serialized", "m_CurrentHPProxy"}
	gameID, story := []string{"m_GameId"}, []string{"m_Dict", "global", "m_StoryManagerSerialized"}
	raw := readTLD(t)
	for _, c := range []struct {
		path  []string
		value string
		ok    bool
	}{
		{version, "78", true}, {version, " 78 ", true}, {version, "78.5", false}, {version, "1e2", false}, {version, "3000000000", false},
		{version, "007", false}, {version, "", false}, {version, "abc", false},
		{gameID, "4294967295", true}, {gameID, "4294967296", false}, {gameID, "-1", false},
		{hp, "100", true}, {hp, "1e2", true}, {hp, "1e39", false}, {hp, "1e999", false}, {hp, "NaN", false}, {hp, "", false},
		{append(hp[:3:3], "m_Last"), "NaN", true}, {append(hp[:3:3], "m_Last"), "Infinity", false},
		{append(hp[:3:3], "m_NeverDieProxy"), "true", true}, {append(hp[:3:3], "m_NeverDieProxy"), "2", false},
		{story, "x", false}, {hp[:3], "{}", false}, {hp[:2], "x", false}, {hp[:1], "x", false}, {nil, "x", false},
		{append(hp[:3:3], "nada"), "1", false}, {append(hp[:4:4], "nada"), "1", false}, {append(hp[:3:3], "m_CurrentHPProxy", "0"), "1", false},
	} {
		d := mustOpen(t, tldSample).Doc
		check := d.(Tree).CheckNode(c.path, c.value)
		if out, _ := d.Bytes(); !bytes.Equal(out, raw) {
			t.Fatalf("%v: conferir %q mudou o save", c.path, c.value)
		}
		set := d.(Tree).SetNode(c.path, c.value)
		if (check == nil) != c.ok || (set == nil) != c.ok || !c.ok && check.Error() != set.Error() {
			t.Errorf("%v com %q: %v, %v", c.path, c.value, check, set)
		}
		if out, _ := d.Bytes(); !c.ok && !bytes.Equal(out, raw) {
			t.Errorf("%v: %q foi recusado, mas mudou o save", c.path, c.value)
		}
	}
}

func TestTLDNumberKeepsTheWidth(t *testing.T) {
	for _, c := range []struct {
		current, value string
		ok             bool
	}{
		{"-5000000000", "9223372036854775807", true}, {"5000000000", "-1", true}, {"5000000000", "9223372036854775808", false},
		{"18446744073709551615", "18446744073709551614", true}, {"18446744073709551615", "0", true},
		{"18446744073709551615", "-1", false}, {"18446744073709551615", "18446744073709551616", false},
		{"18446744073709551615", "+1", false}, {"18446744073709551615", "00018446744073709551614", false},
		{"-9223372036854775809", "-5", true}, {"-9223372036854775809", "9223372036854775808", false},
		{"5", "-2147483648", true}, {"5", "-2147483649", false}, {"5", "-05", false}, {"3000000000", "2147483648", true},
	} {
		if got, err := tldNumber(c.current, c.value); (err == nil) != c.ok || c.ok && got != c.value {
			t.Errorf("%s no lugar de %s: %q, %v", c.value, c.current, got, err)
		}
	}
}

// Quem volta ao valor antigo precisa ver o save como estava, sem uma mudança a gravar.
func TestTLDTypingTheOldValueBackRestoresTheSave(t *testing.T) {
	f := mustOpen(t, tldSample)
	for _, c := range []struct {
		value string
		dirty bool
	}{{"50", true}, {"12", false}} {
		mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode(tldUnits, c.value) })
		if f.Dirty() != c.dirty {
			t.Errorf("com %s: alterado %v", c.value, f.Dirty())
		}
	}
	if out, _ := f.Doc.Bytes(); !bytes.Equal(out, readTLD(t)) {
		t.Error("o save não voltou a ser o original")
	}
}

// O jogo pode ter escolhido escapes que este programa não usaria. Redigitar o valor não é
// uma mudança, mas uma grafia nova de um número ou de um texto que a árvore não abre é.
func TestTLDRetypingKeepsTheOriginalEscapes(t *testing.T) {
	deep := `{"a":` + strings.Repeat("[", maxTLDDepth) + `"\u0041"` + strings.Repeat("]", maxTLDDepth) + `}`
	global := `{"a":"caf\u00e9","b":"a\/b","n":"{\"c\":\"caf\\u00e9\",\"d\":\"\\/\"}","r":1,"r":1.50,"x":NaN,"deep":` + string(ojson.Marshal(deep)) + `}`
	for _, c := range []struct {
		path   string
		values []string
		same   bool
	}{
		{"a", []string{"x", "café"}, true}, {"b", []string{"x", "a/b"}, true},
		{"n/c", []string{"x", "café"}, true}, {"n/d", []string{"", "/"}, true}, {"r", []string{"2.0", "1.50"}, true},
		{"r", []string{"2.0", "1.5"}, false}, {"x", []string{"1.5"}, false},
		{"deep", []string{strings.Replace(deep, `\u0041`, "A", 1)}, false}, {"a", []string{`caf\u00e9`}, false},
	} {
		d := openPacked(t, `{"m_Dict":{"global":"`+packTLD(global)+`"}}`)
		before, _ := d.snapshot()
		for _, v := range c.values {
			if err := d.(Tree).SetNode(append([]string{"m_Dict", "global"}, strings.Split(c.path, "/")...), v); err != nil {
				t.Fatalf("%s: %v", c.path, err)
			}
		}
		if after, _ := d.snapshot(); bytes.Equal(before, after) != c.same {
			t.Errorf("%s com %.40q: save igual ao original deveria ser %v", c.path, c.values, c.same)
		}
	}
}

// Uma edição que a árvore não sabe comparar por dentro não pode ser tomada pelo valor
// antigo e descartada: a árvore mostra estes dois textos inteiros, porque passam do limite.
func TestTLDKeepsEditsOfTextsItDoesNotOpen(t *testing.T) {
	texts := `{"n":1}`
	for range maxTLDTexts {
		texts = `{"a":` + string(ojson.Marshal(texts)) + `}`
	}
	levels := maxTLDDepth - 3 // com m_Dict e global, o texto não cabe por um nível
	for name, global := range map[string]string{
		"nível": strings.Repeat(`{"a":`, levels) + `"{\"n\":1}"` + strings.Repeat("}", levels), "textos": texts,
		"vetores": `{"a":` + strings.Repeat("[", levels-1) + `"{\"n\":1}"` + strings.Repeat("]", levels-1) + `}`,
	} {
		tree := openPacked(t, `{"m_Dict":{"global":"`+packTLD(global)+`"}}`).(Tree)
		path := []string{"m_Dict", "global"}
		for n := treeNode(t, tree, path...); n.Kind != "string"; n = treeNode(t, tree, path...) {
			path = append(path, map[string]string{"object": "a", "array": "0"}[n.Kind])
		}
		if got := treeNode(t, tree, path...).Value; got != `{"n":1}` {
			t.Fatalf("%s: o texto foi aberto: %q", name, got)
		}
		if err := tree.SetNode(path, `{"n": 1}`); err != nil {
			t.Fatal(err)
		}
		if got := treeNode(t, tree, path...).Value; got != `{"n": 1}` {
			t.Errorf("%s: a edição foi descartada: %q", name, got)
		}
	}
}

// O que limita uma edição é a soma do que está no save. Uma soma que se afasta disso
// deixaria passar uma seção que não reabre.
func TestTLDTotalFollowsTheSave(t *testing.T) {
	list := func(n int) string { return packTLD(`[` + strings.Repeat("0,", n) + `0]`) }
	path := filepath.Join(t.TempDir(), "sandbox1")
	outer := `{"m_Dict":{"lista":"` + list(500) + `","global":"` + packTLD(`{"a":"x","n":NaN}`) + `","b":"` + packTLD(`{"a":"y"}`) + `"}}`
	if err := os.WriteFile(path, toLZF([]byte(outer)), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	check := func(what string) {
		t.Helper()
		d := f.Doc.(*tldDoc)
		want := 0
		for _, key := range []string{"lista", "global", "b"} {
			want += len(unlzf(unpackTLD(sectionText(d, key)), maxLayer))
		}
		if got := d.total(); got != want || len(d.sections) != 3 {
			t.Errorf("%s: %d bytes em %d seções, esperava %d", what, got, len(d.sections), want)
		}
	}
	check("ao abrir")
	for _, e := range [][]string{{"global/a", "mais texto"}, {"lista", list(9000)}, {"b/a", ""}, {"lista", "não é base64"}, {"lista", "QUJD"}, {"global/a", "x"}} {
		mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode(strings.Split("m_Dict/"+e[0], "/"), e[1]) })
		check(e[0])
	}
	if n := treeNode(t, f.Doc.(Tree), "m_Dict", "global", "n"); n.Kind != "number" {
		t.Errorf("o NaN virou %+v", n)
	}
	for _, step := range []func() (bool, error){f.Undo, f.Undo, f.Undo, f.Undo, f.Undo, f.Undo, f.Redo, f.Redo, f.Redo} {
		if ok, err := step(); !ok || err != nil {
			t.Fatal(ok, err)
		}
		check("desfazendo e refazendo")
	}
}

func sectionText(d *tldDoc, key string) string {
	text, _ := field(d.root.Object(tldSections), key).(string)
	return text
}

// O valor antigo volta com os escapes do jogo, que podem ocupar mais que os digitados. Sem
// espaço para eles, fica o que foi digitado.
func TestTLDChecksTheSizeThatIsWritten(t *testing.T) {
	letters := func(mib int) string { return packTLD(`{"a":"` + strings.Repeat("a", mib<<20-8) + `"}`) }
	d := openPacked(t, `{"m_Dict":{"global":"`+letters(1)+`","A":"`+packTLD(`{"a":"`+strings.Repeat(`\u00e9`, 1<<20)+`"}`)+
		`","B":"`+letters(15)+`","C":"`+letters(15)+`","D":"`+letters(15)+`","E":"`+letters(10)+`"}}`).(*tldDoc)
	original := sectionText(d, "A")
	for _, c := range []struct {
		key, value string
		want       error
		original   bool // a seção A está como no arquivo
	}{
		{"A", "x", nil, false}, {"E", strings.Repeat("a", 15<<20-8), nil, false},
		{"A", strings.Repeat("é", 1<<20), nil, false}, {"A", strings.Repeat("é", 2<<20), errTLDTooLarge, false},
		{"A", "x", nil, false}, {"E", strings.Repeat("a", 12<<20-16), nil, false}, // a do arquivo cabe justa
		{"A", strings.Repeat("é", 1<<20), nil, true},
	} {
		path := []string{"m_Dict", c.key, "a"}
		if check, set := d.CheckNode(path, c.value), d.SetNode(path, c.value); check != c.want || set != c.want {
			t.Errorf("%s: %v e %v, esperava %v", c.key, check, set, c.want)
		}
		if total := d.total(); total > maxTLDSections || (sectionText(d, "A") == original) != c.original {
			t.Errorf("%s: %d bytes, com a seção do arquivo: %v", c.key, total, !c.original)
		}
	}
	// Quem já passa do limite, com uma seção que não abre, ainda pode encolher outra.
	d.root.Object(tldSections).Set("D", packTLD(`[`+strings.Repeat("0,", 12<<20)+`0]`))
	for value, want := range map[string]error{strings.Repeat("a", 10<<20): nil, strings.Repeat("a", 12<<20): errTLDTooLarge} {
		if err := d.CheckNode([]string{"m_Dict", "E", "a"}, value); err != want {
			t.Errorf("acima do limite, com %d bytes: %v", len(value), err)
		}
	}
}

// Uma seção acima do limite não abriria mais, e o save gravado voltaria como outro
// formato.
func TestTLDRefusesAnEditThatWouldNotReopen(t *testing.T) {
	filler := func(n int) string { return packTLD(`{"a":"` + strings.Repeat("a", n) + `"}`) }
	full := filler(maxTLDSection - 1000)
	for name, c := range map[string]struct {
		outer string
		grow  int
		ok    bool
	}{
		"seção no limite":  {`"global":"` + full + `"`, 992, true},
		"seção acima":      {`"global":"` + full + `"`, 993, false},
		"todas, no limite": {`"global":"` + filler(10) + `","b":"` + full + `","c":"` + full + `","d":"` + full + `","e":"` + full + `"`, 3950, true},
		"todas, acima":     {`"global":"` + filler(10) + `","b":"` + full + `","c":"` + full + `","d":"` + full + `","e":"` + full + `"`, 3951, false},
	} {
		tree := openPacked(t, `{"m_Dict":{`+c.outer+`}}`).(Tree)
		path := []string{"m_Dict", "global", "a"}
		value := treeNode(t, tree, path...).Value + strings.Repeat("b", c.grow)
		before, _ := tree.(Document).Bytes()
		check := tree.CheckNode(path, value)
		if out, _ := tree.(Document).Bytes(); !bytes.Equal(out, before) {
			t.Errorf("%s: conferir mudou o save", name)
		}
		set := tree.SetNode(path, value)
		if (check == nil) != c.ok || check != set {
			t.Errorf("%s: %v, %v", name, check, set)
		}
		out, _ := tree.(Document).Bytes()
		if d, err := Decode("sandbox1", out, &gamedb.DB{}); err != nil || d.Engine() != engineTLD {
			t.Errorf("%s: reaberto como %v (%v)", name, d, err)
		}
	}
}

// A conferência também aplica a mudança aos textos de dentro, senão só gravar notaria que
// a seção passou do limite.
func TestTLDChecksTheSizeOfNestedTexts(t *testing.T) {
	inner := `{"a":"` + strings.Repeat("a", maxTLDSection-1000) + `"}`
	d := openPacked(t, `{"m_Dict":{"global":"`+packTLD(`{"n":`+string(ojson.Marshal(inner))+`}`)+`"}}`)
	path := []string{"m_Dict", "global", "n", "a"}
	for grow, want := range map[int]error{900: nil, 1100: errTLDTooLarge} {
		if err := d.(Tree).CheckNode(path, strings.Repeat("b", maxTLDSection-1000+grow)); err != want {
			t.Errorf("mais %d bytes: %v", grow, err)
		}
	}
}

// O limite é da soma das seções, e desfazer uma edição devolve o espaço que ela ocupou.
// Em um save que já passa dele, encolher uma seção pode deixar entrar outra, mas nunca no
// lugar de global.
func TestTLDSectionsShareTheLimit(t *testing.T) {
	filler := func(mib int) string {
		return packTLD(`{"a":"` + strings.Repeat("a", mib<<20-8) + `"}`)
	}
	var dict strings.Builder
	for i, mib := range []int{15, 15, 15, 14, 12} {
		dict.WriteString(`"` + string(rune('A'+i)) + `":"` + filler(mib) + `",`)
	}
	raw := toLZF([]byte(`{"m_Dict":{` + dict.String() + `"global":"` + filler(4) + `"}}`))
	path := filepath.Join(t.TempDir(), "sandbox1")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	set := func(key string, mib int) error {
		return f.Edit(func(d Document) error {
			return d.(Tree).SetNode([]string{"m_Dict", key, "a"}, strings.Repeat("a", mib<<20-8))
		})
	}
	if err := set("A", 5); err != nil {
		t.Fatal(err)
	}
	if err := set("global", 14); err != nil {
		t.Errorf("há 10 MiB livres: %v", err)
	}
	for range 2 {
		if ok, err := f.Undo(); !ok || err != nil {
			t.Fatal("não desfez", err)
		}
	}
	if err := set("global", 16); !errors.Is(err, errTLDTooLarge) {
		t.Errorf("sem espaço depois de desfazer: %v", err)
	}
	if err := set("D", 5); err != nil {
		t.Fatal(err)
	}
	if f = saveAndReopen(t, f); f.Doc.Engine() != engineTLD || treeNode(t, f.Doc.(Tree), "m_Dict", "global").Kind != "object" {
		t.Errorf("reaberto como %q", f.Doc.Engine())
	}
}

// Quem edita um item não pode mudar outro que tenha o mesmo texto.
func TestTLDEqualTextsAreIndependent(t *testing.T) {
	item := `{\"n\":1}`
	inner := `{"a":"` + item + `","b":"` + item + `"}`
	d := openPacked(t, `{"m_Dict":{"global":"`+packTLD(inner)+`","x":"`+packTLD(inner)+`"}}`)
	tree := d.(Tree)
	treeNode(t, tree, "m_Dict", "global", "b", "n")
	if err := tree.SetNode([]string{"m_Dict", "global", "a", "n"}, "2"); err != nil {
		t.Fatal(err)
	}
	// O b vem primeiro: o texto dele é o último que a árvore abriu antes da edição.
	for _, c := range [][2]string{{"global/b/n", "1"}, {"global/a/n", "2"}, {"x/a/n", "1"}} {
		if got := treeNode(t, tree, strings.Split("m_Dict/"+c[0], "/")...).Value; got != c[1] {
			t.Errorf("%s: %s, esperava %s", c[0], got, c[1])
		}
	}
}

// Duas seções iguais são dois nós, e o mesmo texto fora de m_Dict não é uma seção: o
// jogo só o descomprime lá.
func TestTLDSectionsBelongToTheirKeys(t *testing.T) {
	section := packTLD(`{"n":1}`)
	tree := openPacked(t, `{"copia":"`+section+`","outro":{"global":"`+section+`"},"texto":"{\"m_Dict\":{\"global\":\"`+section+`\"}}","m_Dict":{"global":"`+section+`","x":"`+section+`"}}`).(Tree)
	for range 2 {
		for _, key := range []string{"global", "x"} {
			if got, want := treeNode(t, tree, "m_Dict", key), (Node{Key: key, Kind: "object", Children: 1}); got != want {
				t.Errorf("%s: %+v", key, got)
			}
		}
		if got := field(tree.(*tldDoc).export().(*ojson.Object), "copia"); got != section {
			t.Errorf("fora de m_Dict, exportado: %v", got)
		}
		if got := treeNode(t, tree, "copia"); got.Kind != "string" || got.Value != section {
			t.Errorf("fora de m_Dict: %+v", got)
		}
		if got := treeNode(t, tree, "outro", "global"); got.Kind != "string" {
			t.Errorf("em outro objeto: %+v", got)
		}
		if got := treeNode(t, tree, "texto", "m_Dict", "global"); got.Kind != "string" {
			t.Errorf("em m_Dict de um texto: %+v", got)
		}
	}
}

func packTLD(inner string) string {
	return base64.StdEncoding.EncodeToString(toLZF([]byte(inner)))
}

func openPacked(t testing.TB, outer string) Document {
	t.Helper()
	d, err := Decode("sandbox1", toLZF([]byte(outer)), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTLDIsRecognizedByItsStructure(t *testing.T) {
	global := packTLD(`{"m_Version":1}`)
	for name, c := range map[string]struct {
		outer, layer string
		want         bool
	}{
		"save":                  {`{"m_Dict":{"global":"` + global + `"}}`, "lzf", true},
		"em base64":             {`{"m_Dict":{"global":"` + global + `"}}`, "none+base64+lzf", true},
		"já abria sem o LZF":    {`{"m_Dict":{"global":"` + global + `"}}`, "none", false},
		"já abria em gzip":      {`{"m_Dict":{"global":"` + global + `"}}`, "gzip", false},
		"sem global":            {`{"m_Dict":{"boot":"` + global + `"}}`, "lzf", false},
		"global sem LZF":        {`{"m_Dict":{"global":"{}"}}`, "lzf", false},
		"global não é objeto":   {`{"m_Dict":{"global":"` + packTLD(`[1]`) + `"}}`, "lzf", false},
		"global é número":       {`{"m_Dict":{"global":1}}`, "lzf", false},
		"m_Dict é vetor":        {`{"m_Dict":["` + global + `"]}`, "lzf", false},
		"outro JSON com ouro":   {`{"gold":7,"gems":9}`, "lzf", false},
		"RPG Maker, com ouro":   {`{"party":{"_gold":7}}`, "lzf", false},
		"perfil, sem as seções": {`{"m_AllTimeStats":"{}"}`, "lzf", false},
	} {
		d, err := Decode("sandbox1", wrapIn(t, c.layer, []byte(c.outer)), &gamedb.DB{})
		if err != nil || (d.Engine() == engineTLD) != c.want || d.Container() != c.layer {
			t.Errorf("%s: %v (%v)", name, d, err)
		}
	}
}

// Uma seção que não abre continua como texto, e as outras não dependem dela.
func TestTLDKeepsUnknownSectionsAsText(t *testing.T) {
	good := packTLD(`{"m_Version":1}`)
	tree := openPacked(t, `{"m_Dict":{"global":"`+good+`","a":"não é base64","b":"QUJD","c":"`+packTLD("texto")+`","d":null}}`).(Tree)
	for key, want := range map[string]Node{"a": {Kind: "string", Value: "não é base64"}, "b": {Kind: "string", Value: "QUJD"},
		"c": {Kind: "string", Value: packTLD("texto")}, "d": {Kind: "null", Value: "null", ReadOnly: true}} {
		want.Key = key
		if got := treeNode(t, tree, "m_Dict", key); got != want {
			t.Errorf("%s: %+v", key, got)
		}
	}
}

// Poucos bytes não podem ocupar a memória nem travar a árvore: as seções somadas e os
// textos um dentro do outro têm limite.
func TestTLDBoundsHostileSections(t *testing.T) {
	bomb := packTLD(`{"a":"` + strings.Repeat("a", maxTLDSection-100) + `"}`)
	var dict strings.Builder
	for i := range 100 {
		dict.WriteString(`,"` + string(ojson.Int(i)) + `":"` + bomb + `"`)
	}
	d := openPacked(t, `{"m_Dict":{"global":"`+packTLD(`{"a":1}`)+`"`+dict.String()+`}}`)
	start := time.Now()
	nodes, err := d.(Tree).Children([]string{"m_Dict"})
	if err != nil {
		t.Fatal(err)
	}
	opened := 0
	for _, n := range nodes {
		if n.Kind == "object" {
			opened++
		}
	}
	if opened != 1+maxTLDSections/maxTLDSection {
		t.Errorf("abriu %d seções", opened)
	}
	t.Logf("%d seções em %v", opened, time.Since(start))

	nested := `{"n":1}`
	for range maxTLDTexts + 2 {
		nested = `{"a":` + string(ojson.Marshal(nested)) + `}`
	}
	tree := openPacked(t, `{"m_Dict":{"global":"`+packTLD(nested)+`"}}`).(Tree)
	path := []string{"m_Dict", "global"}
	for treeNode(t, tree, path...).Kind == "object" {
		path = append(path, "a")
	}
	if len(path) != 2+maxTLDTexts {
		t.Errorf("abriu %d textos", len(path)-2)
	}
	if err := tree.SetNode(path, "x"); err != nil {
		t.Error(err)
	}
}

// A prévia da biblioteca abre os arquivos sozinha: um de poucos KB não pode prendê-la.
func TestTLDOpensManySectionsQuickly(t *testing.T) {
	var dict strings.Builder
	for i := range 20000 {
		dict.WriteString(`,"` + string(ojson.Int(i)) + `":"` + packTLD(`{}`) + `"`)
	}
	start := time.Now()
	openPacked(t, `{"m_Dict":{"global":"`+packTLD(`{"a":1}`)+`"`+dict.String()+`}}`)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("levou %v", took)
	}
}

// Dois conteúdos tomados por iguais descartariam a edição.
func TestTLDSameTellsValuesApart(t *testing.T) {
	read := func(text string) any {
		v, err := ojson.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	d := &tldDoc{jsonDoc: &jsonDoc{}}
	for _, c := range [][2]string{
		{`0`, `-0`}, {`100`, `1e2`}, {`1`, `"1"`}, {`null`, `""`}, {`{}`, `[]`}, {`[1]`, `[1,2]`}, {`[1,2]`, `[1]`},
		{`{"a":null}`, `{"b":null}`}, {`{"a":1}`, `{"a":1,"b":1}`}, {`"{\"a\":1}"`, `"{\"a\":2}"`}, {`"{\"a\":1}"`, `"x"`},
	} {
		if d.same(read(c[0]), read(c[1]), 2, 2) || d.same(read(c[1]), read(c[0]), 2, 2) {
			t.Errorf("%s e %s são iguais", c[0], c[1])
		}
	}
}

// Cada texto aberto traz os níveis dele: sem uma cota comum, poucos bytes fariam uma
// árvore de dezenas de milhares de níveis, que esgota a memória ao exportar.
func TestTLDBoundsTheDepthOfTheWholeTree(t *testing.T) {
	deep := func(n int, inside string) string {
		return `{"a":` + strings.Repeat("[", n) + inside + strings.Repeat("]", n) + `}`
	}
	text := func(s string) string { return string(ojson.Marshal(s)) }
	save := func(global string) string { return `{"m_Dict":{"global":"` + packTLD(global) + `"}}` }
	for name, c := range map[string]struct {
		outer  string
		levels int // quantos níveis a árvore mostra; zero se não é aberto como do jogo
	}{
		// m_Dict, global e a são três níveis, e cada vetor, mais um.
		"uma seção no limite": {save(deep(maxTLDDepth-4, "1")), maxTLDDepth - 1},
		"uma seção acima":     {save(deep(maxTLDDepth-2, "1")), 0},
		"textos somados":      {save(deep(40, text(deep(40, text(deep(40, "1")))))), 3 + 40 + 1 + 40},
		"fora das seções":     {`{"b":` + strings.Repeat("[", 9000) + strings.Repeat("]", 9000) + `,` + save("{}")[1:], 0},
	} {
		d := openPacked(t, c.outer)
		if (d.Engine() == engineTLD) != (c.levels > 0) {
			t.Errorf("%s: aberto como %q", name, d.Engine())
			continue
		}
		if c.levels == 0 {
			continue
		}
		for range 2 { // a segunda vez vem dos textos já abertos
			if got := height(treeJSON(d.(Tree), nil, Node{Kind: "object"})) - 1; got != c.levels {
				t.Errorf("%s: %d níveis, esperava %d", name, got, c.levels)
			}
		}
		if got := height(d.(*tldDoc).export()) - 1; got != c.levels {
			t.Errorf("%s: exportou %d níveis, esperava %d", name, got, c.levels)
		}
	}
}

// O LZF não tem conferência: um arquivo cortado entre dois blocos só é recusado porque
// o JSON dentro dele não termina.
func TestTLDRefusesACutSave(t *testing.T) {
	raw := readTLD(t)
	for n := range len(raw) {
		if _, err := Decode("sandbox1", raw[:n], &gamedb.DB{}); err == nil {
			t.Fatalf("abriu %d de %d bytes", n, len(raw))
		}
	}
}

// O export não passa pela árvore, mas precisa abrir os mesmos textos que ela.
func TestTLDExportAgreesWithTheTree(t *testing.T) {
	many := `{"n":[Infinity,-Infinity,NaN,"Infinity"]}`
	for range maxTLDTexts + 2 {
		many = `{"a":` + string(ojson.Marshal(many)) + `}`
	}
	objects := func(n int, inside string) string {
		return strings.Repeat(`{"o":`, n) + inside + strings.Repeat("}", n)
	}
	// Cada um dos textos tem um lugar em que é o último a caber.
	var edge []string
	for n := maxTLDDepth - 12; n < maxTLDDepth; n++ {
		edge = append(edge, objects(n-40, string(ojson.Marshal(objects(36, string(ojson.Marshal(`{"n":1}`)))))))
	}
	global := `{"many":` + string(ojson.Marshal(many)) + `,"inf":Infinity,"menos":-Infinity,"edge":[` + strings.Join(edge, ",") + `]}`
	d := openPacked(t, `{"m_Dict":{"global":"`+packTLD(global)+`","texto":"`+packTLD(`{"m_Dict":{"global":"{}"}}`)+`"}}`).(*tldDoc)
	want := ojson.Marshal(treeJSON(d, nil, Node{Kind: "object"}))
	if got := ojson.Marshal(d.export()); !bytes.Equal(got, want) {
		t.Errorf("exportado %s\nna árvore %s", got, want)
	}
	if v, err := ojson.Parse(want); err != nil {
		t.Errorf("não é JSON: %v", err)
	} else if s := string(ojson.Marshal(v)); !strings.Contains(s, `{"n":1}`) || !strings.Contains(s, `"{\"n\":1}"`) {
		t.Error("nenhum texto ficou nos dois lados do limite")
	}
}

func TestTLDExportsTheOpenedSections(t *testing.T) {
	f := mustOpen(t, tldSample)
	v, err := ojson.Parse(f.Export())
	if err != nil {
		t.Fatal(err)
	}
	tree := ojson.MarshalIndent(treeJSON(f.Doc.(Tree), nil, Node{Kind: "object"}))
	if data := ojson.MarshalIndent(field(v.(*ojson.Object), "data")); !bytes.Equal(data, tree) {
		t.Errorf("o JSON exportado não é o da árvore:\n%s", data)
	}
	if out, _ := f.Doc.Bytes(); !bytes.Equal(out, readTLD(t)) {
		t.Error("exportar mudou o save")
	}
	global := v.(*ojson.Object).Object("data").Object("m_Dict").Object("global")
	if n := intField(global.Object("m_LogSerialized"), "m_Day"); n != 3 {
		t.Errorf("m_Day exportado como %d", n)
	}
	if n, _ := field(global.Object("m_Condition_Serialized"), "m_Last").(string); n != "NaN" {
		t.Errorf("m_Last exportado como %q", n)
	}
	if _, err := Import(f.Export(), ""); err == nil {
		t.Error("o JSON só para consulta foi importado")
	}
}

// Nenhum save, por mais danificado que esteja, pode derrubar o programa.
func FuzzTLD(f *testing.F) {
	raw := readTLD(f)
	f.Add(raw, "50")
	f.Add(raw[:len(raw)/2], "50")
	f.Add([]byte(`{"a":"{\"b\":NaN,\"c\":\"{\\\"d\\\":-1e3}\"}","c":[1,"é",true,null]}`), "1.5")
	f.Fuzz(func(t *testing.T, data []byte, value string) {
		// Os dados são o arquivo ou, para passar da compressão, o JSON de global.
		if len(data) > 0 && data[0] == '{' {
			data = toLZF([]byte(`{"m_Dict":{"global":"` + packTLD(string(data)) + `"}}`))
		}
		d, err := Decode("sandbox1", data, &gamedb.DB{})
		if err != nil || d.Engine() != engineTLD {
			return
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, data) {
			t.Fatal("o save sem edição mudou")
		}
		tree, left := d.(Tree), 50
		var walk func(path []string)
		walk = func(path []string) {
			nodes, err := tree.Children(path)
			if err != nil {
				t.Fatalf("%q: %v", path, err)
			}
			for _, n := range nodes {
				at := append(path[:len(path):len(path)], n.Key)
				if left--; left < 0 {
					return
				}
				check, set := tree.CheckNode(at, value), tree.SetNode(at, value)
				if (check == nil) != (set == nil) || n.ReadOnly && set == nil {
					t.Fatalf("%q com %q: %v, %v", at, value, check, set)
				}
				if n.Kind == "object" || n.Kind == "array" {
					walk(at)
				}
			}
		}
		walk(nil)
		out, _ := d.Bytes()
		if _, err := Decode("sandbox1", out, &gamedb.DB{}); err != nil {
			t.Fatalf("o save editado não abre: %v", err)
		}
	})
}

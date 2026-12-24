package ojson

import (
	"strings"
	"testing"
)

func TestRewriteChangesOnlyWhatIsDifferent(t *testing.T) {
	edit := func(o *Object) {
		o.Set("gold", Int(5))
		o.Delete("old")
		o.Set("new", "x")
		list, _ := o.Get("list")
		list.(*Array).Items = append(list.(*Array).Items, Int(3))
	}
	for name, c := range map[string]struct{ in, want string }{
		"compacto": {
			`{"gold":77,"old":[1],"s":"caf\u00e9 \/","list":[1,2]}`,
			`{"gold":5,"s":"caf\u00e9 \/","list":[1,2,3],"new":"x"}`,
		},
		"uma linha com espaços": {
			`{"gold": 77, "old": {"a": 1}, "s": "it\u0027s", "list": [1, 2]}`,
			`{"gold": 5, "s": "it\u0027s", "list": [1, 2, 3], "new": "x"}`,
		},
		"com recuo e vetor em uma linha": {
			"\uFEFF{\r\n\r\n    \"old\" : 1 ,\r\n    \"gold\" : 77,\r\n    \"list\" : [1 , 2 ]\r\n}\r\n\x00",
			"\uFEFF{\r\n    \"gold\" : 5,\r\n    \"list\" : [1 , 2, 3 ],\r\n    \"new\" : \"x\"\r\n}\r\n\x00",
		},
		"vazios": {
			`{"gold":7.70e1,"old":0,"list":[ ],"e":{ }}`,
			`{"gold":5,"list":[3 ],"e":{ },"new":"x"}`,
		},
	} {
		v, err := Parse([]byte(strings.Trim(c.in, "\x00")))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := string(Rewrite([]byte(c.in), v)); got != c.in {
			t.Errorf("%s: sem edição\n got %q\nwant %q", name, got, c.in)
		}
		edit(v.(*Object))
		if got := string(Rewrite([]byte(c.in), v)); got != c.want {
			t.Errorf("%s: editado\n got %q\nwant %q", name, got, c.want)
		}
	}
}

func TestRewriteLimitsCopiedGaps(t *testing.T) {
	wide := strings.Repeat(" ", 1<<16)
	nulls := strings.Repeat("null,", 5000) + "null"
	for name, in := range map[string]string{
		"espaços enormes": `{"list":[1,` + wide + `2],` + wide + `"a"` + wide + `:1}`,
		// O texto do primeiro valor da chave repetida recebe os itens do último.
		"muitos itens": `{"list":[1,` + wide[:250] + `2],"list":[` + nulls + `]}`,
	} {
		v, err := Parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		o := v.(*Object)
		list, _ := o.Get("list")
		for i := range 5000 {
			list.(*Array).Items = append(list.(*Array).Items, nil)
			o.Set("k"+string(Int(i)), nil)
		}
		if out, limit := Rewrite([]byte(in), v), len(in)+len(Marshal(v))+maxGaps; len(out) > limit {
			t.Errorf("%s: %d bytes, com limite de %d", name, len(out), limit)
		}
	}
}

// Gravar o último valor em cada repetição da chave faria um arquivo pequeno crescer
// sem limite.
func TestRewriteWritesRepeatedKeysOnce(t *testing.T) {
	in := []byte("{" + strings.Repeat(`"a":1,`, 1000) + `"b": 2,"a":"` + strings.Repeat("x", 1<<16) + `"}`)
	v, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if out, want := Rewrite(in, v), string(Marshal(v)); strings.ReplaceAll(string(out), " ", "") != want {
		t.Errorf("%d bytes viraram %d", len(in), len(out))
	}
}

// Gravar por cima do texto original não pode mudar o significado de nada.
func FuzzRewrite(f *testing.F) {
	for _, in := range []string{
		`{"a":1,"b":[1,2,{"c":"\u00e9"}]}`, "{\n  \"a\" : [ ] ,\n\t\"b\":{ }\n}", `[1 , 2,"x"]`, `{"a":1,"a":{"b":2}}`, `[[],{},[{}]]`,
		"[\"\xed\xe3o\"]", "[\"\xed\xa0\xbd\xed\xb8\x80\"]",
	} {
		f.Add([]byte(in), []byte(in))
	}
	f.Fuzz(func(t *testing.T, in, other []byte) {
		v, err := Parse(in)
		if err != nil {
			return
		}
		for _, data := range [][]byte{in, other} {
			w, err := Parse(data)
			if err != nil || !composite(v) || !composite(w) {
				continue
			}
			out := Rewrite(in, w)
			back, err := Parse(out)
			if err != nil {
				t.Fatalf("%q sobre %q virou %q: %v", data, in, out, err)
			}
			if !same(back, w) {
				t.Fatalf("%q sobre %q virou %q", data, in, out)
			}
		}
	})
}

func composite(v any) bool {
	switch v.(type) {
	case *Object, *Array:
		return true
	}
	return false
}

// same ignora a ordem das chaves, que é a do texto original.
func same(a, b any) bool {
	switch x := a.(type) {
	case *Object:
		y, ok := b.(*Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, k := range x.keys {
			if v, ok := y.Get(k); !ok || !same(x.values[k], v) {
				return false
			}
		}
		return true
	case *Array:
		y, ok := b.(*Array)
		if !ok || len(x.Items) != len(y.Items) {
			return false
		}
		for i := range x.Items {
			if !same(x.Items[i], y.Items[i]) {
				return false
			}
		}
		return true
	}
	return a == b
}

// Um JSON guardado como texto dentro de outro é um valor só: editar um número dele não
// pode trocar os escapes que o jogo escolheu para o resto.
func TestRewriteKeepsTheEscapesAroundAnEdit(t *testing.T) {
	for _, c := range []struct{ in, text, want string }{
		{`["{\u0022a\u0022:1,\"n\":\"\/\u00E9\"}"]`, `{"a":25,"n":"/é"}`, `["{\u0022a\u0022:25,\"n\":\"\/\u00E9\"}"]`},
		{`["\u0041\u0042"]`, "AxB", `["\u0041x\u0042"]`},
		{`["\u0041\u0042"]`, "ABC", `["\u0041\u0042C"]`},
		{`["\u0041\u0042"]`, "\nAB", `["\n\u0041\u0042"]`},
		{`["\u0041\u0042\u0043"]`, "AC", `["\u0041\u0043"]`},
		{`["\u0041\u0041"]`, "AAA", `["\u0041\u0041A"]`},
		{`["\u0041"]`, "", `[""]`},
		{`[""]`, "é", `["é"]`},
		// "é" e "è" têm o primeiro byte igual, e os dois emojis, os três primeiros.
		{`["\u00e9!"]`, "è!", `["è!"]`},
		{`["\ud83d\ude00\u0021"]`, "😁!", `["😁\u0021"]`},
		{`["a\ud83d"]`, "a\xed\xa0\xbd\xed\xb8\x80", "[\"a\xed\xa0\xbd\xed\xb8\x80\"]"},
	} {
		v, err := Parse([]byte(c.in))
		if err != nil {
			t.Fatal(err)
		}
		v.(*Array).Items[0] = c.text
		if got := string(Rewrite([]byte(c.in), v)); got != c.want {
			t.Errorf("%s com %q:\n got %q\nwant %q", c.in, c.text, got, c.want)
		}
	}
}

func TestParseNotFinite(t *testing.T) {
	in := []byte(`{"a": NaN, "b":[-Infinity , Infinity],"c":1}`)
	if _, err := Parse(in); err != ErrNotFinite {
		t.Errorf("Parse: %v", err)
	}
	v, err := ParseNotFinite(in)
	if err != nil {
		t.Fatal(err)
	}
	v.(*Object).Set("c", Int(2))
	if got, want := string(Rewrite(in, v)), strings.Replace(string(in), ":1", ":2", 1); got != want {
		t.Errorf("%s", got)
	}
	for _, bad := range []string{`NaNa`, `{"a":Infinit}`, `-Inf`, `--Infinity`} {
		if v, err := ParseNotFinite([]byte(bad)); err == nil {
			t.Errorf("%s: %v", bad, v)
		}
	}
}

package ojson

import "testing"

func TestRoundTripPreservesOrderNumbersAndEscapes(t *testing.T) {
	for _, in := range []string{
		`{"z":1,"a":2.50,"m":1e21,"n":-0}`,
		`{"s":"<b>&\"\\\n\t\u0001é漢😀/"}`,
		`{"lone":"a\ud800b","empty":{},"list":[],"n":[null,true,false]}`,
	} {
		v, err := Parse([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := string(Marshal(v)); got != in {
			t.Errorf("round-trip\n got %s\nwant %s", got, in)
		}
	}
}

func TestParseSurrogatePairEscape(t *testing.T) {
	v, err := Parse([]byte(`"\ud83d\ude00"`))
	if err != nil || v != "😀" {
		t.Fatalf("got %q, %v", v, err)
	}
}

// Desfazer uma edição passa o save por Marshal e Parse, e alguns jogos gravam texto
// em Latin-1, em que o í (0xED) também começa um substituto UTF-16.
func TestRoundTripKeepsBytesOutsideUTF8(t *testing.T) {
	for _, s := range []string{
		"\xed\xe3o", "para\xedso", "\xed\xa0", "\xed\xa0o!", "\xed\xbf\xe3",
		"\xed\xa0\xbd", "\xed\xa0\xbd\xed\xb8\x80", "\xed\xa0\xbd\xed\xa0\xbd\xed\xb8\x80", "\xed\x9f\xbf",
	} {
		if v, err := Parse(Marshal(s)); err != nil || v != s {
			t.Errorf("%q virou %q (%v)", s, v, err)
		}
	}
	if out := string(Marshal("\xed\xa0\xbdx")); out != `"\ud83dx"` {
		t.Errorf("substituto isolado virou %q", out)
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	for _, in := range []string{``, `{`, `[1,]`, `{"a" 1}`, `{"a":1} x`, `"abc`, `tru`, `-`, `"\x"`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%q deveria falhar", in)
		}
	}
}

func TestDeleteKeepsOrder(t *testing.T) {
	v, _ := Parse([]byte(`{"a":1,"b":2,"c":3}`))
	o := v.(*Object)
	o.Delete("b")
	o.Set("a", Int(9))
	if got := string(Marshal(o)); got != `{"a":9,"c":3}` {
		t.Fatalf("got %s", got)
	}
}

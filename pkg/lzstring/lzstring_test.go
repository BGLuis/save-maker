package lzstring

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// O save foi gravado pelo próprio RPG Maker MV: recomprimir precisa dar os
// mesmos bytes, senão o port divergiu do lz-string.
func TestMatchesRealSaveByteForByte(t *testing.T) {
	raw, err := os.ReadFile("../../tests/fixtures/file2.rpgsave")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.TrimSpace(raw)
	text, err := DecompressFromBase64(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(text, []byte("{")) {
		t.Fatalf("prefixo inesperado: %.40q", text)
	}
	if got := CompressToBase64(text); !bytes.Equal(got, raw) {
		t.Fatalf("recompressão difere: %d bytes, esperava %d", len(got), len(raw))
	}
}

func TestRoundTrip(t *testing.T) {
	for _, s := range []string{"a", "aaaaaaaaaaaa", "olá 漢字 😀", strings.Repeat("abcabcabd", 5000), "\x00\x01"} {
		got, err := DecompressFromBase64(CompressToBase64([]byte(s)))
		if err != nil || string(got) != s {
			t.Errorf("%.20q: got %.20q, %v", s, got, err)
		}
	}
}

// O lzstring não guarda bytes fora de UTF-8, mas um deles não pode levar junto os
// caracteres seguintes, como a aspa que fecha o texto.
func TestInvalidByteKeepsItsNeighbors(t *testing.T) {
	got, err := DecompressFromBase64(CompressToBase64([]byte("\"\xed\xa0\",7 \xed\xe3o")))
	if want := "\"\uFFFD\uFFFD\",7 \uFFFD\uFFFDo"; err != nil || string(got) != want {
		t.Errorf("got %q, want %q (%v)", got, want, err)
	}
}

func TestCorruptInput(t *testing.T) {
	for _, s := range []string{"", "!!!!", "N4Ig", "{\"a\":1}"} {
		if out, err := DecompressFromBase64([]byte(s)); err == nil && len(out) > 0 {
			t.Errorf("%q deveria falhar, veio %q", s, out)
		}
	}
}

func TestOutputLimit(t *testing.T) {
	bomb := CompressToBase64(bytes.Repeat([]byte("a"), 100_000))
	if _, err := decompress(bomb, 100_000); err != nil {
		t.Errorf("no limite: %v", err)
	}
	if _, err := decompress(bomb, 99_999); err != errTooLarge {
		t.Errorf("acima do limite: %v", err)
	}
	if _, err := decompress(bytes.Repeat([]byte("A"), 101), 100); err != errTooLarge {
		t.Errorf("entrada acima do limite: %v", err)
	}
}

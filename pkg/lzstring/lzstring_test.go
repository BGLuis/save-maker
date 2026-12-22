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

func TestCorruptInput(t *testing.T) {
	for _, s := range []string{"", "!!!!", "N4Ig", "{\"a\":1}"} {
		if out, err := DecompressFromBase64([]byte(s)); err == nil && len(out) > 0 {
			t.Errorf("%q deveria falhar, veio %q", s, out)
		}
	}
}

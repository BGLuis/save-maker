package marshal

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Regravar um arquivo não editado precisa devolver os mesmos bytes: qualquer
// diferença é perda de referência, de ordem ou de variável de instância.
func TestFilesRoundTripByteForByte(t *testing.T) {
	files, _ := filepath.Glob("../../tests/fixtures/sample.r[vx]data*")
	if len(files) != 3 {
		t.Fatalf("esperava 3 fixtures, achei %v", files)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		docs, err := ReadAll(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out, err := WriteAll(docs)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out, raw) {
			t.Errorf("%s: round-trip difere\n got %x\nwant %x", f, out, raw)
		}
	}
}

// Vetores de Marshal.dump do MRI, conforme a especificação em doc/marshal.rdoc.
func TestReferenceVectors(t *testing.T) {
	for name, in := range map[string]string{
		"fixnum 0":          "04086900",
		"fixnum 122":        "0408697f",
		"fixnum 123":        "040869017b",
		"fixnum -123":       "04086980",
		"fixnum -124":       "040869ff84",
		"fixnum 256":        "040869020001",
		"fixnum -256":       "040869ff00",
		"fixnum -257":       "040869fefffe",
		"fixnum 2^30-1":     "04086904ffffff3f",
		"bignum 2^31":       "04086c2b0700000080",
		"string utf-8":      "040849220661063a064554",
		"mesma string 2x":   "04085b074922066106 3a0645544006",
		"símbolo repetido":  "04085b073a06613b00",
		"hash com default":  "04087d066906690769 08",
		"userdef com ivars": "04085b0749753a08466f6f0661063a0645544006",
	} {
		raw, err := hex.DecodeString(string(bytes.ReplaceAll([]byte(in), []byte(" "), nil)))
		if err != nil {
			t.Fatal(err)
		}
		docs, err := ReadAll(raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		out, err := WriteAll(docs)
		if err != nil || !bytes.Equal(out, raw) {
			t.Errorf("%s: got %x want %x (%v)", name, out, raw, err)
		}
	}
}

func TestIntegerValues(t *testing.T) {
	for _, n := range []int64{0, 1, 122, 123, 255, 256, 65535, 65536, 1<<30 - 1, -1, -123, -124, -256, -257, -65536, -1 << 30, 1 << 30, 1 << 40, -1 << 40} {
		raw, err := WriteAll([]any{n})
		if err != nil {
			t.Fatal(err)
		}
		docs, err := ReadAll(raw)
		if err != nil {
			t.Fatalf("%d: %v", n, err)
		}
		if b, ok := docs[0].(*Bignum); ok {
			if b.Value.Cmp(big.NewInt(n)) != 0 {
				t.Errorf("bignum %d virou %v", n, b.Value)
			}
			continue
		}
		if docs[0] != n {
			t.Errorf("%d virou %v", n, docs[0])
		}
	}
}

func TestCorruptInputFails(t *testing.T) {
	raw, _ := os.ReadFile("../../tests/fixtures/sample.rvdata2")
	for _, in := range [][]byte{nil, {4}, {4, 9, '0'}, raw[:len(raw)-1], append(bytes.Clone(raw), 0xFF), {4, 8, '[', 4, 255, 255, 255, 127}} {
		if _, err := ReadAll(in); err == nil {
			t.Errorf("%.8x deveria falhar", in)
		}
	}
}

func TestNestedCountsDoNotReserveMemory(t *testing.T) {
	// Cada lista declara 65535 itens, o que cabe no resto do arquivo.
	in := append([]byte{4, 8}, bytes.Repeat([]byte{'[', 2, 0xFF, 0xFF}, 5000)...)
	in = append(in, make([]byte, 1<<16)...)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := ReadAll(in); err == nil {
		t.Error("esperava erro")
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 64<<20 {
		t.Errorf("alocou %d MiB para um arquivo de %d KiB", used>>20, len(in)>>10)
	}
}

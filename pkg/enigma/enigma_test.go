package enigma

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name+".exe.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func openBytes(t *testing.T, data []byte) (*Archive, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Game.exe")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := Open(path)
	if err == nil {
		t.Cleanup(func() { a.Close() })
	}
	return a, err
}

func TestRestoreGivesBackTheOriginalProgram(t *testing.T) {
	// O empacotador dobra as reservas de pilha e de heap, e não guarda as
	// antigas.
	const reserves = 0x158
	for _, arch := range []struct {
		name string
		size int
	}{{"x64", 32}, {"x86", 16}} {
		original := fixture(t, arch.name+"_original")
		clear(original[reserves:][:arch.size])
		for _, version := range []string{"20170713", "20210329", "20240826"} {
			t.Run(arch.name+"_"+version, func(t *testing.T) {
				a, err := openBytes(t, fixture(t, arch.name+"_"+version))
				if err != nil {
					t.Fatal(err)
				}
				var exe, readme bytes.Buffer
				if err := a.Restore(&exe); err != nil {
					t.Fatal(err)
				}
				got := exe.Bytes()
				clear(got[reserves:][:arch.size])
				if !bytes.Equal(got, original) {
					t.Error("o executável restaurado difere do original")
				}
				if len(a.Files) != 1 || a.Files[0].Path != "README.txt" {
					t.Fatalf("arquivos: %+v", a.Files)
				}
				if err := a.Extract(a.Files[0], &readme); err != nil || readme.String() != "Reading from EVB!" {
					t.Errorf("%q %v", readme.String(), err)
				}
			})
		}
	}
}

// As árvores foram extraídas também pelo evbunpack, de onde vêm os hashes.
func TestExtractNestedAndCompressedFiles(t *testing.T) {
	want := map[string]string{
		"www/js/rpg_core.js":       "e07dc95585f45325118eeb47767a85835c994b5b65e0fa3ad0740299e4b0ea0f",
		"www/data/Mapa çã 日本.json": "c304fa8bbbbdf48ac0c25780ff16abc8078618352bdea18d73543cee2da4fdee",
		"www/vazio.txt":            "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"Game.ini":                 "98cb92ef0d6bc04f6ea33b068b864447877d82ffbe8a43d646f3c39e237cbf4c",
	}
	for _, name := range []string{"tree_new", "tree_legacy"} {
		t.Run(name, func(t *testing.T) {
			a, err := openBytes(t, fixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			if len(a.Files) != len(want) {
				t.Errorf("%d arquivos, esperava %d", len(a.Files), len(want))
			}
			for _, f := range a.Files {
				h := sha256.New()
				if err := a.Extract(f, h); err != nil {
					t.Errorf("%s: %v", f.Path, err)
				}
				if got := hex.EncodeToString(h.Sum(nil)); got != want[f.Path] {
					t.Errorf("%s: conteúdo errado", f.Path)
				}
			}
		})
	}
}

func TestOpenRefusesOtherExecutables(t *testing.T) {
	for name, data := range map[string][]byte{
		"exe comum": fixture(t, "x64_original"),
		"texto":     []byte("não é um executável"),
		"vazio":     nil,
	} {
		if _, err := openBytes(t, data); !errors.Is(err, ErrNotPacked) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Um download incompleto ou corrompido tem de virar erro, não pânico.
func FuzzOpen(f *testing.F) {
	f.Add(uint32(0x3200+0x16a+64), byte(0xff), uint32(1<<20))
	f.Add(uint32(0x130), byte(0x80), uint32(1<<20))
	f.Add(uint32(0), byte(0), uint32(0x3400))
	f.Fuzz(func(t *testing.T, pos uint32, x byte, size uint32) {
		for _, name := range []string{"tree_new", "tree_legacy"} {
			data := fixture(t, name)
			data = data[:min(int(size), len(data))]
			if len(data) > 0 {
				data[int(pos)%min(len(data), 0x20000)] ^= x
			}
			a, err := openBytes(t, data)
			if err != nil {
				continue
			}
			a.Restore(io.Discard)
			for _, file := range a.Files {
				a.Extract(file, io.Discard)
			}
		}
	})
}

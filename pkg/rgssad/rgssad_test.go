package rgssad

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

var files = []struct {
	name string
	data []byte
}{
	{`Data\Items.rvdata2`, []byte("\x04\x08[\x00conteúdo com tamanho ímpar")},
	{`Graphics\Titles\título.png`, bytes.Repeat([]byte{1, 2, 3, 4, 5}, 100)},
	{`vazio.txt`, nil},
}

func xorData(data []byte, key uint32) []byte {
	out := bytes.Clone(data)
	for i := range out {
		out[i] ^= byte(key >> (8 * (i % 4)))
		if i%4 == 3 {
			key = key*7 + 3
		}
	}
	return out
}

func buildV1() []byte {
	out := []byte("RGSSAD\x00\x01")
	key := uint32(0xDEADCAFE)
	step := func() uint32 { k := key; key = key*7 + 3; return k }
	for _, f := range files {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(f.name))^step())
		for i := range len(f.name) {
			out = append(out, f.name[i]^byte(step()))
		}
		out = binary.LittleEndian.AppendUint32(out, uint32(len(f.data))^step())
		out = append(out, xorData(f.data, key)...)
	}
	return out
}

func buildV3() []byte {
	const seed = 0x1234567
	key := uint32(seed*9 + 3)
	size := 12 + 4*4
	for _, f := range files {
		size += 16 + len(f.name)
	}
	out := binary.LittleEndian.AppendUint32([]byte("RGSSAD\x00\x03"), seed)
	var body []byte
	for i, f := range files {
		fileKey := uint32(0xABCDEF01 + i)
		for _, v := range []uint32{uint32(size + len(body)), uint32(len(f.data)), fileKey, uint32(len(f.name))} {
			out = binary.LittleEndian.AppendUint32(out, v^key)
		}
		for j := range len(f.name) {
			out = append(out, f.name[j]^byte(key>>(8*(j%4))))
		}
		body = append(body, xorData(f.data, fileKey)...)
	}
	for range 4 {
		out = binary.LittleEndian.AppendUint32(out, key)
	}
	return append(out, body...)
}

func TestReadAllVersions(t *testing.T) {
	for name, raw := range map[string][]byte{"Game.rgssad": buildV1(), "Game.rgss3a": buildV3()} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a, err := Open(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer a.Close()
		if len(a.Entries) != len(files) {
			t.Fatalf("%s: %d entradas", name, len(a.Entries))
		}
		for i, e := range a.Entries {
			got, err := a.Read(e)
			if err != nil || !bytes.Equal(got, files[i].data) {
				t.Errorf("%s/%s: conteúdo difere (%v)", name, e.Path, err)
			}
		}
		if a.Entries[1].Path != "Graphics/Titles/título.png" {
			t.Errorf("%s: caminho %q", name, a.Entries[1].Path)
		}
	}
}

func TestTruncatedIndexFails(t *testing.T) {
	raw := buildV3()
	path := filepath.Join(t.TempDir(), "x")
	os.WriteFile(path, raw[:40], 0o644)
	if _, err := Open(path); err == nil {
		t.Error("esperava erro")
	}
}

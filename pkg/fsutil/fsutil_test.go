package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadFileRefusesWhatWouldHangOrFillTheMemory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Game.ini")
	if err := os.WriteFile(path, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFile(path, 5); err != nil || string(data) != "12345" {
		t.Errorf("no limite: %q, %v", data, err)
	}
	if data, err := ReadFile(path, 4); err == nil {
		t.Errorf("passou do limite e veio %q", data)
	}
	if _, err := ReadFile(dir, 5); err == nil {
		t.Error("uma pasta não é um arquivo comum")
	}
	if _, err := ReadFile(filepath.Join(dir, "falta"), 5); !os.IsNotExist(err) {
		t.Errorf("a falta do arquivo precisa ser reconhecível: %v", err)
	}
}

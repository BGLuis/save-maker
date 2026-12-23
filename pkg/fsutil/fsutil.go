// Package fsutil reúne a gravação segura de arquivos usada pelos editores e
// extratores.
package fsutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Backup copia path para path.bak, se path existir.
func Backup(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := WriteAtomic(path+".bak", data); err != nil {
		return fmt.Errorf("não foi possível criar o backup: %w", err)
	}
	return nil
}

// WriteAtomic grava por arquivo temporário e renomeação, para que uma queda no
// meio não deixe um arquivo pela metade.
func WriteAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Sync(), tmp.Chmod(mode), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// SameFile informa se a e b são o mesmo arquivo, mesmo por caminhos ou links
// diferentes.
func SameFile(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// Extract grava sob dir um arquivo vindo de um pacote. rel usa '/' e é recusado
// se apontar para fora de dir.
func Extract(dir, rel string, write func(io.Writer) error) error {
	local := filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/"))
	if !filepath.IsLocal(local) {
		return fmt.Errorf("caminho inseguro no pacote: %q", rel)
	}
	dst := filepath.Join(dir, local)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if err := errors.Join(write(f), f.Close()); err != nil {
		os.Remove(dst)
		return fmt.Errorf("%s: %w", rel, err)
	}
	return nil
}

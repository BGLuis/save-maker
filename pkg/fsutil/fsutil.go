// Package fsutil reúne a gravação segura de arquivos usada pelos editores e
// extratores.
package fsutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Backup copia path para path.bak, se path existir.
func Backup(path string) error {
	_, err := BackupKeeping(path)
	return err
}

// BackupKeeping é Backup sem passar por cima dos arquivos em keep: se path.bak for um
// deles, a cópia vai para o primeiro nome livre com mais um .bak no fim. Devolve o
// nome da cópia, vazio se path não existir.
func BackupKeeping(path string, keep ...string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	name := path + ".bak"
	if slices.ContainsFunc(keep, func(k string) bool { return SameFile(name, k) }) {
		for err == nil {
			name += ".bak"
			_, err = os.Lstat(name)
		}
	}
	if err := WriteAtomic(name, data); err != nil {
		return "", fmt.Errorf("não foi possível criar o backup: %w", err)
	}
	return name, nil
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

// ReadFile lê um arquivo comum de até limit bytes. Serve às leituras que ninguém
// pediu: um pipe não acabaria nunca, e um arquivo enorme esgotaria a memória.
func ReadFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s não é um arquivo comum", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, fmt.Errorf("%s é grande demais", filepath.Base(path))
	}
	return data, err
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

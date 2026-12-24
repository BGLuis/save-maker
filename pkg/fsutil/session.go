package fsutil

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Session grava arquivos com uma cópia do que havia antes. O que já estava num destino
// é copiado uma vez só; o que a própria sessão gravou, nunca, e o que outro programa
// gravou lá depois ganha a sua cópia. Nenhuma cai sobre um arquivo que a sessão abriu,
// gravou ou copiou: ele pode ser o único com o original.
type Session struct {
	own     []string
	targets []target
}

type target struct {
	path, backup string            // backup é a última cópia de path
	written      [sha256.Size]byte // o conteúdo que a sessão deixou em path
}

// Keep protege das próximas cópias o arquivo path. Resolve os links já, porque uma
// cópia pode trocar o link.
func (s *Session) Keep(path string) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	s.own = append(s.own, path)
}

// Write grava data em path. Devolve o nome da cópia que guarda o conteúdo trocado,
// vazio se nenhuma guarda: path não existia, ou o conteúdo era desta sessão.
func (s *Session) Write(path string, data []byte) (string, error) {
	t, backup, err := s.target(path)
	if err != nil {
		return "", err
	}
	if err := WriteAtomic(path, data); err != nil {
		return "", err
	}
	t.written = sha256.Sum256(data)
	return backup, nil
}

// target copia path, a menos que ele tenha o que a sessão gravou ou o que já está na
// última cópia, e devolve o nome da cópia. Um link no lugar da cópia não serve: pode
// apontar para o próprio path.
func (s *Session) target(path string) (*target, string, error) {
	i := slices.IndexFunc(s.targets, func(t target) bool { return t.path == path || stands(path, t.path) })
	if i < 0 {
		s.own = append(s.own, path)
		i, s.targets = len(s.targets), append(s.targets, target{path: path})
	}
	t := &s.targets[i]
	data, err := os.ReadFile(path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return nil, "", err
	}
	if missing || sha256.Sum256(data) == t.written {
		return t, "", nil
	}
	if info, err := os.Lstat(t.backup); err == nil && info.Mode().IsRegular() {
		if copied, err := os.ReadFile(t.backup); err == nil && bytes.Equal(copied, data) {
			return t, t.backup, nil
		}
	}
	name, err := s.backup(path, data)
	if err != nil {
		return nil, "", err
	}
	t.backup, s.own = name, append(s.own, name)
	return t, name, nil
}

// backup grava data, o conteúdo de path, em path.bak ou, se esse for da sessão, no
// primeiro nome livre com mais um .bak no fim.
func (s *Session) backup(path string, data []byte) (string, error) {
	name := path + ".bak"
	if !stands(name, path) && slices.ContainsFunc(s.own, func(own string) bool { return stands(name, own) }) {
		for {
			name += ".bak"
			if _, err := os.Lstat(name); err != nil {
				break
			}
		}
	}
	if err := WriteAtomic(name, data); err != nil {
		return "", fmt.Errorf("não foi possível criar o backup: %w", err)
	}
	return name, nil
}

// stands informa se o que está em name é o próprio arquivo file. Um link em name não
// é: gravar ali troca o link, e o arquivo apontado fica como estava.
func stands(name, file string) bool {
	x, errX := os.Lstat(name)
	y, errY := os.Stat(file)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

package fsutil

import (
	"errors"
	"fmt"
	"os"
	"slices"
)

// Session grava arquivos com uma cópia do que havia antes. Cada destino é copiado
// uma vez só, antes da primeira gravação, e a cópia nunca cai sobre um arquivo que a
// sessão abriu, gravou ou copiou: ele pode ser o único com o original.
type Session struct {
	own     []string
	targets []target
}

type target struct{ path, backup string }

// Keep protege path das próximas cópias.
func (s *Session) Keep(path string) { s.own = append(s.own, path) }

// Write grava data em path. Devolve o nome da cópia que guarda o conteúdo trocado,
// vazio se nenhuma guarda: path não existia, ou o conteúdo era desta sessão.
func (s *Session) Write(path string, data []byte) (string, error) {
	t, err := s.target(path)
	if err != nil {
		return "", err
	}
	if err := WriteAtomic(path, data); err != nil {
		return "", err
	}
	backup := t.backup
	t.backup = ""
	return backup, nil
}

// target copia path se ainda não for um destino da sessão. Fica anotado antes da
// gravação: se ela falhar, a nova tentativa usa a mesma cópia.
func (s *Session) target(path string) (*target, error) {
	i := slices.IndexFunc(s.targets, func(t target) bool { return t.path == path || stands(path, t.path) })
	if i < 0 {
		backup, err := s.backup(path)
		if err != nil {
			return nil, err
		}
		s.own = append(s.own, path, backup)
		i, s.targets = len(s.targets), append(s.targets, target{path, backup})
	}
	return &s.targets[i], nil
}

// backup copia path, se existir, para path.bak ou, se esse for da sessão, para o
// primeiro nome livre com mais um .bak no fim.
func (s *Session) backup(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	name := path + ".bak"
	if !stands(name, path) && slices.ContainsFunc(s.own, func(own string) bool { return stands(name, own) }) {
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

// stands informa se o que está em name é o próprio arquivo file. Um link em name não
// é: gravar ali troca o link, e o arquivo apontado fica como estava.
func stands(name, file string) bool {
	x, errX := os.Lstat(name)
	y, errY := os.Stat(file)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

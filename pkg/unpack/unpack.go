// Package unpack extrai os pacotes em que os jogos são distribuídos.
package unpack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/save-maker/pkg/enigma"
	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/rgssad"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
)

// ErrUnknown indica um arquivo que não é um pacote reconhecido.
var ErrUnknown = errors.New("nenhum pacote reconhecido (.rgssad, .rgss2a, .rgss3a, .wolf ou .exe do Enigma Virtual Box)")

type file struct {
	path    string
	extract func(io.Writer) error
}

type archive struct {
	kind  string
	files []file
	close func() error
}

func open(path string) (*archive, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".rgssad", ".rgss2a", ".rgss3a":
		a, err := rgssad.Open(path)
		if err != nil {
			return nil, err
		}
		out := &archive{kind: "RGSSAD", close: a.Close}
		for _, e := range a.Entries {
			out.files = append(out.files, file{e.Path, contents(func() ([]byte, error) { return a.Read(e) })})
		}
		return out, nil
	case ".wolf":
		a, err := dxa.Open(path, nil)
		if err != nil {
			return nil, err
		}
		out := &archive{kind: "Wolf RPG (DXA)", close: a.Close}
		for _, e := range a.Entries {
			out.files = append(out.files, file{e.Path, contents(func() ([]byte, error) { return a.Read(e) })})
		}
		return out, nil
	case ".exe":
		a, err := enigma.Open(path)
		if err != nil {
			return nil, err
		}
		out := &archive{kind: "Enigma Virtual Box", close: a.Close}
		for _, f := range a.Files {
			out.files = append(out.files, file{f.Path, func(w io.Writer) error { return a.Extract(f, w) }})
		}
		// Por último, para que os arquivos do jogo saiam mesmo se a restauração
		// do executável falhar.
		out.files = append(out.files, file{filepath.Base(path), a.Restore})
		return out, nil
	}
	return nil, ErrUnknown
}

func contents(read func() ([]byte, error)) func(io.Writer) error {
	return func(w io.Writer) error {
		data, err := read()
		if err != nil {
			return err
		}
		_, err = io.Copy(w, bytes.NewReader(data))
		return err
	}
}

// Kind identifica o tipo de pacote, ou devolve "".
func Kind(path string) string {
	a, err := open(path)
	if err != nil {
		return ""
	}
	a.close()
	return a.kind
}

// Find lista os pacotes de um jogo: na raiz e em Data.
func Find(root string) []string {
	var out []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && !strings.EqualFold(d.Name(), "data") {
				return fs.SkipDir
			}
			return nil
		}
		if Kind(path) != "" {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// Result resume a extração de um pacote.
type Result struct {
	Archive string
	Kind    string
	Files   int
	Out     string
}

// Progress recebe o andamento da extração.
type Progress func(done, total int, path string)

// Unpack extrai um pacote, ou todos os de uma pasta de jogo, sem alterar os
// originais. Sem out, cada pacote vai para <nome>_extraido ao lado dele.
func Unpack(path, out string, progress Progress) ([]Result, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	archives := []string{path}
	if info.IsDir() {
		if archives = Find(path); len(archives) == 0 {
			return nil, fmt.Errorf("%s: %w", path, ErrUnknown)
		}
	}
	var results []Result
	for _, a := range archives {
		dir := out
		switch {
		case dir == "":
			dir = strings.TrimSuffix(a, filepath.Ext(a)) + "_extraido"
			// Um jogo pode trazer um link com esse nome, que levaria a extração para
			// fora dele. O destino que o usuário escolhe pode ser um link.
			if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
				return results, fmt.Errorf("o destino %s já existe e não é uma pasta", dir)
			}
		case len(archives) > 1:
			dir = filepath.Join(out, strings.TrimSuffix(filepath.Base(a), filepath.Ext(a)))
		}
		r, err := unpackOne(a, dir, progress)
		if err != nil {
			return results, fmt.Errorf("%s: %w", filepath.Base(a), err)
		}
		results = append(results, r)
	}
	return results, nil
}

func unpackOne(path, out string, progress Progress) (Result, error) {
	a, err := open(path)
	if err != nil {
		return Result{}, err
	}
	defer a.close()
	// Sem conseguir listar o destino, não dá para saber se há links dentro dele.
	entries, err := os.ReadDir(out)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Result{}, fmt.Errorf("não foi possível conferir a pasta de destino: %w", err)
	}
	if len(entries) > 0 {
		return Result{}, fmt.Errorf("a pasta de destino %s já existe e não está vazia", out)
	}
	res := Result{Archive: path, Kind: a.kind, Out: out}
	for i, f := range a.files {
		if err := fsutil.Extract(out, f.path, f.extract); err != nil {
			return res, err
		}
		res.Files++
		if progress != nil {
			progress(i+1, len(a.files), f.path)
		}
	}
	return res, nil
}

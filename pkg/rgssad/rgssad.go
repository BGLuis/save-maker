// Package rgssad lê os arquivos criptografados do RPG Maker XP (.rgssad),
// VX (.rgss2a) e VX Ace (.rgss3a).
package rgssad

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const magic = "RGSSAD\x00"

// ErrNotArchive indica que o arquivo não é um RGSSAD.
var ErrNotArchive = errors.New("não é um arquivo RGSSAD")

// Entry é um arquivo guardado no pacote.
type Entry struct {
	Path string // com '/'
	Size int64

	offset int64
	key    uint32
}

// Archive é um pacote aberto.
type Archive struct {
	Version int
	Entries []Entry

	file *os.File
	size int64
}

func next(key uint32) uint32 { return key*7 + 3 }

// Open lê o índice do pacote.
func Open(path string) (*Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	a := &Archive{file: f}
	if err := a.index(); err != nil {
		f.Close()
		return nil, err
	}
	return a, nil
}

// Close libera o arquivo.
func (a *Archive) Close() error { return a.file.Close() }

func (a *Archive) index() error {
	info, err := a.file.Stat()
	if err != nil {
		return err
	}
	a.size = info.Size()
	var head [8]byte
	if _, err := io.ReadFull(a.file, head[:]); err != nil || string(head[:7]) != magic {
		return ErrNotArchive
	}
	a.Version = int(head[7])
	switch a.Version {
	case 1, 2:
		return a.indexV1()
	case 3:
		return a.indexV3()
	}
	return fmt.Errorf("versão %d de RGSSAD não suportada", a.Version)
}

func (a *Archive) add(e Entry) error {
	if e.offset < 0 || e.Size > a.size-e.offset {
		return fmt.Errorf("índice corrompido: %q aponta para fora do arquivo", e.Path)
	}
	e.Path = strings.ReplaceAll(e.Path, `\`, "/")
	a.Entries = append(a.Entries, e)
	return nil
}

func (a *Archive) read(n int, off int64) ([]byte, error) {
	b := make([]byte, n)
	if _, err := a.file.ReadAt(b, off); err != nil {
		return nil, fmt.Errorf("índice truncado: %w", err)
	}
	return b, nil
}

const maxName = 4096

func (a *Archive) indexV1() error {
	key := uint32(0xDEADCAFE)
	for off := int64(8); off < a.size; {
		b, err := a.read(4, off)
		if err != nil {
			return err
		}
		size := binary.LittleEndian.Uint32(b) ^ key
		key = next(key)
		if size == 0 || size > maxName {
			return errors.New("índice corrompido: tamanho de nome inválido")
		}
		name, err := a.read(int(size), off+4)
		if err != nil {
			return err
		}
		for i := range name {
			name[i] ^= byte(key)
			key = next(key)
		}
		off += 4 + int64(size)
		if b, err = a.read(4, off); err != nil {
			return err
		}
		e := Entry{Path: string(name), Size: int64(binary.LittleEndian.Uint32(b) ^ key), offset: off + 4}
		key = next(key)
		e.key = key
		if err := a.add(e); err != nil {
			return err
		}
		off += 4 + e.Size
	}
	return nil
}

func (a *Archive) indexV3() error {
	b, err := a.read(4, 8)
	if err != nil {
		return err
	}
	key := binary.LittleEndian.Uint32(b)*9 + 3
	for off := int64(12); ; {
		b, err := a.read(16, off)
		if err != nil {
			return err
		}
		field := func(i int) uint32 { return binary.LittleEndian.Uint32(b[4*i:]) ^ key }
		if field(0) == 0 {
			return nil
		}
		if field(3) > maxName {
			return errors.New("índice corrompido: tamanho de nome inválido")
		}
		name, err := a.read(int(field(3)), off+16)
		if err != nil {
			return err
		}
		for i := range name {
			name[i] ^= byte(key >> (8 * (i % 4)))
		}
		if err := a.add(Entry{Path: string(name), Size: int64(field(1)), offset: int64(field(0)), key: field(2)}); err != nil {
			return err
		}
		off += 16 + int64(len(name))
	}
}

// Read devolve o conteúdo decifrado de uma entrada.
func (a *Archive) Read(e Entry) ([]byte, error) {
	data := make([]byte, e.Size)
	if _, err := a.file.ReadAt(data, e.offset); err != nil {
		return nil, err
	}
	key := e.key
	for i := range data {
		data[i] ^= byte(key >> (8 * (i % 4)))
		if i%4 == 3 {
			key = next(key)
		}
	}
	return data, nil
}

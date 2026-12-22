// Package enigma desempacota executáveis do Enigma Virtual Box: extrai os
// arquivos embutidos e restaura o executável original.
//
// Portado para Go de evbunpack (https://github.com/mos9527/evbunpack), sob a
// licença Apache 2.0 (ver LICENSE neste diretório). Diferenças: a versão do
// empacotador é detectada, a tabela de exceções intacta não é movida e os
// campos SizeOfImage e SizeOfHeaders voltam ao valor original.
package enigma

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf16"
)

// ErrNotPacked indica um arquivo que não saiu do Enigma Virtual Box.
var ErrNotPacked = errors.New("não é um executável do Enigma Virtual Box")

var errTable = errors.New("tabela de arquivos do Enigma corrompida ou de versão não suportada")

const (
	typeFile   = 2
	typeFolder = 3

	// Nas versões antigas o nó principal mede só a si mesmo e cada conteúdo vem
	// logo após o seu nó; nas novas ele mede a tabela inteira.
	legacyMainSize = 15

	maxDepth = 128
)

var le = binary.LittleEndian

// File é um arquivo embutido no executável.
type File struct {
	Path   string // com '/', relativo à pasta do jogo
	Size   int64
	offset int64
	stored int64
}

// Archive é um executável empacotado aberto.
type Archive struct {
	Files []File
	f     *os.File
	size  int64
	image *image
}

// Open lê a tabela de arquivos do executável em path.
func Open(path string) (*Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	a := &Archive{f: f}
	if err := a.load(); err != nil {
		f.Close()
		return nil, err
	}
	return a, nil
}

// Close fecha o executável.
func (a *Archive) Close() error { return a.f.Close() }

func (a *Archive) load() error {
	st, err := a.f.Stat()
	if err != nil {
		return err
	}
	a.size = st.Size()
	if a.image, err = readImage(a.f, a.size); err != nil {
		return err
	}
	start := int64(a.image.enigma1.raw)
	head := make([]byte, min(1<<16, a.image.enigma1.rawSize))
	n, err := a.f.ReadAt(head, start)
	if err != nil && err != io.EOF {
		return err
	}
	magic := bytes.Index(head[:n], []byte("EVB\x00"))
	if magic < 0 {
		return fmt.Errorf("%w: há seções do Enigma, mas nenhum arquivo embutido", ErrNotPacked)
	}
	return a.readTable(start + int64(magic) + 64)
}

type node struct {
	size    int64
	objects uint32
	name    string
	kind    byte
	end     int64 // posição logo após o tipo
}

func (a *Archive) node(pos int64) (node, error) {
	buf := make([]byte, 1024)
	n, err := a.f.ReadAt(buf, pos)
	if err != nil && err != io.EOF {
		return node{}, err
	}
	buf = buf[:n]
	if len(buf) < 16 {
		return node{}, errTable
	}
	out := node{size: int64(le.Uint32(buf)), objects: le.Uint32(buf[12:])}
	var name []uint16
	for i := 16; i+2 < len(buf); i += 2 {
		c := le.Uint16(buf[i:])
		if c == 0 {
			out.name, out.kind, out.end = string(utf16.Decode(name)), buf[i+2], pos+int64(i)+3
			return out, nil
		}
		name = append(name, c)
	}
	return node{}, errTable
}

func (a *Archive) readTable(pos int64) error {
	main, err := a.node(pos)
	if err != nil {
		return err
	}
	t := &table{a: a, legacy: main.size == legacyMainSize}
	if t.legacy {
		t.pos = pos + main.size + 4
	} else {
		// O campo de tamanho de um nó novo começa no último byte do principal.
		t.pos = pos + 15
		t.content = pos + 16 + main.size - 12
	}
	return t.children(main.objects, "", 0)
}

type table struct {
	a       *Archive
	legacy  bool
	pos     int64
	content int64 // próximo conteúdo, no layout novo
}

func (t *table) children(count uint32, dir string, depth int) error {
	if depth > maxDepth {
		return errTable
	}
	for range count {
		n, err := t.a.node(t.pos)
		if err != nil {
			return err
		}
		switch n.kind {
		case typeFolder:
			if t.legacy {
				t.pos += n.size + 4
			} else {
				t.pos = n.end + 25
			}
			sub := dir
			if n.name != "%DEFAULT FOLDER%" {
				sub += n.name + "/"
			}
			if err := t.children(n.objects, sub, depth+1); err != nil {
				return err
			}
		case typeFile:
			if err := t.file(n, dir); err != nil {
				return err
			}
		default:
			return errTable
		}
	}
	return nil
}

func (t *table) file(n node, dir string) error {
	info, storedAt, length := n.end, int64(49), int64(53)
	if t.legacy {
		length = 49
		info, storedAt = t.pos+n.size+4-length, 41
	}
	buf := make([]byte, length)
	if _, err := t.a.f.ReadAt(buf, info); err != nil {
		return errTable
	}
	f := File{Path: dir + n.name, Size: int64(le.Uint32(buf[2:])), stored: int64(le.Uint32(buf[storedAt:]))}
	t.pos = info + length
	if t.legacy {
		f.offset = t.pos
		t.pos += f.stored
	} else {
		f.offset = t.content
		t.content += f.stored
	}
	if f.offset < 0 || f.offset+f.stored > t.a.size {
		return errTable
	}
	t.a.Files = append(t.a.Files, f)
	return nil
}

// Extract grava em w o conteúdo de um arquivo embutido.
func (a *Archive) Extract(f File, w io.Writer) error {
	r := io.NewSectionReader(a.f, f.offset, f.stored)
	if f.Size == f.stored {
		_, err := io.Copy(w, r)
		return err
	}
	var head [8]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return errPacked
	}
	blocks := int64(le.Uint32(head[:])) - 8
	if blocks < 4 || blocks > f.stored-8 {
		return errPacked
	}
	sizes := make([]byte, blocks)
	if _, err := io.ReadFull(r, sizes); err != nil {
		return err
	}
	written := int64(0)
	// Registros de 12 bytes que começam pelo tamanho comprimido; o último pode
	// vir só com esse campo.
	for i := 0; written < f.Size; i += 12 {
		if i+4 > len(sizes) {
			return errPacked
		}
		size := int64(le.Uint32(sizes[i:]))
		if size > f.stored {
			return errPacked
		}
		packed := make([]byte, size)
		if _, err := io.ReadFull(r, packed); err != nil {
			return errPacked
		}
		data, err := depack(packed, int(f.Size-written))
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		written += int64(len(data))
	}
	return nil
}

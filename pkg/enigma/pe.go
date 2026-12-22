package enigma

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

// Diretórios de dados do cabeçalho PE.
const (
	dirImport    = 1
	dirException = 3
	dirReloc     = 5
	dirTLS       = 9
)

const (
	sectionHeaderSize = 40
	sectionWritable   = 0x80000000
	exceptionSize     = 12 // RUNTIME_FUNCTION de x64
)

type section struct {
	name                    string
	va, vsize, raw, rawSize uint32
	flags                   uint32
}

func (s section) contains(rva uint32) bool {
	return rva >= s.va && rva-s.va < max(s.vsize, s.rawSize)
}

// image descreve os cabeçalhos do executável empacotado. As posições são do
// arquivo.
type image struct {
	r                io.ReaderAt
	size             int64
	count            int // posição de NumberOfSections
	optional         int
	dirs             int
	table            int // cabeçalhos de seção
	x64              bool
	sections         []section // as do programa original
	enigma1, enigma2 section
}

func readImage(r io.ReaderAt, size int64) (*image, error) {
	head := make([]byte, min(size, 1<<16))
	if _, err := r.ReadAt(head, 0); err != nil && err != io.EOF {
		return nil, err
	}
	if len(head) < 64 || string(head[:2]) != "MZ" {
		return nil, ErrNotPacked
	}
	pe := int64(le.Uint32(head[60:]))
	if pe+24 > int64(len(head)) || string(head[pe:pe+4]) != "PE\x00\x00" {
		return nil, ErrNotPacked
	}
	im := &image{r: r, size: size, count: int(pe) + 6, optional: int(pe) + 24}
	im.table = im.optional + int(le.Uint16(head[pe+20:]))
	n := int(le.Uint16(head[im.count:]))
	if im.table+n*sectionHeaderSize > len(head) {
		return nil, ErrNotPacked
	}
	im.x64 = le.Uint16(head[im.optional:]) == 0x20b
	im.dirs = im.optional + 96
	if im.x64 {
		im.dirs += 16
	}
	for i := range n {
		h := head[im.table+i*sectionHeaderSize:]
		im.sections = append(im.sections, section{
			name:  string(bytes.TrimRight(h[:8], "\x00")),
			vsize: le.Uint32(h[8:]), va: le.Uint32(h[12:]),
			rawSize: le.Uint32(h[16:]), raw: le.Uint32(h[20:]), flags: le.Uint32(h[36:]),
		})
	}
	if n < 3 || im.dirs+16*8 > im.table ||
		im.sections[n-2].name != ".enigma1" || im.sections[n-1].name != ".enigma2" {
		return nil, ErrNotPacked
	}
	im.enigma1, im.enigma2 = im.sections[n-2], im.sections[n-1]
	im.sections = im.sections[:n-2]
	return im, nil
}

// owner devolve a seção original que contém rva.
func (im *image) owner(rva uint32) *section {
	for i := range im.sections {
		if im.sections[i].contains(rva) {
			return &im.sections[i]
		}
	}
	return nil
}

// at devolve os dados do programa a partir de rva, até o fim da seção.
func (im *image) at(data []byte, rva uint32) []byte {
	s := im.owner(rva)
	if s == nil || rva-s.va >= s.rawSize {
		return nil
	}
	return s.bytes(data)[rva-s.va:]
}

func (s section) bytes(data []byte) []byte {
	start := min(uint64(s.raw), uint64(len(data)))
	return data[start:min(start+uint64(s.rawSize), uint64(len(data)))]
}

// Restore grava em w o executável como era antes de ser empacotado, com os
// dados que ele tivesse depois da última seção.
func (a *Archive) Restore(w io.Writer) error {
	im := a.image
	if int64(im.enigma1.raw) > a.size {
		return errRestore("seções fora do arquivo")
	}
	data := make([]byte, im.enigma1.raw)
	if _, err := io.ReadFull(io.NewSectionReader(a.f, 0, a.size), data); err != nil {
		return err
	}
	if len(data) < im.table+(len(im.sections)+2)*sectionHeaderSize {
		return errRestore("cabeçalho incompleto")
	}
	if err := im.restore(data); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	end := int64(im.enigma2.raw) + int64(im.enigma2.rawSize)
	_, err := io.Copy(w, io.NewSectionReader(a.f, end, max(0, a.size-end)))
	return err
}

func errRestore(why string) error {
	return fmt.Errorf("não foi possível restaurar o executável original: %s", why)
}

func (im *image) restore(data []byte) error {
	saved := make([]byte, 512)
	if _, err := im.r.ReadAt(saved, int64(im.enigma1.raw)); err != nil {
		return err
	}
	fields, err := im.directories(data, saved)
	if err != nil {
		return err
	}
	im.setDir(data, dirImport, le.Uint32(fields), le.Uint32(fields[4:]))
	im.setDir(data, dirReloc, le.Uint32(fields[8:]), le.Uint32(fields[12:]))
	tls, tlsSize := im.findTLS(data, saved)
	im.setDir(data, dirTLS, tls, tlsSize)
	if err := im.restoreExceptions(data); err != nil {
		return err
	}

	le.PutUint16(data[im.count:], uint16(len(im.sections)))
	clear(data[im.table+len(im.sections)*sectionHeaderSize:][:2*sectionHeaderSize])
	opt := data[im.optional:]
	align := max(le.Uint32(opt[32:]), 1)
	last := im.sections[len(im.sections)-1]
	le.PutUint32(opt[56:], (last.va+last.vsize+align-1)/align*align)
	headers := le.Uint32(opt[60:])
	for _, s := range im.sections {
		if s.rawSize > 0 {
			headers = min(headers, s.raw)
		}
	}
	le.PutUint32(opt[60:], headers)
	return nil
}

func (im *image) dir(data []byte, i int) (rva, size uint32) {
	return le.Uint32(data[im.dirs+i*8:]), le.Uint32(data[im.dirs+i*8+4:])
}

func (im *image) setDir(data []byte, i int, rva, size uint32) {
	le.PutUint32(data[im.dirs+i*8:], rva)
	le.PutUint32(data[im.dirs+i*8+4:], size)
}

// directories localiza no início de .enigma1 os diretórios de importação e de
// realocação originais. A posição muda a cada versão do empacotador; o que a
// identifica é apontar para uma tabela de importação de verdade.
func (im *image) directories(data, saved []byte) ([]byte, error) {
	for off := 16; off+16 <= len(saved); off += 4 {
		f := saved[off:]
		reloc, relocSize := le.Uint32(f[8:]), le.Uint32(f[12:])
		noReloc := reloc == 0 && relocSize == 0
		if le.Uint32(f[4:]) > 0 && (noReloc || im.owner(reloc) != nil) && im.isImport(data, le.Uint32(f)) {
			return f, nil
		}
	}
	return nil, errRestore("diretórios originais não encontrados (versão do Enigma não suportada?)")
}

func (im *image) isImport(data []byte, rva uint32) bool {
	d := im.at(data, rva)
	if len(d) < 20 {
		return false
	}
	name, _, ok := bytes.Cut(im.at(data, le.Uint32(d[12:])), []byte{0})
	if !ok || len(name) < 3 || len(name) > 260 || !bytes.Contains(name, []byte(".")) {
		return false
	}
	return !bytes.ContainsFunc(name, func(r rune) bool { return r <= ' ' || r > '~' })
}

// findTLS procura o diretório TLS original pelos campos que o empacotador
// copiou para o seu (início, fim e índice; as callbacks ele troca).
func (im *image) findTLS(data, saved []byte) (rva, size uint32) {
	pattern, size := saved[:12], 24
	if im.x64 {
		pattern, size = saved[:24], 40
	}
	if len(bytes.Trim(pattern, "\x00")) == 0 {
		return 0, 0
	}
	for _, s := range im.sections {
		if i := bytes.Index(s.bytes(data), pattern); i >= 0 {
			return s.va + uint32(i), size
		}
	}
	return 0, 0
}

// restoreExceptions devolve ao programa a tabela de exceções, que as versões
// novas zeram no lugar original e juntam à do carregador em .enigma2.
func (im *image) restoreExceptions(data []byte) error {
	rva, size := im.dir(data, dirException)
	if size == 0 || im.owner(rva) != nil {
		return nil
	}
	var table []byte
	if s := im.enigma2; im.x64 && s.contains(rva) {
		table = make([]byte, min(int64(size), int64(s.rawSize), im.size))
		n, err := im.r.ReadAt(table, int64(s.raw)+int64(rva-s.va))
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		table = table[:n]
	}
	used := 0
	for used+exceptionSize <= len(table) && im.owner(le.Uint32(table[used:])) != nil {
		used += exceptionSize
	}
	table = table[:used]
	if used == 0 {
		im.setDir(data, dirException, 0, 0)
		return nil
	}
	place := func(s section) bool {
		dst := s.bytes(data)
		for off := 0; off < len(dst); {
			i := bytes.Index(dst[off:], make([]byte, used))
			if i < 0 {
				return false
			}
			if off += i; off%4 == 0 {
				copy(dst[off:], table)
				im.setDir(data, dirException, s.va+uint32(off), uint32(used))
				return true
			}
			off += 4 - off%4
		}
		return false
	}
	for _, s := range im.sections {
		if s.name == ".pdata" && place(s) {
			return nil
		}
	}
	// Zeros em seção gravável podem ser variáveis do programa.
	for _, s := range im.sections {
		if s.flags&sectionWritable == 0 && place(s) {
			return nil
		}
	}
	return errRestore("não há onde recolocar a tabela de exceções")
}

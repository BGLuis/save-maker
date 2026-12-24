// Package oodle descomprime o fluxo que os usuários da Oodle chamam de Mermaid, como
// o Palworld o grava nos saves PlM.
//
// Portado para Go de kraken-decode (https://github.com/MaddisonM79/kraken-decode), sob
// a licença MIT (ver LICENSE neste diretório), que descreve o formato em
// docs/FORMAT.md. Diferença: o tamanho pedido é conferido com o do fluxo antes de
// reservar memória.
package oodle

import (
	"errors"
	"fmt"
	"slices"
)

const (
	blockSize = 1 << 18 // bytes descomprimidos por bloco
	chunkSize = 1 << 17
	halfSize  = 1 << 16
	// minBlock é o menor bloco: dois cabeçalhos e o byte que se repete nele todo.
	minBlock = 2 + 3 + 1
	// minOffset existe porque o formato copia de 8 em 8 bytes.
	minOffset = 8
	bytewise  = 10 // o tipo de fluxo do Palworld
)

var errCorrupt = errors.New("os dados comprimidos com Oodle estão corrompidos ou truncados")

func unsupported(what string) error {
	return fmt.Errorf("os dados usam uma parte do formato da Oodle que não é suportada: %s", what)
}

// Decode descomprime src, que precisa dar exatamente size bytes. O fluxo não guarda
// esse tamanho: ele vem do arquivo do jogo, e quem chama deve limitá-lo.
func Decode(src []byte, size int) ([]byte, error) {
	if size < 0 || (size-1)/blockSize > len(src)/minBlock {
		return nil, errCorrupt
	}
	dst := make([]byte, size)
	r := &reader{data: src}
	for at := 0; at < size; at += blockSize {
		if err := decodeBlock(r, dst[:min(size, at+blockSize)], at); err != nil {
			return nil, err
		}
	}
	if len(r.data) != 0 {
		return nil, errCorrupt
	}
	return dst, nil
}

// decodeBlock preenche dst a partir de start. O que vem antes já foi descomprimido, e
// as cópias podem buscar bytes lá.
func decodeBlock(r *reader, dst []byte, start int) error {
	out := dst[start:]
	flags, kind := r.be(1), r.be(1)
	switch {
	case r.err != nil:
		return r.err
	case flags&0x0F != 0x0C:
		return errCorrupt
	case flags&0x30 != 0 || kind&0x80 != 0:
		return unsupported("opções do bloco")
	case !slices.Contains([]uint64{5, 6, bytewise, 11, 12}, kind):
		return unsupported(fmt.Sprintf("fluxo do tipo %d", kind))
	}
	const stored = 0x40
	if flags&stored != 0 {
		copy(out, r.take(len(out)))
		return r.err
	}
	if kind != bytewise {
		return unsupported(fmt.Sprintf("fluxo do tipo %d", kind))
	}
	const sizeMask, repeated = 0x3FFFF, 0x40000
	word := r.be(3)
	if word&sizeMask == sizeMask {
		if b := r.take(1); r.err == nil && word&repeated != 0 {
			fill(out, b[0])
			return nil
		}
		return errCorrupt
	}
	group := r.take(int(word&sizeMask) + 1)
	switch {
	case r.err != nil:
		return r.err
	case len(group) > len(out):
		return errCorrupt
	case len(group) == len(out):
		copy(out, group)
		return nil
	}
	chunks := &reader{data: group}
	for at := start; at < len(dst); at += chunkSize {
		if err := decodeChunk(chunks, dst[:min(len(dst), at+chunkSize)], at); err != nil {
			return err
		}
	}
	if len(chunks.data) != 0 {
		return errCorrupt
	}
	return nil
}

func decodeChunk(r *reader, dst []byte, start int) error {
	out := dst[start:]
	const matches = 0x80
	if len(r.data) == 0 {
		return errCorrupt
	}
	if r.data[0]&matches == 0 {
		// Aqui um vetor sem compressão ou de cabeçalho curto não ocorre.
		if r.data[0]&0x70 == 0 {
			return unsupported("cabeçalho do trecho")
		}
		data := r.array(len(out), 0)
		if r.err == nil && len(data) != len(out) {
			return errCorrupt
		}
		copy(out, data)
		return r.err
	}
	word := r.be(3)
	mode, body := word>>19&0x0F, r.take(int(word&0x7FFFF))
	switch {
	case r.err != nil:
		return r.err
	case len(body) == len(out) && mode == 0:
		copy(out, body)
		return nil
	case len(body) == len(out):
		return errCorrupt
	case mode > 1:
		return unsupported("modo do trecho")
	}
	return decodeMatches(&reader{data: body}, dst, start, mode == 0)
}

// reader lê data do começo ao fim. Depois do primeiro erro só devolve zeros.
type reader struct {
	data []byte
	err  error
}

func (r *reader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *reader) take(n int) []byte {
	if r.err != nil || n > len(r.data) {
		r.fail(errCorrupt)
		return nil
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b
}

func (r *reader) be(n int) (v uint64) {
	for _, b := range r.take(n) {
		v = v<<8 | uint64(b)
	}
	return v
}

func (r *reader) le(n int) (v int) {
	for i, b := range r.take(n) {
		v |= int(b) << (8 * i)
	}
	return v
}

func fill(out []byte, b byte) {
	for i := range out {
		out[i] = b
	}
}

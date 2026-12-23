// Package wolf lê e edita saves do Wolf RPG Editor (.sav) e lê os nomes dos
// bancos de dados do jogo. O formato não é documentado; a estrutura vem do
// projeto Sinflower/WolfSave.
package wolf

import (
	"encoding/binary"
	"errors"
)

const headerSize = 20

func lcg(s uint32) uint32 { return s*0x343FD + 0x269EC3 }

// xorCrypt aplica (ou reverte) as três passadas de XOR dos arquivos antigos. As
// sementes são os bytes 0, 3 e 9 do próprio arquivo.
func xorCrypt(data []byte, start int) {
	if len(data) < 10 {
		return
	}
	seeds := [3]byte{data[0], data[3], data[9]}
	for i, stride := range [3]int{1, 2, 5} {
		s := uint32(seeds[i])
		for p := start; p < len(data); p += stride {
			s = lcg(s)
			data[p] ^= byte(s >> 28 & 7)
		}
	}
}

// mtCrypt aplica (ou reverte) o XOR periódico das versões 3.31 em diante: uma
// tabela de 128 bytes tirada de um MT19937 semeado pelo cabeçalho.
func mtCrypt(data []byte, start int) {
	v := uint32(data[0])<<16 | uint32(data[1])<<8 | uint32(data[5])
	v ^= v << 13
	v ^= v >> 17
	v ^= v << 5

	var mt [624]uint32
	mt[0] = v
	for i := 1; i < 624; i++ {
		mt[i] = 1812433253*(mt[i-1]^mt[i-1]>>30) + uint32(i)
	}
	for i := range 624 {
		y := mt[i]&0x80000000 | mt[(i+1)%624]&0x7FFFFFFF
		mt[i] = mt[(i+397)%624] ^ y>>1
		if y&1 != 0 {
			mt[i] ^= 0x9908B0DF
		}
	}
	var table [128]byte
	for i := range table {
		y := mt[i]
		y ^= y >> 11
		y ^= y << 7 & 0x9D2C5680
		y ^= y << 15 & 0xEFC60000
		y ^= y >> 18
		table[i] = byte(y)
	}
	for i := start; i < len(data); i++ {
		data[i] ^= table[i&0x7F]
	}
}

// checksum16 é o checksum do conteúdo descomprimido nas versões 3.31 em diante.
func checksum16(stream []byte, b9 byte) uint16 {
	var x byte
	for _, b := range stream {
		x ^= b
	}
	seed, si := uint32(b9), uint32(x)
	switch seed % 3 {
	case 0:
		return uint16((seed^si)*7 + 0x11)
	case 1:
		return uint16(((seed>>4 | seed<<4) ^ si ^ 0x55) + seed)
	}
	return uint16(((^seed^si)+0x33)*3 ^ seed)
}

func sum8(data []byte) (s byte) {
	for _, b := range data {
		s += b
	}
	return s
}

var errTruncated = errors.New("wolf: dados truncados")

// reader percorre dados binários; o primeiro erro fica em err e as leituras
// seguintes devolvem zero.
type reader struct {
	data  []byte
	pos   int
	err   error
	cells int
}

func (r *reader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.data)-r.pos {
		if r.err == nil {
			r.err = errTruncated
		}
		return nil
	}
	r.pos += n
	return r.data[r.pos-n : r.pos]
}

func (r *reader) skip(n int) { r.take(n) }

func (r *reader) u8() int {
	if b := r.take(1); b != nil {
		return int(b[0])
	}
	return 0
}

func (r *reader) u16() int {
	if b := r.take(2); b != nil {
		return int(binary.LittleEndian.Uint16(b))
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

// count lê uma quantidade: valores negativos significam vazio.
func (r *reader) count() int { return max(0, int(int32(r.u32()))) }

func (r *reader) mem2() []byte { return r.take(r.u16()) }
func (r *reader) mem4() []byte { return r.take(int(r.u32())) }

// maxCells é o que cabe em um save de 64 MiB com todos os campos usados.
const maxCells = 1 << 24

// rows lê a quantidade de linhas de uma tabela. Uma linha pode não ocupar nenhum
// byte, então o fim dos dados não basta para conter uma contagem corrompida.
func (r *reader) rows(fields int) int {
	n := int(r.u32())
	if n > (maxCells-r.cells)/max(fields, 1) {
		r.err = errTruncated
		return 0
	}
	r.cells += n * max(fields, 1)
	return n
}

// each repete f enquanto não houver erro, para que uma contagem corrompida não
// vire um laço de bilhões de voltas.
func (r *reader) each(n int, f func()) {
	for i := 0; i < n && r.err == nil; i++ {
		f()
	}
}

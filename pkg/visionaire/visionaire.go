// Package visionaire lê e altera as condições e os valores dos saves do Visionaire
// Studio (VIS3 com um bloco VBIN).
//
// O formato não é documentado. O que está aqui foi conferido com nove saves reais,
// do Deponia 3.2 ao Pillars of the Earth. As outras tabelas não são interpretadas,
// e por isso as posições das duas que interessam vêm da marca que abre cada tabela.
package visionaire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	// magic inclui o byte alto da quantidade de arquivos, sempre zero, que descarta
	// um texto que comece com as mesmas letras.
	magic = "VIS3\x00"
	// content é onde fica o bloco VBIN, depois do índice cifrado de dois arquivos: o
	// save e a miniatura.
	content = 0x2E
	mark    = "\xB5\x4A\x05\x06"
	// maxRecords limita a memória: um registro ocupa 17 bytes no arquivo e centenas
	// deles na árvore. O maior save conferido tem 30 mil.
	maxRecords = 1 << 20
)

// Etiquetas do esquema que o save traz.
const (
	tagRoot       = 0x64
	tagConditions = 0x6F
	tagValues     = 0x146
	fieldFloat    = 0x325
)

var (
	conditionFields = []uint16{0xC, 0xD, 0xE, 0x37, 0xC2}         // nome, id, ordem, pai, bool
	valueFields     = []uint16{0xC, 0xD, 0xE, 0x37, 0x148, 0x278} // nome, id, ordem, pai, inteiro, texto
)

var (
	// ErrEncrypted indica um arquivo com o conteúdo cifrado, e não só o índice.
	ErrEncrypted = errors.New("o conteúdo deste arquivo do Visionaire Studio foi cifrado pelo jogo, o que não é suportado")

	errIndex     = errors.New("VIS3: o arquivo não tem a organização dos saves conhecidos do Visionaire Studio")
	errTruncated = errors.New("VIS3: arquivo truncado ou com tamanho inválido")
	errLayout    = errors.New("VIS3: as tabelas do save não têm a estrutura esperada")
	errTooMany   = fmt.Errorf("VIS3: o save tem mais de %d condições e valores", maxRecords)
)

// Record é uma condição ou um valor.
type Record struct {
	Name string
	at   int // posição do bool ou do inteiro
}

// File é um save aberto.
type File struct {
	Conditions, Values []Record
	// HasFloat informa se cada valor guarda também um float32.
	HasFloat bool

	data []byte
}

// HasHeader informa se data começa como um arquivo do Visionaire Studio.
func HasHeader(data []byte) bool { return bytes.HasPrefix(data, []byte(magic)) }

// Bytes devolve o arquivo. Quem chama não deve alterar o resultado.
func (f *File) Bytes() []byte { return f.data }

func (f *File) On(condition Record) bool { return f.data[condition.at] != 0 }

func (f *File) Number(value Record) int32 {
	return int32(binary.LittleEndian.Uint32(f.data[value.at:]))
}

func (f *File) Text(value Record) string {
	r := reader{data: f.data, pos: value.at + 4}
	return r.text()
}

func (f *File) Float(value Record) float32 {
	r := reader{data: f.data, pos: value.at + 4}
	r.take(uint64(r.u32()))
	return math.Float32frombits(r.u32())
}

func (f *File) SetOn(condition Record, on bool) {
	f.data = bytes.Clone(f.data)
	f.data[condition.at] = 0
	if on {
		f.data[condition.at] = 1
	}
}

func (f *File) SetNumber(value Record, n int32) {
	f.data = bytes.Clone(f.data)
	binary.LittleEndian.PutUint32(f.data[value.at:], uint32(n))
}

// Parse lê o arquivo. data não é copiado e não pode mudar depois.
func Parse(data []byte) (*File, error) {
	if !HasHeader(data) {
		return nil, errors.New("VIS3: o arquivo não tem o cabeçalho do Visionaire Studio")
	}
	if len(data) < content+16 {
		return nil, errTruncated
	}
	if string(data[content:content+4]) != "VBIN" {
		if binary.BigEndian.Uint32(data[4:]) != 2 {
			return nil, errIndex
		}
		return nil, ErrEncrypted
	}
	r := &reader{data: data, pos: content + 8}
	size, repeated := r.u32(), r.u32()
	if size != repeated {
		return nil, errLayout
	}
	if uint64(size) > uint64(len(data)-r.pos) {
		return nil, errTruncated
	}
	r.data = data[:r.pos+int(size)]
	f := &File{data: data}
	if err := f.read(r); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *File) read(r *reader) error {
	tables := r.schema()
	if r.err != nil {
		return r.err
	}
	conditions, values := 0, 0
	r.skipToMark()
	for _, t := range tables {
		if r.err != nil {
			return r.err
		}
		if !bytes.HasPrefix(r.data[r.pos:], []byte(mark)) {
			return errLayout
		}
		r.pos += len(mark)
		switch t.tag {
		case tagConditions:
			if conditions++; !slices.Equal(t.fields, conditionFields) {
				return errLayout
			}
			f.Conditions = r.records(maxRecords, func() {
				if r.u8() > 1 {
					r.fail(errLayout)
				}
			})
		case tagValues:
			fields := t.fields
			if n := len(fields) - 1; n >= 0 && fields[n] == fieldFloat {
				f.HasFloat, fields = true, fields[:n]
			}
			if values++; !slices.Equal(fields, valueFields) {
				return errLayout
			}
			f.Values = r.records(maxRecords-len(f.Conditions), func() {
				r.u32()
				r.text()
				if f.HasFloat {
					r.u32()
				}
			})
		default:
			r.skipToMark()
		}
	}
	switch {
	case r.err != nil:
		return r.err
	case r.pos != len(r.data) || conditions != 1 || values != 1:
		return errLayout
	}
	return nil
}

type tableSchema struct {
	tag    uint16
	fields []uint16
}

// reader lê os dados em sequência. Depois de um erro, só devolve zeros.
type reader struct {
	data []byte
	pos  int
	err  error
}

func (r *reader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *reader) take(n uint64) []byte {
	if r.err == nil && n > uint64(len(r.data)-r.pos) {
		r.err = errTruncated
	}
	if r.err != nil {
		return nil
	}
	r.pos += int(n)
	return r.data[r.pos-int(n) : r.pos]
}

func (r *reader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) u16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

// text lê um texto com o tamanho, que conta o nulo do fim. Um texto vazio tem
// tamanho zero.
func (r *reader) text() string {
	b := r.take(uint64(r.u32()))
	if len(b) == 0 {
		return ""
	}
	last := len(b) - 1
	if b[last] != 0 {
		r.fail(errLayout)
	}
	return strings.ToValidUTF8(string(b[:last]), "\uFFFD")
}

// skipToMark vai até a marca da próxima tabela, ou até o fim se não houver outra.
func (r *reader) skipToMark() {
	if i := bytes.Index(r.data[r.pos:], []byte(mark)); i >= 0 {
		r.pos += i
	} else {
		r.pos = len(r.data)
	}
}

// schema lê a árvore de etiquetas que descreve o save e devolve as tabelas, na ordem
// em que aparecem depois dela. Cada nó é a etiqueta, a quantidade de filhos e os
// filhos. Uma tabela tem um único filho, o registro, e os filhos dele são os campos;
// os outros nós da raiz são os dados do projeto e do jogo, que não têm marca.
func (r *reader) schema() []tableSchema {
	if r.u16() != tagRoot {
		r.fail(errLayout)
	}
	var tables []tableSchema
	for n := r.u16(); n > 0 && r.err == nil; n-- {
		t, records := tableSchema{tag: r.u16()}, r.u16()
		for left := records; left > 0 && r.err == nil; left-- {
			r.u16()
			for fields := r.u16(); fields > 0 && r.err == nil; fields-- {
				t.fields = append(t.fields, r.u16())
				if r.u16() != 0 {
					r.fail(errLayout)
				}
			}
		}
		if records == 1 && len(t.fields) > 0 {
			tables = append(tables, t)
		}
	}
	return tables
}

// records lê uma tabela até o fim. rest lê o que vem depois do nome, do id, da ordem
// e do pai de cada registro.
func (r *reader) records(most int, rest func()) []Record {
	count := r.u32()
	if uint64(count) > uint64(most) {
		r.fail(errTooMany)
	}
	var out []Record
	for ; count > 0 && r.err == nil; count-- {
		name := r.text()
		r.take(12)
		out = append(out, Record{name, r.pos})
		rest()
	}
	return out
}

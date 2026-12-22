// Package lcf lê e grava o contêiner binário do RPG Maker 2000/2003: campos
// (id, tamanho, dados) com inteiros BER. Os ids seguem o liblcf do EasyRPG.
package lcf

import (
	"cmp"
	"errors"
	"slices"
)

var errTruncated = errors.New("lcf: dados truncados")

// Field é um campo de uma struct LCF.
type Field struct {
	ID   int
	Data []byte
}

// Struct é a lista de campos de uma struct, em ordem crescente de id.
type Struct []Field

// Entry é um elemento de um vetor de structs.
type Entry struct {
	ID     int
	Fields Struct
}

// ReadInt lê um inteiro BER; negativos ocupam 5 bytes em complemento de dois.
func ReadInt(data []byte) (value, size int, err error) {
	var v uint32
	for i := 0; i < len(data) && i < 5; i++ {
		v = v<<7 | uint32(data[i]&0x7F)
		if data[i]&0x80 == 0 {
			return int(int32(v)), i + 1, nil
		}
	}
	return 0, 0, errTruncated
}

// AppendInt grava um inteiro BER.
func AppendInt(buf []byte, value int) []byte {
	v := uint32(int32(value))
	for shift := 28; shift > 0; shift -= 7 {
		if v>>shift != 0 {
			buf = append(buf, byte(v>>shift)|0x80)
		}
	}
	return append(buf, byte(v&0x7F))
}

// ParseStruct lê campos até o terminador (id 0) e devolve quantos bytes usou.
// O fim dos dados também encerra a struct: o arquivo de save não grava o
// terminador da raiz.
func ParseStruct(data []byte) (Struct, int, error) {
	var s Struct
	pos := 0
	for pos < len(data) {
		id, n, err := ReadInt(data[pos:])
		if err != nil {
			return nil, 0, err
		}
		pos += n
		if id == 0 {
			break
		}
		size, n, err := ReadInt(data[pos:])
		if err != nil {
			return nil, 0, err
		}
		pos += n
		if size < 0 || size > len(data)-pos {
			return nil, 0, errTruncated
		}
		s = append(s, Field{id, slices.Clone(data[pos : pos+size])})
		pos += size
	}
	return s, pos, nil
}

// Bytes grava os campos, sem o terminador.
func (s Struct) Bytes() []byte {
	var buf []byte
	for _, f := range s {
		buf = AppendInt(buf, f.ID)
		buf = AppendInt(buf, len(f.Data))
		buf = append(buf, f.Data...)
	}
	return buf
}

// Get devolve os dados do campo, ou nil.
func (s Struct) Get(id int) []byte {
	for _, f := range s {
		if f.ID == id {
			return f.Data
		}
	}
	return nil
}

// Int devolve o campo como inteiro, ou def se ele não existir: o formato omite
// campos com o valor padrão.
func (s Struct) Int(id, def int) int {
	if v, _, err := ReadInt(s.Get(id)); err == nil {
		return v
	}
	return def
}

// Set grava o campo, inserindo-o na posição certa quando não existe.
func (s *Struct) Set(id int, data []byte) {
	i, found := slices.BinarySearchFunc(*s, id, func(f Field, id int) int { return cmp.Compare(f.ID, id) })
	if found {
		(*s)[i].Data = data
		return
	}
	*s = slices.Insert(*s, i, Field{id, data})
}

// SetInt grava o campo como inteiro BER.
func (s *Struct) SetInt(id, value int) { s.Set(id, AppendInt(nil, value)) }

// ParseArray lê um vetor de structs.
func ParseArray(data []byte) ([]Entry, error) {
	count, pos, err := ReadInt(data)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for range count {
		id, n, err := ReadInt(data[pos:])
		if err != nil {
			return nil, err
		}
		pos += n
		s, n, err := ParseStruct(data[pos:])
		if err != nil {
			return nil, err
		}
		pos += n
		out = append(out, Entry{id, s})
	}
	return out, nil
}

// ArrayBytes grava um vetor de structs.
func ArrayBytes(entries []Entry) []byte {
	buf := AppendInt(nil, len(entries))
	for _, e := range entries {
		buf = AppendInt(buf, e.ID)
		buf = append(buf, e.Fields.Bytes()...)
		buf = append(buf, 0)
	}
	return buf
}

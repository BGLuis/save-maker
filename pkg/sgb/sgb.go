// Package sgb lê e edita os saves do Smile Game Builder (.sgs, versão 1). O formato
// não é documentado: só os valores conhecidos são interpretados, e todos têm tamanho
// fixo. O resto do arquivo fica como está.
package sgb

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

const (
	signature = "YUKRDATA"
	headerLen = len(signature) + 4

	// Um jogo comum tem mil de cada. Os limites evitam que um arquivo pequeno,
	// comprimido, vire milhões de entradas.
	maxCharacters = 1 << 10
	maxValues     = 1 << 20
)

// Field é a posição de um número nos dados de um personagem, depois do GUID.
type Field int

const (
	Level Field = 16 + 4*iota
	MaxHP
	MaxMP
	HP
	MP

	minCharacter = int(MP) + 4
)

// File é um save aberto.
type File struct {
	data                []byte
	characters          []int // onde começam os dados de cada um
	money               int   // zero se não foi localizado
	switches, variables int
	switchCount         int
	variableCount       int
}

// HasHeader confere a assinatura e a versão. Os bytes altos da versão são zero, o que
// não acontece em um texto que comece com as mesmas letras.
func HasHeader(data []byte) bool {
	return len(data) >= headerLen && bytes.HasPrefix(data, []byte(signature)) && data[headerLen-2] == 0 && data[headerLen-1] == 0
}

// Parse abre um save.
func Parse(data []byte) (*File, error) {
	if len(data) < headerLen || !bytes.HasPrefix(data, []byte(signature)) {
		return nil, errors.New("o arquivo não tem o cabeçalho do Smile Game Builder")
	}
	f := &File{data: slices.Clone(data)}
	switch v := f.int(len(signature)); v {
	case 1:
	case 2, 3:
		return nil, fmt.Errorf("o save está na versão %d do formato, a do RPG Developer Bakin, que este programa não abre", v)
	default:
		return nil, fmt.Errorf("a versão %d do save é desconhecida; só a 1, do Smile Game Builder, abre", v)
	}
	var blocks [3]reader
	file := reader{f, headerLen, len(data)}
	for i := range blocks {
		start, size, err := file.sized()
		if err != nil {
			return nil, fmt.Errorf("bloco %d: %w", i+1, err)
		}
		blocks[i] = reader{f, start, start + size}
	}
	if err := f.readParty(blocks[0]); err != nil {
		return nil, err
	}
	var err error
	if f.switches, f.switchCount, err = blocks[1].list(1, maxValues); err != nil {
		return nil, fmt.Errorf("switches: %w", err)
	}
	if f.variables, f.variableCount, err = blocks[1].list(4, maxValues); err != nil {
		return nil, fmt.Errorf("variáveis: %w", err)
	}
	return f, nil
}

func (f *File) readParty(r reader) error {
	count, err := r.int()
	if err == nil && (count < 0 || count > maxCharacters) {
		err = fmt.Errorf("quantidade inválida: %d", count)
	}
	if err != nil {
		return fmt.Errorf("personagens: %w", err)
	}
	for i := range count {
		start, size, err := r.sized()
		if err == nil && size < minCharacter {
			err = fmt.Errorf("os dados têm só %d bytes", size)
		}
		if err != nil {
			return fmt.Errorf("personagem %d: %w", i+1, err)
		}
		f.characters = append(f.characters, start)
	}
	// A primeira das duas palavras antes do dinheiro parece ser uma contagem. Com ela
	// diferente de zero, não se sabe quantos bytes vêm antes dele.
	if r.end-r.pos >= 12 && f.int(r.pos) == 0 && f.int(r.pos+4) == 0 {
		f.money = r.pos + 8
	}
	return nil
}

// reader percorre um trecho do arquivo.
type reader struct {
	f        *File
	pos, end int
}

func (r *reader) int() (int, error) {
	if r.end-r.pos < 4 {
		return 0, errors.New("os dados terminam antes da hora")
	}
	r.pos += 4
	return int(r.f.int(r.pos - 4)), nil
}

// sized pula um trecho com o tamanho na frente.
func (r *reader) sized() (start, size int, err error) {
	return r.list(1, len(r.f.data))
}

// list pula uma lista de valores de width bytes com a quantidade na frente.
func (r *reader) list(width, limit int) (start, count int, err error) {
	if count, err = r.int(); err != nil {
		return 0, 0, err
	}
	if count < 0 || count > limit || count > (r.end-r.pos)/width {
		return 0, 0, fmt.Errorf("tamanho inválido: %d", count)
	}
	start = r.pos
	r.pos += count * width
	return start, count, nil
}

func (f *File) int(at int) int32 { return int32(binary.LittleEndian.Uint32(f.data[at:])) }

func (f *File) setInt(at int, v int32) { binary.LittleEndian.PutUint32(f.data[at:], uint32(v)) }

// Bytes devolve uma cópia do arquivo.
func (f *File) Bytes() []byte { return slices.Clone(f.data) }

// Characters é a quantidade de personagens. Os índices de todas as listas começam em 0.
func (f *File) Characters() int { return len(f.characters) }

// GUID identifica o personagem no projeto do jogo. O nome dele não está no save.
func (f *File) GUID(i int) string {
	b := f.data[f.characters[i]:]
	le := binary.LittleEndian
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", le.Uint32(b), le.Uint16(b[4:]), le.Uint16(b[6:]), b[8:10], b[10:16])
}

func (f *File) Stat(i int, field Field) int32 { return f.int(f.characters[i] + int(field)) }

func (f *File) SetStat(i int, field Field, v int32) { f.setInt(f.characters[i]+int(field), v) }

// Money devolve false quando o dinheiro não foi localizado.
func (f *File) Money() (int32, bool) {
	if f.money == 0 {
		return 0, false
	}
	return f.int(f.money), true
}

// SetMoney só vale quando Money o localiza.
func (f *File) SetMoney(v int32) { f.setInt(f.money, v) }

func (f *File) Switches() int { return f.switchCount }

func (f *File) Switch(i int) bool { return f.data[f.switches+i] != 0 }

func (f *File) SetSwitch(i int, on bool) {
	if f.Switch(i) == on {
		return
	}
	f.data[f.switches+i] = 0
	if on {
		f.data[f.switches+i] = 1
	}
}

func (f *File) Variables() int { return f.variableCount }

func (f *File) Variable(i int) int32 { return f.int(f.variables + 4*i) }

func (f *File) SetVariable(i int, v int32) { f.setInt(f.variables+4*i, v) }

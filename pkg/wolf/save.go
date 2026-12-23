package wolf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
)

const (
	maxVersion      = 0x92
	marker          = 0x19
	maxUncompressed = 64 << 20
	stringIndicator = 0x0001D4C0
)

// ErrNotSave indica que o arquivo não é um save Wolf em um esquema suportado.
var ErrNotSave = errors.New("não é um save do Wolf RPG Editor, ou usa a criptografia do Wolf RPG Pro, que não é suportada")

// Cell é um valor editável dentro do save.
type Cell struct {
	IsString bool
	Int      int32
	Raw      []byte
	width    int
}

// Row é uma linha de tabela; campos sem valor no save são nil.
type Row []*Cell

// Table é um tipo do banco de dados variável (CDataBase) do jogo.
type Table struct{ Rows []Row }

type piece struct {
	raw  []byte
	cell *Cell
}

// Save é um save decodificado. Só as variáveis e o banco variável têm
// significado conhecido; o resto é percorrido para achar os limites das seções e
// regravado com os bytes originais.
type Save struct {
	Version  int
	GameName string
	UTF8     bool

	// EventVars são as variáveis inteiras de eventos, Strings as variáveis de
	// texto e Globals os bancos de variáveis inteiras (BankSizes por banco).
	EventVars []*Cell
	Strings   []*Cell
	Globals   []*Cell
	BankSizes []int
	Tables    []Table

	header [headerSize]byte
	pieces []piece
}

// Compressed informa se o save usa o contêiner LZ4 das versões 3.31 em diante.
func (s *Save) Compressed() bool { return s.header[8] == 2 }

// Text devolve o texto de uma célula de texto.
func (s *Save) Text(c *Cell) string { return decodeText(c.Raw, s.UTF8) }

// SetText grava o texto de uma célula de texto.
func (s *Save) SetText(c *Cell, text string) error {
	raw, err := encodeText(text, s.UTF8)
	if err != nil {
		return err
	}
	if c.width == 2 && len(raw) > 0xFFFF {
		return errors.New("texto longo demais para esta versão do Wolf RPG")
	}
	c.Raw = raw
	return nil
}

// Parse decodifica um save. Arquivos que não são saves devolvem ErrNotSave.
func Parse(data []byte) (*Save, error) {
	header, stream, err := decode(data)
	if err != nil {
		return nil, err
	}
	s := &Save{header: header, UTF8: header[6] == 0x55}
	w := &walker{reader: reader{data: stream}, save: s}
	w.skip(1)
	s.GameName = decodeText(w.mem2(), s.UTF8)
	s.Version = w.u16()
	if w.err != nil || s.Version > maxVersion {
		return nil, ErrNotSave
	}
	w.version = s.Version

	w.part1()
	w.part2()
	w.part3()
	w.part4()
	w.part5()
	w.database()
	w.part7()
	if w.err != nil {
		return nil, fmt.Errorf("save Wolf RPG versão 0x%x: %w", s.Version, w.err)
	}
	if w.pos != len(stream)-1 {
		return nil, fmt.Errorf("save Wolf RPG versão 0x%x: a leitura terminou em %d, esperava %d", s.Version, w.pos, len(stream)-1)
	}
	w.skip(1)
	w.flush(w.pos)
	return s, nil
}

func decode(data []byte) (header [headerSize]byte, stream []byte, err error) {
	if len(data) < headerSize+8 {
		return header, nil, ErrNotSave
	}
	buf := slices.Clone(data)
	header = [headerSize]byte(buf)
	body := buf[headerSize:]
	if header[8] == 2 {
		mtCrypt(buf, headerSize)
		size := binary.LittleEndian.Uint32(body)
		packed := binary.LittleEndian.Uint32(body[4:])
		if sum8(body) != header[3] || int(packed) != len(body)-8 || size <= 4 || size > maxUncompressed {
			return header, nil, ErrNotSave
		}
		stream, err = wolfrpg.DecompressLZ4(body[8:], int(size))
		if err != nil || len(stream) != int(size) ||
			checksum16(stream, header[9]) != uint16(header[4])<<8|uint16(header[7]) {
			return header, nil, ErrNotSave
		}
	} else {
		xorCrypt(buf, headerSize)
		if sum8(body) != header[2] {
			return header, nil, ErrNotSave
		}
		stream = body
	}
	if stream[0] != marker || stream[len(stream)-1] != marker {
		return header, nil, ErrNotSave
	}
	return header, stream, nil
}

// Bytes grava o save no mesmo contêiner em que foi lido.
func (s *Save) Bytes() []byte {
	var stream []byte
	for _, p := range s.pieces {
		c := p.cell
		switch {
		case c == nil:
			stream = append(stream, p.raw...)
		case !c.IsString:
			stream = binary.LittleEndian.AppendUint32(stream, uint32(c.Int))
		case c.width == 2:
			stream = binary.LittleEndian.AppendUint16(stream, uint16(len(c.Raw)))
			stream = append(stream, c.Raw...)
		default:
			stream = binary.LittleEndian.AppendUint32(stream, uint32(len(c.Raw)))
			stream = append(stream, c.Raw...)
		}
	}

	header := s.header
	if header[8] == 2 {
		sum := checksum16(stream, header[9])
		header[4], header[7] = byte(sum>>8), byte(sum)
		packed := wolfrpg.CompressLZ4(stream)
		body := binary.LittleEndian.AppendUint32(nil, uint32(len(stream)))
		body = binary.LittleEndian.AppendUint32(body, uint32(len(packed)))
		body = append(body, packed...)
		header[3] = sum8(body)
		out := append(header[:], body...)
		mtCrypt(out, headerSize)
		return out
	}
	header[2] = sum8(stream)
	out := append(header[:], stream...)
	xorCrypt(out, headerSize)
	return out
}

type walker struct {
	reader
	save    *Save
	version int
	flushed int
}

func (w *walker) flush(end int) {
	if end > w.flushed {
		w.save.pieces = append(w.save.pieces, piece{raw: w.data[w.flushed:end]})
	}
	w.flushed = end
}

func (w *walker) intCell() *Cell {
	w.flush(w.pos)
	c := &Cell{Int: int32(w.u32())}
	w.save.pieces = append(w.save.pieces, piece{cell: c})
	w.flushed = w.pos
	return c
}

func (w *walker) textCell(width int) *Cell {
	w.flush(w.pos)
	c := &Cell{IsString: true, width: width}
	if width == 2 {
		c.Raw = w.mem2()
	} else {
		c.Raw = w.mem4()
	}
	w.save.pieces = append(w.save.pieces, piece{cell: c})
	w.flushed = w.pos
	return c
}

// from pula n bytes que só existem a partir de uma versão do formato.
func (w *walker) from(version, n int) {
	if w.version >= version {
		w.skip(n)
	}
}

func (w *walker) mems2(n int) { w.each(n, func() { w.mem2() }) }
func (w *walker) mems4(n int) { w.each(n, func() { w.mem4() }) }

func (w *walker) movement() {
	w.skip(6)
	n := int(w.u32())
	if n > 0x10000 {
		w.err = errors.New("rota de movimento corrompida")
		return
	}
	w.each(n, func() {
		w.skip(1)
		w.skip(4 * w.u8())
		w.skip(w.u8())
	})
}

func (w *walker) character() {
	w.skip(21)
	w.mem2()
	w.skip(10)
	w.movement()
	w.movement()
	w.skip(15)
	w.skip(4 * w.count())
	w.from(0x70, 2)
	w.from(0x73, 16)
	w.from(0x78, 4)
	w.from(0x85, 12)
	if w.version >= 0x8A {
		w.mems2(int(int16(w.u16())))
		w.skip(13)
	}
	w.from(0x8B, 4)
	w.from(0x8C, 4)
}

func (w *walker) part1() {
	w.skip(12)
	if w.version >= 0x69 {
		width, height := int(w.u32()), int(w.u32())
		if first := w.u32(); first != 0xFFFFFFFF {
			w.pos -= 4
			if width > 1<<16 || height > 1<<16 {
				w.err = errTruncated
				return
			}
			w.skip(3 * width * height * 4)
		}
	}
	w.mem4()
	switch {
	case w.version >= 0x8A:
		w.mems4(31)
	case w.version >= 0x73:
		w.mems4(15)
	default:
		w.mems4(7)
	}
	n := w.count()
	if w.version >= 0x64 {
		n *= 4
	}
	w.skip(n)
	w.each(w.count(), w.character)
	w.from(0x72, 44)
	w.skip(4 * w.count())
}

func (w *walker) part2() {
	w.skip(162)
	if w.version <= 96 {
		w.skip(4)
	}
	w.skip(4)
	w.from(98, 8)
	if w.version >= 100 {
		w.skip(9)
		w.mems4(w.count())
		w.skip(4 * w.count())
		w.skip(20)
	}
	w.from(101, 24)
	w.from(102, 2)
	if w.version >= 103 {
		w.mems2(2)
	}
	w.from(104, 4)
	w.from(106, 12)
	if w.version >= 108 {
		w.mem2()
		w.skip(12)
		w.mem2()
		w.skip(12)
	}
	if w.version >= 109 {
		w.mems2(2)
		w.skip(1)
	}
	w.from(110, 1)
	if w.version >= 119 {
		w.mems2(3)
	}
	w.from(121, 4)
	w.from(122, 4)
	w.from(124, 4)
	w.from(126, 4)
	w.from(128, 4)
	w.from(129, 8)
	w.from(130, 4)
	w.from(131, 4)
	w.from(132, 16)
	w.from(134, 1)
	w.from(136, 1)
	w.from(137, 16+24*4)
	if w.version >= 0x8A {
		w.skip(16)
		w.mem4()
		w.mems4(w.count())
	}
	w.from(0x8D, 14+0x100+2)
	w.from(0x8E, 4)
	if w.version >= 0x92 {
		w.each(w.count(), func() { w.mems4(w.count()) })
	}
}

func (w *walker) part3() {
	corrupt := errors.New("seção de variáveis corrompida")
	width := 4
	if w.version < 0x6F {
		width = 2
	}
	w.skip(4)
	groups := int32(w.u32())
	if groups < 0 {
		return
	}
	w.each(int(groups), func() {
		events := int32(w.u32())
		if events < 0 {
			w.err = corrupt
			return
		}
		w.each(int(events), func() {
			w.each(w.u8(), func() { w.save.EventVars = append(w.save.EventVars, w.intCell()) })
		})
	})

	banks := w.u32()
	if banks > 9999 {
		return
	}
	w.each(int(banks), func() {
		n := int32(w.u32())
		if n < 0 {
			w.err = corrupt
			return
		}
		w.save.BankSizes = append(w.save.BankSizes, int(n))
		w.each(int(n), func() { w.save.Globals = append(w.save.Globals, w.intCell()) })
	})

	texts := int32(w.u32())
	if texts < 0 {
		return
	}
	w.each(int(texts), func() { w.save.Strings = append(w.save.Strings, w.textCell(width)) })

	n := w.u32()
	if n > 10000 {
		w.err = corrupt
		return
	}
	w.each(int(n), func() { w.skip(4 * w.u8()) })

	n = w.u32()
	if n > 10000 {
		return
	}
	if n == 0 {
		w.err = corrupt
		return
	}
	w.each(int(n), func() {
		w.each(w.u8(), func() {
			if width == 2 {
				w.mem2()
			} else {
				w.mem4()
			}
		})
	})
}

func (w *walker) part4() {
	w.character()
	w.each(int(w.u32()), w.character)
	w.skip(2)
	w.skip(4 * w.count())
	if w.version >= 0x8A {
		w.skip(8 * w.count())
	}
}

func (w *walker) part5() {
	n := w.u16()
	if n&0x8000 != 0 {
		return
	}
	w.each(n, func() {
		w.skip(10)
		w.mem2()
		w.skip(72)
		w.from(0x69, 72)
		w.from(0x6B, 1)
		w.from(0x72, 34)
		w.from(0x73, 40)
		w.from(0x74, 20)
		w.from(0x75, 24)
		w.from(0x76, 12)
		w.from(0x81, 84)
		w.from(0x87, 20)
		if w.version >= 0x89 {
			w.each(w.count(), func() { w.skip(4 * w.count()) })
			w.skip(28)
		}
		w.from(0x8F, 4)
		w.from(0x91, 4)
	})
}

func (w *walker) database() {
	w.skip(1)
	w.each(int(w.u32()), func() {
		fields := int32(w.u32())
		switch {
		case fields == stringIndicator:
			w.mem4()
			fields = int32(w.u32())
		case fields <= -1:
			if fields <= -2 {
				w.skip(4)
			}
			fields = int32(w.u32())
		}
		var config []uint32
		w.each(int(fields), func() { config = append(config, w.u32()) })

		var t Table
		w.each(w.rows(len(config)), func() {
			row := make(Row, len(config))
			for i, c := range config {
				if c > 0 && c < 2000 {
					row[i] = w.intCell()
				}
			}
			for i, c := range config {
				if c >= 2000 {
					row[i] = w.textCell(4)
				}
			}
			t.Rows = append(t.Rows, row)
		})
		w.save.Tables = append(w.save.Tables, t)
	})
}

func (w *walker) part7() {
	if w.u8() != 1 {
		return
	}
	w.each(int(w.u32()), func() {
		if w.u8() < 0xFA {
			w.skip(1)
		} else {
			w.skip(4)
		}
	})
}

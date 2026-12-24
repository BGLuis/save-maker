package save

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gvas"
	"github.com/BGLuis/save-maker/pkg/oodle"
)

const (
	palHeader = 12
	palZlib   = "PlZ"
	palOodle  = "PlM"
	palSingle = '1' // um zlib ou um Oodle
	palDouble = '2' // zlib dentro de zlib

	// maxPalworld é o maior GVAS aberto em um save do Palworld, no lugar de maxLayer: um
	// Level.sav público tem 260 MB. Só vale depois de conferir que o arquivo comprimido
	// pode chegar ao tamanho que o cabeçalho diz.
	maxPalworld = 512 << 20
	// zlibRatio é o máximo que o deflate comprime.
	zlibRatio = 1032
)

var (
	errPalDamaged  = errors.New("o save do Palworld está truncado ou corrompido")
	errPalTooLarge = fmt.Errorf("o save do Palworld passa de %d MB depois de descomprimido, o máximo que este programa abre", maxPalworld>>20)
)

// palworld é o contêiner dos saves do Palworld: os tamanhos do GVAS e dos dados
// comprimidos, uma marca, um tipo e os dados.
type palworld struct {
	raw, gvas []byte // o arquivo aberto e o que havia nele
	kind      byte
	oodle     bool
}

type palSizes struct{ gvas, packed uint32 }

func hasPalworldMark(data []byte) bool {
	if len(data) < palHeader {
		return false
	}
	mark := string(data[8:11])
	return mark == palZlib || mark == palOodle
}

// palworldHeader confere o cabeçalho com o arquivo. data precisa ter a marca, que
// também aparece em textos: só o que não dá erro aqui é tratado como Palworld.
func palworldHeader(data []byte) (palSizes, error) {
	mark, kind, body := string(data[8:11]), data[11], data[palHeader:]
	h := palSizes{binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[4:])}
	switch {
	case kind == palSingle:
		if int64(h.packed) != int64(len(body)) {
			return h, fmt.Errorf("%w: o cabeçalho indica %d bytes comprimidos, e o arquivo tem %d", errPalDamaged, h.packed, len(body))
		}
	case kind == palDouble && mark == palZlib:
		// Aqui o tamanho é o do zlib de dentro, e o que dá para conferir é o começo dele.
		if inner := unzlib(body, 2); len(inner) < 2 || !zlibHeader(inner) {
			return h, errPalDamaged
		}
	default:
		return h, fmt.Errorf("o save do Palworld usa uma compressão desconhecida (%s, tipo 0x%02X)", mark, kind)
	}
	if max(h.gvas, h.packed) > maxPalworld {
		return h, errPalTooLarge
	}
	// Um tamanho falso reservaria memória que os dados não podem preencher.
	if mark == palZlib && (int(h.packed)/zlibRatio > len(body) || h.gvas/zlibRatio > h.packed) {
		return h, fmt.Errorf("%w: %w", errPalDamaged, errPalSize)
	}
	return h, nil
}

func zlibHeader(data []byte) bool {
	return data[0]&0x0F == 8 && binary.BigEndian.Uint16(data)%31 == 0
}

func isPalworld(data []byte) bool {
	if !hasPalworldMark(data) {
		return false
	}
	_, err := palworldHeader(data)
	return err == nil
}

func openPalworld(data []byte, box container, budget *int) (Document, error) {
	h, err := palworldHeader(data)
	if err != nil {
		return nil, err
	}
	size := int(h.gvas)
	if *budget -= size; *budget < 0 {
		return nil, errTooLarge
	}
	p := &palworld{raw: data, kind: data[11], oodle: string(data[8:11]) == palOodle}
	switch body := data[palHeader:]; {
	case p.oodle:
		if p.gvas, err = oodle.Decode(body, size); err != nil {
			return nil, fmt.Errorf("save do Palworld: %w", err)
		}
	case p.kind == palDouble:
		p.gvas, err = inflateTwice(body, size, int(h.packed))
	default:
		p.gvas, err = inflateExact(bytes.NewReader(body), size)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errPalDamaged, err)
	}
	if !gvas.HasHeader(p.gvas) {
		return nil, errors.New("o save do Palworld não guarda um GVAS")
	}
	d := &gvasDoc{box: box, pal: p}
	if err := d.restore(p.gvas); err != nil {
		return nil, err
	}
	return d, nil
}

var errPalSize = errors.New("o tamanho dos dados é diferente do que o cabeçalho indica")

type byteReader interface {
	io.Reader
	io.ByteReader
}

// inflateExact abre um zlib que ocupa r inteiro e dá exatamente size bytes.
func inflateExact(r byteReader, size int) ([]byte, error) {
	z, err := zlib.NewReader(r)
	if err != nil {
		return nil, err
	}
	out := make([]byte, size)
	if _, err := io.ReadFull(z, out); err != nil {
		return nil, err
	}
	// Ler o fim do fluxo também confere a soma dele.
	if n, err := io.ReadFull(z, make([]byte, 1)); n > 0 {
		return nil, errPalSize
	} else if err != io.EOF {
		return nil, err
	}
	if _, err := r.ReadByte(); err == nil {
		return nil, errPalSize
	} else if err != io.EOF {
		return nil, err
	}
	return out, nil
}

// inflateTwice abre o zlib de fora aos poucos, sem guardar o que ele dá.
func inflateTwice(data []byte, size, packed int) ([]byte, error) {
	src := bytes.NewReader(data)
	z, err := zlib.NewReader(src)
	if err != nil {
		return nil, err
	}
	counted := &countingReader{r: z}
	out, err := inflateExact(bufio.NewReader(counted), size)
	if err == nil && (counted.n != packed || src.Len() != 0) {
		err = errPalSize
	}
	return out, err
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += n
	return n, err
}

func (p *palworld) edited(f *gvas.File) bool { return !bytes.Equal(f.Bytes(), p.gvas) }

// mark é a marca do arquivo que wrap devolve.
func (p *palworld) mark(f *gvas.File) string {
	if p.oodle && !p.edited(f) {
		return palOodle
	}
	return palZlib
}

// wrap devolve o arquivo original se nada mudou. Um save editado vai sempre em zlib,
// porque não há como comprimir em Oodle aqui.
func (p *palworld) wrap(f *gvas.File) []byte {
	if !p.edited(f) {
		return p.raw
	}
	kind := p.kind
	// O tipo de um PlM não diz quantos zlib usar. Quando o jogo gravava em PlZ, só estes
	// dois saves iam em zlib duplo.
	if p.oodle && (strings.HasSuffix(f.Class(), ".PalWorldSaveGame") || strings.HasSuffix(f.Class(), ".PalLocalWorldSaveGame")) {
		kind = palDouble
	}
	body := toZlib(f.Bytes())
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(f.Bytes())))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(body)))
	if kind == palDouble {
		body = toZlib(body)
	}
	return append(append(append(out, palZlib...), kind), body...)
}

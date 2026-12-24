package oodle

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Os testdata/player.*.kdv são do kraken-decode (licença MIT, ver LICENSE): o save de um
// jogador do Palworld, sem nomes nem ids reais, comprimido pelo codificador de testes de
// lá. Cada um começa com o tamanho descomprimido.
func sample(t testing.TB, name string) (stream []byte, size int) {
	raw, err := os.ReadFile("testdata/player." + name + ".kdv")
	if err != nil {
		t.Fatal(err)
	}
	return raw[4:], int(binary.LittleEndian.Uint32(raw))
}

var samples = []string{"huffman", "runs", "array"}

func TestCompressedStreams(t *testing.T) {
	// A soma é a do mesmo save guardado sem compressão em tests/fixtures/player.sav, no
	// repositório de onde eles vieram.
	const want = "3009f8f998654d63c11ec6f58fb57434f76efc0b3c70ea100b6204fc6ebb0997"
	for _, name := range samples {
		stream, size := sample(t, name)
		out, err := Decode(stream, size)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if sum := sha256.Sum256(out); hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s: saída diferente", name)
		}
	}
}

func be(n, v int) []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(v))
	return b[8-n:]
}

func le(n, v int) []byte {
	return binary.LittleEndian.AppendUint64(nil, uint64(v))[:n]
}

func storedArray(data []byte) []byte { return append(be(3, len(data)), data...) }

func block(chunks ...[]byte) []byte {
	group := bytes.Join(chunks, nil)
	return slices.Concat([]byte{0x8C, bytewise}, be(3, len(group)-1), group)
}

func repeatedBlock(b byte) []byte { return []byte{0x0C, bytewise, 0x07, 0xFF, 0xFF, b} }

// chunkWriter monta um trecho com os vetores sem compressão e anota em want o que ele
// deve dar.
type chunkWriter struct {
	want     []byte
	start    int
	half     int
	last     int
	delta    bool
	prefix   []byte
	literals []byte
	commands [2][]byte
	near     []byte
	far      [2][]byte
	farCount [2]int
	lengths  []byte
}

func newChunk(want []byte, delta bool) *chunkWriter {
	w := &chunkWriter{want: want, start: len(want), last: 8, delta: delta}
	if w.start == 0 {
		w.prefix = noise(1, 8)
		w.want = slices.Clone(w.prefix)
	}
	return w
}

func (w *chunkWriter) command(c int) { w.commands[w.half] = append(w.commands[w.half], byte(c)) }

func (w *chunkWriter) long(n int) {
	if n <= 251 {
		w.lengths = append(w.lengths, byte(n))
		return
	}
	first := 252 + (n-252)%4
	w.lengths = append(append(w.lengths, byte(first)), le(2, (n-first)/4)...)
}

func (w *chunkWriter) literal(data []byte) {
	for _, b := range data {
		if w.delta {
			w.literals = append(w.literals, b-w.want[len(w.want)-w.last])
		} else {
			w.literals = append(w.literals, b)
		}
		w.want = append(w.want, b)
	}
}

func (w *chunkWriter) copy(offset, n int) {
	for range n {
		w.want = append(w.want, w.want[len(w.want)-offset])
	}
	w.last = offset
}

func (w *chunkWriter) longLiteral(data []byte) {
	w.command(0)
	w.long(len(data) - 64)
	w.literal(data)
}

// short junta até 7 literais e uma cópia de até 15 bytes; offset 0 repete a última
// distância.
func (w *chunkWriter) short(data []byte, offset, n int) {
	w.literal(data)
	c := n<<3 | len(data)
	if offset == 0 {
		w.command(0x80 | c)
		w.copy(w.last, n)
		return
	}
	w.command(c)
	w.near = append(w.near, le(2, offset)...)
	w.copy(offset, n)
}

func (w *chunkWriter) longMatch(offset, n int) {
	w.command(1)
	w.long(n - 91)
	w.near = append(w.near, le(2, offset)...)
	w.copy(offset, n)
}

func (w *chunkWriter) farMatch(offset, n int) {
	if n <= 28 {
		w.command(n - 5)
	} else {
		w.command(2)
		w.long(n - 29)
	}
	v := offset - (len(w.want) - w.start - w.half*halfSize)
	if v < 0xC00000 {
		w.far[w.half] = append(w.far[w.half], le(3, v)...)
	} else {
		high := (v - 0xC00000) >> 22
		w.far[w.half] = append(append(w.far[w.half], le(3, v-high<<22)...), byte(high))
	}
	w.farCount[w.half]++
	w.copy(offset, n)
}

func (w *chunkWriter) left() int { return halfSize - (len(w.want)-w.start)%halfSize }

func (w *chunkWriter) bytes() []byte {
	body := slices.Concat(w.prefix, storedArray(w.literals), storedArray(slices.Concat(w.commands[0], w.commands[1])))
	if len(w.want)-w.start > halfSize {
		body = append(body, le(2, len(w.commands[0]))...)
	}
	body = append(append(body, le(2, len(w.near)/2)...), w.near...)
	counts, more := [2]int{}, []byte(nil)
	for i, n := range w.farCount {
		if counts[i] = n; n >= 0xFFF {
			counts[i], more = 0xFFF, append(more, le(2, n)...)
		}
	}
	body = slices.Concat(body, le(3, counts[0]<<12|counts[1]), more, w.far[0], w.far[1], w.lengths)
	word := 1<<23 | len(body)
	if !w.delta {
		word |= 1 << 19
	}
	return append(be(3, word), body...)
}

func noise(seed uint32, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		seed = seed*1664525 + 1013904223
		out[i] = byte(seed >> 24)
	}
	return out
}

// As amostras cabem na primeira metade do primeiro trecho. Daqui vêm as outras metades,
// trechos e blocos, e as cópias que buscam bytes neles.
func TestLayoutBeyondTheFirstHalf(t *testing.T) {
	w := newChunk(nil, false)
	w.longLiteral(noise(2, 64))
	w.short(noise(3, 7), 8, 15)
	w.longMatch(72, 91)
	w.longMatch(8, 20000) // maior do que a distância: repete o que escreveu
	w.literal(noise(4, w.left()))
	w.half = 1
	w.short(noise(5, 3), 60000, 4)
	w.farMatch(len(w.want), 8)
	w.short(noise(6, 1), 0, 9)
	w.farMatch(halfSize+9, 30000)
	w.literal(noise(7, w.left()))
	first := w.bytes()

	// Um trecho guardado como está e, no bloco seguinte, mais de 4094 cópias distantes em
	// uma metade, que não cabem no contador de 12 bits.
	raw := noise(8, chunkSize)
	stream := block(first, slices.Concat(be(3, 1<<23|chunkSize), raw))
	w = newChunk(append(w.want, raw...), true)
	w.short(noise(9, 5), 0, 0)
	for i := range 5000 {
		w.farMatch(100000+13*i, 8)
	}
	w.literal(noise(10, w.left()))
	w.half = 1
	w.farMatch(len(w.want), 100)
	w.literal(noise(11, 300))
	stream = append(stream, block(w.bytes())...)
	partial := len(w.want)
	if out, err := Decode(stream, partial); err != nil || !bytes.Equal(out, w.want) {
		t.Fatalf("dois blocos: %v", err)
	}

	// Uma distância de 12 MB usa um quarto byte.
	want, stream := noise(12, blockSize), slices.Concat([]byte{0xCC, 6}, noise(12, blockSize))
	for i := range 60 {
		stream = append(stream, repeatedBlock(byte(i))...)
		want = append(want, bytes.Repeat([]byte{byte(i)}, blockSize)...)
	}
	w = newChunk(want, false)
	w.farMatch(len(w.want)-5, 28)
	w.farMatch(9_000_000, 40)
	w.literal(noise(13, 10))
	stream = append(stream, block(w.bytes())...)
	if out, err := Decode(stream, len(w.want)); err != nil || !bytes.Equal(out, w.want) {
		t.Fatalf("distância longa: %v", err)
	}
}

func TestStoredBlocks(t *testing.T) {
	data := noise(1, blockSize+100)
	for _, kind := range []byte{5, 6, 10, 11, 12} {
		stream := slices.Concat([]byte{0xCC, kind}, data[:blockSize], []byte{0x4C, kind}, data[blockSize:])
		if out, err := Decode(stream, len(data)); err != nil || !bytes.Equal(out, data) {
			t.Errorf("tipo %d: %v", kind, err)
		}
	}
}

// Os comandos ficam depois dos literais e são lidos de trás para frente.
func TestRunLengthCommands(t *testing.T) {
	seven := []byte("abcdefg")
	many := noise(1, 128)
	for name, c := range map[string]struct{ data, want []byte }{
		"um byte só":         {[]byte{9}, bytes.Repeat([]byte{9}, 20)},
		"curto":              {slices.Concat([]byte{0}, seven, []byte{0x38}), append(slices.Clone(seven), 0, 0, 0)},
		"dois bytes":         {slices.Concat([]byte{0}, seven, []byte{0x47, 0x11}), append(slices.Clone(seven), make([]byte, 5)...)},
		"repetição longa":    {[]byte{0, 1, 0x09}, make([]byte, 256)},
		"literais longos":    {slices.Concat([]byte{0}, many, []byte{0x3F, 1, 0x02}), append(slices.Clone(many), 0, 0, 0)},
		"15 literais":        {slices.Concat([]byte{0}, many[:15], []byte{0x3F, 0}), append(slices.Clone(many[:15]), 0, 0, 0)},
		"troca o byte":       {[]byte{0, 'x', 0x4F, 0x01}, []byte("xxxx")},
		"literais separados": {slices.Concat([]byte{0x80, 7}, seven, []byte{0x38}), append(slices.Clone(seven), 0, 0, 0)},
	} {
		if out, err := runLength(c.data, len(c.want), 0); err != nil || !bytes.Equal(out, c.want) {
			t.Errorf("%s: %x %v", name, out, err)
		}
		if len(c.data) == 1 {
			continue
		}
		for _, size := range []int{len(c.want) - 1, len(c.want) + 1} {
			if _, err := runLength(c.data, size, 0); err == nil {
				t.Errorf("%s: aceitou %d bytes no lugar de %d", name, size, len(c.want))
			}
		}
	}
	nested := []byte{7}
	for range maxDepth + 1 {
		nested = slices.Concat([]byte{0x30}, be(4, 100<<18|len(nested)), nested, []byte{0x3F})
	}
	if _, err := runLength(nested, 200, 0); err == nil || !strings.Contains(err.Error(), "aninhados") {
		t.Errorf("vetores aninhados sem limite: %v", err)
	}
}

func TestDamagedStreams(t *testing.T) {
	for _, name := range samples {
		stream, size := sample(t, name)
		for _, wrong := range []int{-1, 0, 1, size - 1, size + 1, size + blockSize} {
			if _, err := Decode(stream, wrong); err == nil {
				t.Errorf("%s: %d bytes foram aceitos no lugar de %d", name, wrong, size)
			}
		}
		for cut := range stream {
			if _, err := Decode(stream[:cut], size); err == nil {
				t.Fatalf("%s: cortado em %d, foi aceito", name, cut)
			}
		}
		if _, err := Decode(append(slices.Clip(stream), 0), size); err == nil {
			t.Errorf("%s: aceitou um byte a mais", name)
		}
	}
	unknown := map[string][]byte{
		"Kraken":            {0x8C, 6, 0, 0, 0, 1},
		"soma do bloco":     {0x8C, 0x8A, 0, 0, 0, 1},
		"vetor do tipo 1":   block([]byte{0x10, 0, 0x0C, 0, 1, 0}),
		"tabela de códigos": block([]byte{0x20, 0, 0x0C, 0, 1, 0}),
	}
	for name, stream := range unknown {
		if _, err := Decode(stream, 8); err == nil || !strings.Contains(err.Error(), "não é suportada") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// O tamanho vem do cabeçalho de um arquivo qualquer, e a memória só pode ser reservada
// se o fluxo puder chegar nele.
func TestFalseSizeDoesNotAllocate(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := Decode(repeatedBlock(0), 1<<30)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; err == nil || used > 1<<16 {
		t.Errorf("%d bytes reservados, erro %v", used, err)
	}
}

func FuzzDecode(f *testing.F) {
	for _, name := range samples {
		stream, size := sample(f, name)
		f.Add(stream, uint32(size))
	}
	w := newChunk(nil, true)
	w.longLiteral(noise(1, 100))
	w.short(nil, 20, 15)
	w.farMatch(30, 8)
	w.literal(noise(2, w.left()))
	w.half = 1
	w.farMatch(halfSize, 200)
	f.Add(block(w.bytes()), uint32(len(w.want)))
	f.Add(slices.Concat(repeatedBlock(1), []byte{0xCC, 6, 1, 2}), uint32(blockSize+2))
	f.Fuzz(func(t *testing.T, stream []byte, size uint32) {
		size %= 1 << 20
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		out, err := Decode(stream, int(size))
		runtime.ReadMemStats(&after)
		if err == nil && len(out) != int(size) {
			t.Fatalf("%d bytes, esperava %d", len(out), size)
		}
		// Cada trecho lê no máximo quatro vetores, e o conteúdo de cada um, até quatro
		// vetores dentro dele; as distâncias ocupam 8 bytes cada.
		if used, most := after.TotalAlloc-before.TotalAlloc, uint64(size)*64+8<<20; used > most {
			t.Fatalf("%d bytes reservados para um fluxo de %d e saída de %d", used, len(stream), size)
		}
	})
}

func BenchmarkDecode(b *testing.B) {
	stream, size := sample(b, "huffman")
	b.SetBytes(int64(size))
	for b.Loop() {
		if _, err := Decode(stream, size); err != nil {
			b.Fatal(err)
		}
	}
}

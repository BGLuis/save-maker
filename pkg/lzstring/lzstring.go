// Package lzstring implementa compressToBase64/decompressFromBase64 do
// lz-string, usado pelo RPG Maker MV para gravar os saves.
package lzstring

import (
	"errors"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ojson"
)

const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

var (
	errCorrupt  = errors.New("lzstring: dados corrompidos")
	errTooLarge = errors.New("lzstring: texto descomprimido grande demais")
)

// maxUnits limita o texto descomprimido: a saída cresce com o quadrado da
// entrada, e um arquivo pequeno poderia esgotar a memória. Saves reais têm
// poucos milhões de caracteres.
const maxUnits = 1 << 26

var reverse = func() (t [256]int8) {
	for i := range t {
		t[i] = -1
	}
	for i := range len(alphabet) {
		t[alphabet[i]] = int8(i)
	}
	return t
}()

type bitWriter struct {
	out []byte
	val int
	pos int
}

func (w *bitWriter) write(value, bits int) {
	for range bits {
		w.val = w.val<<1 | value&1
		value >>= 1
		if w.pos++; w.pos == 6 {
			w.out = append(w.out, alphabet[w.val])
			w.val, w.pos = 0, 0
		}
	}
}

func (w *bitWriter) flush() {
	w.out = append(w.out, alphabet[w.val<<(6-w.pos)])
}

// CompressToBase64 comprime um texto UTF-8.
func CompressToBase64(text []byte) []byte {
	if len(text) == 0 {
		return []byte("Q===")
	}
	units := toUnits(text)

	w := &bitWriter{out: make([]byte, 0, len(units)/4)}
	singles := map[uint16]int{}
	pending := map[int]uint16{}
	pairs := make(map[uint64]int, len(units)/4)
	size, enlargeIn, bits := 3, 2, 2

	shrink := func() {
		if enlargeIn--; enlargeIn == 0 {
			enlargeIn = 1 << bits
			bits++
		}
	}
	emit := func(code int) {
		if u, ok := pending[code]; ok {
			if u < 256 {
				w.write(0, bits)
				w.write(int(u), 8)
			} else {
				w.write(1, bits)
				w.write(int(u), 16)
			}
			shrink()
			delete(pending, code)
		} else {
			w.write(code, bits)
		}
		shrink()
	}

	current := -1
	for _, u := range units {
		single, ok := singles[u]
		if !ok {
			single = size
			singles[u] = single
			pending[single] = u
			size++
		}
		if current < 0 {
			current = single
			continue
		}
		key := uint64(current)<<16 | uint64(u)
		if code, ok := pairs[key]; ok {
			current = code
			continue
		}
		emit(current)
		pairs[key] = size
		size++
		current = single
	}
	emit(current)
	w.write(2, bits)
	w.flush()
	for len(w.out)%4 != 0 {
		w.out = append(w.out, '=')
	}
	return w.out
}

type bitReader struct {
	in   []byte
	pos  int
	val  int
	left int
	err  error
}

func (r *bitReader) read(bits int) int {
	v := 0
	for i := range bits {
		if r.left == 0 {
			if r.pos >= len(r.in) {
				r.err = errCorrupt
				return 0
			}
			d := reverse[r.in[r.pos]]
			if d < 0 || d == 64 {
				r.err = errCorrupt
				return 0
			}
			r.val, r.left = int(d), 6
			r.pos++
		}
		r.left--
		v |= (r.val >> r.left & 1) << i
	}
	return v
}

// DecompressFromBase64 devolve o texto original em UTF-8.
func DecompressFromBase64(in []byte) ([]byte, error) { return decompress(in, maxUnits) }

func decompress(in []byte, limit int) ([]byte, error) {
	type span struct{ start, size int }
	// As reservas abaixo crescem com a entrada, que pode ter saído de outra
	// compressão e ser enorme.
	if len(in) > limit {
		return nil, errTooLarge
	}
	r := &bitReader{in: in}
	dict := make([]span, 3, len(in)/2+4)
	out := make([]uint16, 0, len(in)*3)
	enlargeIn, bits := 4, 3

	switch r.read(2) {
	case 0:
		out = append(out, uint16(r.read(8)))
	case 1:
		out = append(out, uint16(r.read(16)))
	default:
		return nil, r.err
	}
	dict = append(dict, span{0, 1})
	last := span{0, 1}

	for r.err == nil {
		code := r.read(bits)
		if r.err != nil {
			break
		}
		var entry span
		switch {
		case code == 2:
			return fromUnits(out), nil
		case code < 2:
			u := uint16(r.read(8 + 8*code))
			if r.err != nil {
				return nil, r.err
			}
			entry = span{len(out), 1}
			out = append(out, u)
			dict = append(dict, entry)
			if enlargeIn--; enlargeIn == 0 {
				enlargeIn = 1 << bits
				bits++
			}
		case code < len(dict):
			src := dict[code]
			if src.size > limit-len(out) {
				return nil, errTooLarge
			}
			entry = span{len(out), src.size}
			out = append(out, out[src.start:src.start+src.size]...)
		case code == len(dict):
			if last.size+1 > limit-len(out) {
				return nil, errTooLarge
			}
			entry = span{len(out), last.size + 1}
			out = append(out, out[last.start:last.start+last.size]...)
			out = append(out, out[last.start])
		default:
			return nil, errCorrupt
		}
		// A entrada nova do dicionário é "anterior + primeiro caractere do atual",
		// que já está contígua na saída.
		dict = append(dict, span{last.start, last.size + 1})
		if enlargeIn--; enlargeIn == 0 {
			enlargeIn = 1 << bits
			bits++
		}
		last = entry
	}
	return nil, r.err
}

func toUnits(text []byte) []uint16 {
	units := make([]uint16, 0, len(text))
	for i := 0; i < len(text); {
		if text[i] == 0xED && i+2 < len(text) && text[i+1] >= 0xA0 {
			units = append(units, uint16(text[i]&0x0F)<<12|uint16(text[i+1]&0x3F)<<6|uint16(text[i+2]&0x3F))
			i += 3
			continue
		}
		r, n := utf8.DecodeRune(text[i:])
		i += n
		if r > 0xFFFF {
			r -= 0x10000
			units = append(units, 0xD800+uint16(r>>10), 0xDC00+uint16(r&0x3FF))
			continue
		}
		units = append(units, uint16(r))
	}
	return units
}

func fromUnits(units []uint16) []byte {
	buf := make([]byte, 0, len(units)+len(units)/8)
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
			buf = utf8.AppendRune(buf, (rune(u)-0xD800)<<10+rune(units[i+1])-0xDC00+0x10000)
			i++
			continue
		}
		buf = ojson.AppendUnit(buf, u)
	}
	return buf
}

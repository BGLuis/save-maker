package enigma

import "errors"

var errPacked = errors.New("bloco comprimido corrompido")

type bitReader struct {
	src  []byte
	pos  int
	tag  byte
	left int
	err  error
}

func (r *bitReader) byte() int {
	if r.pos >= len(r.src) {
		r.err = errPacked
		return 0
	}
	r.pos++
	return int(r.src[r.pos-1])
}

func (r *bitReader) bit() int {
	if r.left == 0 {
		r.tag, r.left = byte(r.byte()), 8
	}
	r.left--
	b := int(r.tag >> 7)
	r.tag <<= 1
	return b
}

func (r *bitReader) gamma() int {
	n := 1
	for {
		n = n<<1 | r.bit()
		if n >= 1<<30 {
			r.err = errPacked
		}
		if r.err != nil || r.bit() == 0 {
			return n
		}
	}
}

// depack descomprime um bloco aPLib. max limita a saída, porque poucos bytes de
// um bloco corrompido podem pedir uma cópia de centenas de MiB.
func depack(src []byte, max int) ([]byte, error) {
	r := &bitReader{src: src}
	out := []byte{byte(r.byte())}
	last, afterMatch := 0, false

	match := func(offset, length int) {
		if offset <= 0 || offset > len(out) || length > max-len(out) {
			r.err = errPacked
			return
		}
		for range length {
			out = append(out, out[len(out)-offset])
		}
		last, afterMatch = offset, true
	}

	for r.err == nil {
		if len(out) > max {
			return nil, errPacked
		}
		switch {
		case r.bit() == 0:
			out = append(out, byte(r.byte()))
			afterMatch = false
		case r.bit() == 0:
			high := r.gamma()
			if !afterMatch && high == 2 {
				match(last, r.gamma())
				continue
			}
			high -= 2
			if !afterMatch {
				high--
			}
			offset := high<<8 | r.byte()
			length := r.gamma()
			if offset >= 32000 {
				length++
			}
			if offset >= 1280 {
				length++
			}
			if offset < 128 {
				length += 2
			}
			match(offset, length)
		case r.bit() == 0:
			b := r.byte()
			if b>>1 == 0 {
				return out, r.err
			}
			match(b>>1, 2+(b&1))
		default:
			offset := r.bit()<<3 | r.bit()<<2 | r.bit()<<1 | r.bit()
			var b byte
			if offset > len(out) {
				return nil, errPacked
			}
			if offset > 0 {
				b = out[len(out)-offset]
			}
			out = append(out, b)
			afterMatch = false
		}
	}
	return nil, r.err
}

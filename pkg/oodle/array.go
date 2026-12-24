package oodle

// maxDepth limita os vetores cujos literais são outro vetor.
const maxDepth = 4

// array lê um vetor de bytes, com no máximo limit deles: sem compressão, em Huffman ou
// por repetições.
func (r *reader) array(limit, depth int) []byte {
	if r.err != nil || len(r.data) == 0 {
		r.fail(errCorrupt)
		return nil
	}
	kind, short := r.data[0]>>4&7, r.data[0]&0x80 != 0
	if kind == 0 {
		var n uint64
		if short {
			n = r.be(2) & 0xFFF
		} else {
			n = r.be(3) & 0xFFFFF
		}
		if n > uint64(limit) {
			r.fail(errCorrupt)
		}
		return r.take(int(n))
	}
	var size, packed int
	if short {
		word := r.be(3)
		packed = int(word & 0x3FF)
		size = packed + int(word>>10&0x3FF) + 1
	} else {
		word := r.be(5)
		size, packed = int(word>>18&0x3FFFF)+1, int(word&0x3FFFF)
	}
	if size > limit || packed >= size {
		r.fail(errCorrupt)
	}
	data := r.take(packed)
	if r.err != nil {
		return nil
	}
	var out []byte
	var err error
	switch kind {
	case 2, 4:
		out = make([]byte, size)
		err = huffman(data, out, kind == 4)
	case 3:
		out, err = runLength(data, size, depth)
	default:
		err = unsupported("tipo de vetor")
	}
	if err != nil {
		r.fail(err)
		return nil
	}
	return out
}

// runLength junta os literais, no começo de data, seguindo os comandos, lidos do fim
// para trás. Cada comando copia literais e depois repete o byte fill.
func runLength(data []byte, size, depth int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errCorrupt
	}
	if len(data) == 1 {
		out := make([]byte, size)
		fill(out, data[0])
		return out, nil
	}
	// Com um zero na frente, literais e comandos dividem os mesmos bytes e se encontram
	// no meio.
	shared := data[0] == 0
	literals, commands := data[1:], data[1:]
	if !shared {
		if depth >= maxDepth {
			return nil, unsupported("vetores aninhados")
		}
		r := &reader{data: data}
		literals = r.array(size, depth+1)
		if r.err != nil {
			return nil, r.err
		}
		commands = r.data
	}
	used, left := 0, len(commands) // literais copiados e comandos por ler
	next := func() (int, bool) {
		if left == 0 || shared && left <= used {
			return 0, false
		}
		left--
		return int(commands[left]), true
	}
	available := func() int {
		if shared {
			return left - used
		}
		return len(literals) - used
	}
	out := make([]byte, 0, size)
	var filler byte
	for len(out) < size {
		command, ok := next()
		low := 0
		if ok && command >= 0x02 && command <= 0x2F {
			low, ok = next()
		}
		if !ok {
			return nil, errCorrupt
		}
		var literal, repeat int
		switch {
		case command >= 0x30:
			literal, repeat = 15-command&0x0F, command>>4
		case command >= 0x10:
			v := (command-0x10)<<8 | low
			literal, repeat = v&0x3F, v>>6
		case command >= 0x09:
			repeat = ((command-0x09)<<8 | low + 1) * 128
		case command >= 0x02:
			literal = ((command-0x02)<<8 | low + 1) * 64
		case command == 0x01:
			if available() < 1 {
				return nil, errCorrupt
			}
			filler = literals[used]
			used++
			continue
		default:
			literal = 15
		}
		if literal > available() || literal+repeat > size-len(out) {
			return nil, errCorrupt
		}
		out = append(out, literals[used:used+literal]...)
		used += literal
		at := len(out)
		out = out[:at+repeat]
		fill(out[at:], filler)
	}
	if available() != 0 || !shared && left != 0 {
		return nil, errCorrupt
	}
	return out, nil
}

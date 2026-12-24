package oodle

import "math/bits"

const maxCodeBits = 11

// codeTable diz, para cada 11 bits seguintes, de que byte é o código no começo deles e
// quantos bits ele tem.
type codeTable [1 << maxCodeBits]struct{ symbol, bits byte }

// huffman preenche out. Os códigos vêm em grupos de três fluxos; com six, em dois
// grupos, um para cada metade.
func huffman(data, out []byte, six bool) error {
	r := &bitReader{data: data}
	table, err := readTable(r)
	if err != nil {
		return err
	}
	rest := &reader{data: data[(r.pos+7)/8:]}
	if !six {
		return table.decode(rest, out)
	}
	first := &reader{data: rest.take(rest.le(3))}
	if rest.err != nil {
		return rest.err
	}
	half := (len(out) + 1) / 2
	if err := table.decode(first, out[:half]); err != nil {
		return err
	}
	return table.decode(rest, out[half:])
}

// decode lê um grupo. O primeiro fluxo tem o próprio tamanho; os outros dividem o
// resto, o terceiro a partir do começo e o segundo a partir do fim, de trás para frente.
func (t *codeTable) decode(r *reader, out []byte) error {
	first := r.take(r.le(2))
	if r.err != nil {
		return r.err
	}
	shared := r.data
	a, b, c := 0, 0, 0 // bits lidos de cada fluxo
	for i := range out {
		var window uint32
		var pos *int
		switch i % 3 {
		case 0:
			window, pos = forward(first, a), &a
		case 1:
			window, pos = backward(shared, b), &b
		default:
			window, pos = forward(shared, c), &c
		}
		code := t[window&(1<<maxCodeBits-1)]
		out[i] = code.symbol
		*pos += int(code.bits)
	}
	if a > len(first)*8 || b+c > len(shared)*8 {
		return errCorrupt
	}
	return nil
}

// forward e backward devolvem ao menos 17 bits a partir de pos. Depois do fim vêm
// zeros, e decode confere no final se algum foi usado.
func forward(data []byte, pos int) (v uint32) {
	at := pos >> 3
	if at+3 <= len(data) {
		v = uint32(data[at]) | uint32(data[at+1])<<8 | uint32(data[at+2])<<16
	} else {
		for i := at; i < len(data); i++ {
			v |= uint32(data[i]) << (8 * (i - at))
		}
	}
	return v >> (pos & 7)
}

func backward(data []byte, pos int) (v uint32) {
	at := len(data) - 1 - pos>>3
	if at >= 2 {
		v = uint32(data[at]) | uint32(data[at-1])<<8 | uint32(data[at-2])<<16
	} else {
		for i := at; i >= 0; i-- {
			v |= uint32(data[i]) << (8 * (at - i))
		}
	}
	return v >> (pos & 7)
}

// bitReader lê a descrição dos códigos, do bit mais alto ao mais baixo de cada byte.
type bitReader struct {
	data []byte
	pos  int
	err  error
}

func (r *bitReader) bits(n int) (v int) {
	for range n {
		if r.pos >= len(r.data)*8 {
			r.err = errCorrupt
			return 0
		}
		v = v<<1 | int(r.data[r.pos/8]>>(7-r.pos%8)&1)
		r.pos++
	}
	return v
}

// unary conta os zeros antes do próximo 1.
func (r *bitReader) unary(limit int) (zeros int) {
	for r.bits(1) == 0 && r.err == nil {
		if zeros++; zeros > limit {
			r.err = errCorrupt
		}
	}
	return zeros
}

func readTable(r *bitReader) (*codeTable, error) {
	if r.bits(2) != 0b10 && r.err == nil {
		return nil, unsupported("tabela de códigos")
	}
	rice := r.bits(2)
	count := r.bits(8) + 1
	spans := spanCount(r, count)

	// As partes em unário de todos os valores vêm antes dos outros bits deles.
	var lengthUnary [256]int
	for i := range count {
		lengthUnary[i] = r.unary(48)
	}
	var spanUnary [256]int
	for i := range spans {
		spanUnary[i] = r.unary(8)
	}

	var lengths [256]int
	estimate := 30
	for i := range count {
		v := lengthUnary[i]<<rice | r.bits(rice)
		step := v >> 1
		if v&1 == 1 {
			step = -(v + 1) >> 1
		}
		lengths[i] = step + estimate>>2 + 1
		if r.err != nil || lengths[i] < 1 || lengths[i] > maxCodeBits {
			return nil, errCorrupt
		}
		estimate += step
	}

	// Os bytes usados vêm em intervalos alternados: quantos pular e quantos usar. Os que
	// faltarem depois do último são seguidos.
	var symbols [256]byte
	taken, value := 0, 0
	use := func(n int) bool {
		if n > count-taken || n > 256-value {
			return false
		}
		for range n {
			symbols[taken] = byte(value)
			taken++
			value++
		}
		return true
	}
	for i := range spans {
		u := spanUnary[i]
		if i%2 != spans%2 {
			value += 1<<(u+1) | r.bits(u+1) - 1
		} else if !use(1<<u | r.bits(u)) {
			return nil, errCorrupt
		}
	}
	if !use(count-taken) || r.err != nil {
		return nil, errCorrupt
	}
	return buildTable(symbols[:count], lengths[:count])
}

// spanCount lê um número menor que choices no mínimo de bits que o distingue.
func spanCount(r *bitReader, count int) int {
	if count == 256 {
		return 0
	}
	choices := 2 * min(count, 257-count)
	width := bits.Len(uint(choices - 1))
	short := 1<<width - choices
	v := r.bits(width - 1)
	if v >= short {
		v = v<<1 | r.bits(1) - short
	}
	return v
}

// buildTable distribui os códigos em ordem de tamanho e, dentro dele, do valor do byte.
func buildTable(symbols []byte, lengths []int) (*codeTable, error) {
	var count [maxCodeBits + 1]int
	space := 0
	for _, n := range lengths {
		count[n]++
		space += 1 << (maxCodeBits - n)
	}
	// Um código completo ocupa a tabela toda, sem sobra nem repetição.
	if space != 1<<maxCodeBits {
		return nil, errCorrupt
	}
	var next [maxCodeBits + 1]int
	code := 0
	for n := 1; n <= maxCodeBits; n++ {
		next[n] = code
		code = (code + count[n]) << 1
	}
	t := &codeTable{}
	for i, n := range lengths {
		// O primeiro bit do código chega no bit mais baixo.
		mirrored := int(bits.Reverse32(uint32(next[n])) >> (32 - n))
		next[n]++
		for at := mirrored; at < len(t); at += 1 << n {
			t[at].symbol, t[at].bits = symbols[i], byte(n)
		}
	}
	return t, nil
}

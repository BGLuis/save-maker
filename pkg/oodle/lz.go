package oodle

// output é o fluxo já descomprimido, com espaço para o trecho atual.
type output struct {
	dst  []byte
	at   int
	last int // distância da última cópia
	// Os literais são a diferença para o byte que está last atrás.
	delta bool
	err   error
}

func (o *output) literals(r *reader, n, limit int) {
	from := r.take(n)
	switch {
	case r.err != nil:
		o.err = r.err
	case n > limit-o.at || o.delta && o.last > o.at:
		o.err = errCorrupt
	}
	if o.err != nil {
		return
	}
	if !o.delta {
		o.at += copy(o.dst[o.at:], from)
		return
	}
	for _, b := range from {
		o.dst[o.at] = b + o.dst[o.at-o.last]
		o.at++
	}
}

func (o *output) match(offset, n, limit int) {
	if o.err != nil {
		return
	}
	if offset < minOffset || offset > o.at || n > limit-o.at {
		o.err = errCorrupt
		return
	}
	// Uma cópia maior que a distância repete o que acabou de escrever.
	from, end := o.at-offset, o.at+n
	for o.at < end {
		o.at += copy(o.dst[o.at:end], o.dst[from:o.at])
	}
	o.last = offset
}

// longLength lê os tamanhos que não cabem no comando.
func (r *reader) longLength() int {
	n := r.le(1)
	if n > 251 {
		n += 4 * r.le(2)
	}
	return n
}

// queue são distâncias consumidas em ordem.
type queue []int

func (q *queue) next(o *output) int {
	if len(*q) == 0 {
		o.err = errCorrupt
		return 0
	}
	v := (*q)[0]
	*q = (*q)[1:]
	return v
}

// decodeMatches monta o trecho que vai de start ao fim de dst a partir de literais e
// cópias.
func decodeMatches(r *reader, dst []byte, start int, delta bool) error {
	size := len(dst) - start
	out := &output{dst: dst, at: start, last: minOffset, delta: delta}
	// O fluxo começa com 8 bytes soltos, de onde a primeira cópia pode partir.
	if start == 0 {
		if size < minOffset {
			return errCorrupt
		}
		out.at = copy(dst, r.take(minOffset))
	}
	literals := &reader{data: r.array(size, 0)}
	commands := r.array(size, 0)
	split := len(commands)
	if size > halfSize {
		split = r.le(2)
	}
	near := r.nearOffsets(size)

	const more = 0xFFF
	counts := r.le(3)
	farCounts := [2]int{counts >> 12, counts & more}
	for i, n := range farCounts {
		if n == more {
			farCounts[i] = r.le(2)
		}
	}
	var far [2]queue
	for i, n := range farCounts {
		// Cada distância ocupa ao menos 3 bytes.
		if n > len(r.data)/3 {
			return errCorrupt
		}
		far[i] = make(queue, n)
		for j := range far[i] {
			v := r.le(3)
			if v >= 0xC00000 {
				v += r.le(1) << 22
			}
			far[i][j] = v
		}
	}
	if r.err != nil {
		return r.err
	}
	if split > len(commands) {
		return errCorrupt
	}
	lengths := r // o que sobrou

	for i, commands := range [2][]byte{commands[:split], commands[split:]} {
		half := start + i*halfSize
		if half >= len(dst) {
			break
		}
		end := min(len(dst), half+halfSize)
		for _, b := range commands {
			command := int(b)
			switch {
			case command >= 24:
				out.literals(literals, command&7, end)
				offset := out.last
				if command&0x80 == 0 {
					offset = near.next(out)
				}
				out.match(offset, command>>3&15, end)
			case command == 0:
				out.literals(literals, lengths.longLength()+64, end)
			case command == 1:
				out.match(near.next(out), lengths.longLength()+91, end)
			default:
				n := command + 5
				if command == 2 {
					n = lengths.longLength() + 29
				}
				// A distância é guardada sem o que já se andou nesta metade.
				out.match(far[i].next(out)+out.at-half, n, end)
			}
			if out.err != nil || lengths.err != nil {
				return errCorrupt
			}
		}
		out.literals(literals, end-out.at, end)
		if out.err != nil {
			return out.err
		}
	}
	return nil
}

func (r *reader) nearOffsets(size int) queue {
	const split = 0xFFFF
	n := r.le(2)
	if n != split {
		raw := r.take(2 * n)
		out := make(queue, len(raw)/2)
		for i := range out {
			out[i] = int(raw[2*i]) | int(raw[2*i+1])<<8
		}
		return out
	}
	high, low := r.array(size, 0), r.array(size, 0)
	if len(high) != len(low) {
		r.fail(errCorrupt)
		return nil
	}
	out := make(queue, len(high))
	for i := range out {
		out[i] = int(high[i])<<8 | int(low[i])
	}
	return out
}

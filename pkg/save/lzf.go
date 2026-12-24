package save

const (
	lzfHashBits  = 14
	lzfMaxRun    = 1 << 5 // bytes literais de um bloco
	lzfMaxOffset = 1 << 13
	lzfMaxMatch  = 7 + 255 + 2
)

// unlzf abre um LZF sem cabeçalho. O formato não tem assinatura, tamanho nem
// conferência: por isso tudo é validado antes de reservar memória, e chegar ao limite
// não prova que os dados são LZF.
func unlzf(data []byte, limit int) []byte {
	size := lzfSize(data)
	if size <= 0 || size >= limit {
		return nil
	}
	out := make([]byte, 0, size)
	for i := 0; i < len(data); {
		n, offset, next := lzfBlock(data, i)
		if offset == 0 {
			out = append(out, data[next-n:next]...)
		}
		// A referência pode alcançar o que ela mesma está escrevendo.
		for from := len(out) - offset; offset > 0 && n > 0; n-- {
			out = append(out, out[from])
			from++
		}
		i = next
	}
	return out
}

// lzfSize devolve o tamanho descomprimido, ou -1 se data não for LZF do começo ao fim.
func lzfSize(data []byte) int {
	size := 0
	for i := 0; i < len(data); {
		n, offset, next := lzfBlock(data, i)
		if next > len(data) || offset > size {
			return -1
		}
		size += n
		i = next
	}
	return size
}

// lzfBlock lê o bloco em i: quantos bytes ele vale, a que distância está a cópia, ou
// zero se os bytes vêm no próprio bloco, e onde começa o próximo.
func lzfBlock(data []byte, i int) (n, offset, next int) {
	ctrl := int(data[i])
	i++
	if ctrl < lzfMaxRun {
		return ctrl + 1, 0, i + ctrl + 1
	}
	n = ctrl>>5 + 2
	if ctrl>>5 == 7 {
		if i < len(data) {
			n += int(data[i])
		}
		i++
	}
	if i < len(data) {
		offset = (ctrl&0x1f)<<8 + int(data[i]) + 1
	}
	return n, offset, i + 1
}

func toLZF(data []byte) []byte {
	out := make([]byte, 0, len(data)/2)
	var seen [1 << lzfHashBits]int32 // última posição de cada trio de bytes, mais um
	literal := 0                     // onde começam os bytes ainda não gravados
	flush := func(end int) {
		for literal < end {
			n := min(end-literal, lzfMaxRun)
			out = append(append(out, byte(n-1)), data[literal:literal+n]...)
			literal += n
		}
	}
	remember := func(i int) (last int) {
		if i+2 >= len(data) {
			return -1
		}
		trio := uint32(data[i])<<16 | uint32(data[i+1])<<8 | uint32(data[i+2])
		slot := &seen[trio*2654435761>>(32-lzfHashBits)]
		last = int(*slot) - 1
		*slot = int32(i + 1)
		return last
	}
	for i := 0; i < len(data); {
		from, n := remember(i), 0
		if from >= 0 && i-from <= lzfMaxOffset {
			for i+n < len(data) && n < lzfMaxMatch && data[from+n] == data[i+n] {
				n++
			}
		}
		if n < 3 {
			i++
			continue
		}
		flush(i)
		offset := i - from - 1
		if n-2 < 7 {
			out = append(out, byte((n-2)<<5|offset>>8), byte(offset))
		} else {
			out = append(out, byte(7<<5|offset>>8), byte(n-2-7), byte(offset))
		}
		for end := i + n; i < end; {
			if i++; i < end {
				remember(i)
			}
		}
		literal = i
	}
	flush(len(data))
	return out
}

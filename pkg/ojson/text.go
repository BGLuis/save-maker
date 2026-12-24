package ojson

// appendEdited grava text sobre quoted, o texto original de was, e mantém os escapes do
// começo e do fim que não mudaram. Um JSON guardado como texto dentro de outro é um
// valor só, e a edição de um número dele não pode reescrever o resto.
func appendEdited(buf, quoted []byte, was, text string) []byte {
	head := 0
	for head < min(len(was), len(text)) && was[head] == text[head] {
		head++
	}
	tail := 0
	for tail < min(len(was), len(text))-head && was[len(was)-1-tail] == text[len(text)-1-tail] {
		tail++
	}
	p := parser{data: quoted[1 : len(quoted)-1]}
	start, from, at := 0, 0, 0
	for at < len(was)-tail {
		if at <= head {
			start, from = p.pos, at
		}
		at += p.unit()
	}
	if at <= head {
		start, from = p.pos, at
	}
	middle := appendString(nil, text[from:len(text)-(len(was)-at)])
	size := len(buf)
	buf = append(append(buf, '"'), p.data[:start]...)
	buf = append(buf, middle[1:len(middle)-1]...)
	buf = append(append(buf, p.data[p.pos:]...), '"')
	// Dois substitutos isolados que ficassem lado a lado virariam um caractere só.
	check := parser{data: buf, pos: size}
	if back, err := check.str(); err != nil || back != text {
		return appendString(buf[:size], text)
	}
	return buf
}

// unit avança um byte ou um escape inteiro de um texto já validado e devolve quantos
// bytes ele vale.
func (p *parser) unit() int {
	p.pos++
	if p.data[p.pos-1] != '\\' {
		return 1
	}
	p.pos++
	if p.data[p.pos-1] != 'u' {
		return 1
	}
	u, _ := p.hex4()
	if next := p.data[p.pos:]; u >= 0xD800 && u < 0xDC00 && len(next) >= 6 && next[0] == '\\' && next[1] == 'u' {
		low := parser{data: next, pos: 2}
		if lo, _ := low.hex4(); lo >= 0xDC00 && lo < 0xE000 {
			p.pos += 6
			return 4
		}
	}
	return len(AppendUnit(nil, u))
}

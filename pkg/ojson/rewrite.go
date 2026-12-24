package ojson

import "bytes"

// maxGaps limita a soma dos espaços copiados para itens novos: repetidos em milhões
// de itens, os de um arquivo hostil esgotariam a memória.
const maxGaps = 1 << 20

// Rewrite grava v sobre o texto de onde ele foi lido e muda só o que é diferente:
// espaços, escapes e números do resto continuam como o jogo os escreveu. Os itens
// novos imitam os espaços dos vizinhos, e uma chave repetida é gravada uma vez só,
// com o valor que vale, o último. original precisa ter sido aceito por Parse,
// a menos do que houver em volta da raiz, que é copiado.
func Rewrite(original []byte, v any) []byte {
	r := rewriter{parser: parser{data: original, pos: max(0, bytes.IndexAny(original, "{[")), notFinite: true}, gaps: maxGaps}
	r.out = append(make([]byte, 0, len(original)), original[:r.pos]...)
	r.value(v)
	return append(r.out, original[r.pos:]...)
}

type rewriter struct {
	parser
	out  []byte
	gaps int // espaços que ainda podem ser copiados
}

func (r *rewriter) value(v any) {
	switch t := v.(type) {
	case *Object:
		if r.data[r.pos] == '{' {
			r.object(t)
			return
		}
	case *Array:
		if r.data[r.pos] == '[' {
			r.array(t)
			return
		}
	}
	start := r.pos
	old, _ := r.parser.value()
	was, _ := old.(string)
	text, ok := v.(string)
	switch {
	case old == v:
		r.out = append(r.out, r.data[start:r.pos]...)
	case ok && was != "":
		r.out = appendEdited(r.out, r.data[start:r.pos], was, text)
	default:
		r.out = appendValue(r.out, v, "", "")
	}
}

func (r *rewriter) object(o *Object) {
	r.open()
	seen := make(map[string]bool, o.Len())
	lead, colon := []byte(nil), []byte(":")
	space := r.gap()
	for r.data[r.pos] != '}' {
		start := r.pos
		key, _ := r.str()
		end := r.pos
		r.next(':')
		r.space()
		lead, colon = space, r.data[end:r.pos]
		v, kept := o.Get(key)
		if kept = kept && !seen[key]; kept {
			r.comma(len(seen) > 0)
			r.out = append(append(r.out, lead...), r.data[start:r.pos]...)
			r.value(v)
			seen[key] = true
		} else {
			r.parser.value()
		}
		space = r.after(kept)
	}
	for _, key := range o.keys {
		if !seen[key] {
			if !r.copyGap(len(lead) + len(colon)) {
				lead, colon = nil, []byte(":")
			}
			r.comma(len(seen) > 0)
			r.out = append(appendString(append(r.out, lead...), key), colon...)
			r.out = appendValue(r.out, o.values[key], "", "")
			seen[key] = true
		}
	}
	r.close(space)
}

func (r *rewriter) array(a *Array) {
	r.open()
	var lead []byte
	space := r.gap()
	i := 0
	for ; r.data[r.pos] != ']'; i++ {
		lead = space
		kept := i < len(a.Items)
		if kept {
			r.comma(i > 0)
			r.out = append(r.out, lead...)
			r.value(a.Items[i])
		} else {
			r.parser.value()
		}
		space = r.after(kept)
	}
	for ; i < len(a.Items); i++ {
		if !r.copyGap(len(lead)) {
			lead = nil
		}
		r.comma(i > 0)
		r.out = appendValue(append(r.out, lead...), a.Items[i], "", "")
	}
	r.close(space)
}

func (r *rewriter) open() {
	r.out = append(r.out, r.data[r.pos])
	r.pos++
}

func (r *rewriter) close(space []byte) {
	r.out = append(append(r.out, space...), r.data[r.pos])
	r.pos++
}

func (r *rewriter) comma(needed bool) {
	if needed {
		r.out = append(r.out, ',')
	}
}

// copyGap desconta n do que ainda se pode copiar e diz se coube.
func (r *rewriter) copyGap(n int) bool {
	if n > r.gaps {
		return false
	}
	r.gaps -= n
	return true
}

// gap avança pelos espaços e os devolve.
func (r *rewriter) gap() []byte {
	start := r.pos
	r.space()
	return r.data[start:r.pos]
}

// after passa pela vírgula depois de um item, se houver, e devolve os espaços antes
// do próximo item ou do fim.
func (r *rewriter) after(kept bool) []byte {
	space := r.gap()
	if r.data[r.pos] != ',' {
		return space
	}
	if kept {
		r.out = append(r.out, space...)
	}
	r.pos++
	return r.gap()
}

package save

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/ojson"
)

const (
	engineTLD   = "Unity (The Long Dark)"
	tldSections = "m_Dict"
	// maxTLDSections limita a soma das seções abertas, e maxTLDSection cada uma: as de
	// um save real têm cerca de 1 MiB.
	maxTLDSections = maxLayer
	maxTLDSection  = 16 << 20
	// maxTLDTexts limita os textos em JSON abertos um dentro do outro. O jogo usa quatro:
	// a seção, o inventário, o item e uma parte do item.
	maxTLDTexts = 8
	// maxTLDDepth limita os níveis da árvore inteira, com a soma dos textos abertos: cada
	// um traria a sua própria cota, e exportar custa níveis vezes valores.
	maxTLDDepth = 100
)

var errTLDTooLarge = errors.New("o valor é grande demais: o save passaria do tamanho que este programa consegue reabrir")

// tldDoc é um save do The Long Dark: um JSON em LZF em que cada valor de m_Dict é uma
// seção, o base64 de outro JSON em LZF. Dentro delas, quase todo valor é um texto com
// mais um JSON. Só o texto fica guardado, e a árvore o abre quando ele é visitado: uma
// seção sem edição volta ao arquivo como estava.
type tldDoc struct {
	TreeOnly
	*jsonDoc
	sections map[string]string // as que a árvore abre, pela chave, como vieram no arquivo
	size     int               // a soma delas agora, descomprimidas
	last     [maxTLDTexts + 1]tldText
	listed   map[string]Node // os nós das seções, pelo texto delas
}

// tldText é um JSON aberto de dentro de um texto.
type tldText struct {
	path    []string // onde packed está no JSON de fora
	packed  string
	section bool
	text    []byte
	root    *ojson.Object
	height  int // níveis de root
}

// openTLD devolve nil se d não for um save do jogo.
func openTLD(d *jsonDoc) *tldDoc {
	names := append([]string{d.box.outer}, d.box.inner...)
	dict := d.root.Object(tldSections)
	if dict == nil || names[len(names)-1] != "lzf" || height(d.root) > maxTLDDepth {
		return nil
	}
	t := &tldDoc{jsonDoc: d, sections: map[string]string{}}
	// global vem primeiro porque é ela que identifica o save: se outra seção tomasse o lugar
	// dela, o arquivo reabriria como outro formato.
	for _, key := range append([]string{"global"}, dict.Keys()...) {
		packed, _ := field(dict, key).(string)
		size := lzfSize(unpackTLD(packed))
		if t.sections[key] == "" && size > 0 && size <= min(maxTLDSections-t.size, maxTLDSection) {
			t.size += size
			t.sections[key] = packed
		}
	}
	if _, ok := t.open([]string{tldSections, "global"}, field(dict, "global"), 1, 2, false); !ok || t.sections["global"] == "" {
		return nil
	}
	d.engine = engineTLD
	return t
}

func unpackTLD(packed string) []byte { return decodeExact(base64.StdEncoding, []byte(packed)) }

// height conta os níveis de v, com o dele.
func height(v any) int {
	most := 0
	switch t := v.(type) {
	case *ojson.Object:
		for _, key := range t.Keys() {
			most = max(most, height(field(t, key)))
		}
	case *ojson.Array:
		for _, item := range t.Items {
			most = max(most, height(item))
		}
	}
	return most + 1
}

// open abre o JSON que v guarda como texto. path é o caminho dele no JSON de fora, e
// level, quantos textos o envolvem; depth é o nível dele na árvore. O resultado só pode ser alterado se for fresh.
func (d *tldDoc) open(path []string, v any, level, depth int, fresh bool) (tldText, bool) {
	packed, _ := v.(string)
	section := level == 1 && len(path) == 2 && path[0] == tldSections && d.sections[path[1]] != ""
	if level > maxTLDTexts || packed == "" || !section && packed[0] != '{' {
		return tldText{}, false
	}
	if last := d.last[level]; !fresh && last.packed == packed {
		return last, depth+last.height <= maxTLDDepth
	}
	t := tldText{packed: packed, section: section, text: []byte(packed)}
	if section {
		t.text = unlzf(unpackTLD(packed), maxTLDSection+1)
	}
	// O JToken do Newtonsoft, com que os editores leem o save, aceita NaN e Infinity, e o
	// jogo parece gravá-los.
	root, _ := ojson.ParseNotFinite(t.text)
	t.root, _ = root.(*ojson.Object)
	if t.root == nil {
		return tldText{}, false
	}
	t.height = height(t.root)
	if !fresh {
		d.last[level] = t
	}
	return t, depth+t.height <= maxTLDDepth
}

// enter segue path e devolve o save e os textos abertos no caminho, de fora para
// dentro, e o resto do caminho dentro do último.
func (d *tldDoc) enter(path []string, fresh bool) (texts []tldText, rest []string, err error) {
	texts = []tldText{{root: d.root}}
	var cur any = d.root
	start := 0
	for i, key := range path {
		var ok bool
		if cur, ok = child(cur, key); !ok {
			return nil, nil, noPath(path)
		}
		if t, ok := d.open(path[start:i+1], cur, len(texts), i+1, fresh); ok {
			t.path = path[start : i+1]
			texts = append(texts, t)
			cur, start = t.root, i+1
		}
	}
	return texts, path[start:], nil
}

// Children lista os filhos do nó em path.
func (d *tldDoc) Children(path []string) ([]Node, error) {
	texts, rest, err := d.enter(path, false)
	if err != nil {
		return nil, err
	}
	in := &jsonDoc{root: texts[len(texts)-1].root}
	nodes, err := in.Children(rest)
	listed := map[string]Node{}
	for i, n := range nodes {
		switch n.Kind {
		case "null":
			// O arquivo não diz que tipo o jogo espera no lugar do null.
			nodes[i].ReadOnly = true
		case "string":
			at := append(rest[:len(rest):len(rest)], n.Key)
			section := len(texts) == 1 && len(rest) == 1 && rest[0] == tldSections && d.sections[n.Key] != ""
			node, ok := d.listed[n.Value]
			if !ok || !section {
				node = n
				if t, ok := d.open(at, n.Value, len(texts), len(path)+1, false); ok {
					node = nodeOf(n.Key, t.root)
				}
			}
			node.Key = n.Key
			nodes[i] = node
			if section {
				listed[n.Value] = node
			}
		}
	}
	if len(listed) > 0 {
		d.listed = listed
	}
	return nodes, err
}

// SetNode troca um valor simples, mantendo o tipo atual.
func (d *tldDoc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *tldDoc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *tldDoc) setNode(path []string, value string, write bool) error {
	// Conferir faz o mesmo que gravar, em cópias, porque só o resultado diz se cabe.
	texts, rest, err := d.enter(path, true)
	if err != nil {
		return err
	}
	in := &jsonDoc{root: texts[len(texts)-1].root}
	current, err := in.lookup(rest)
	if err != nil {
		return err
	}
	switch t := current.(type) {
	case nil:
		return ErrUnsupported
	case *ojson.Object, *ojson.Array:
		return errors.New("este nó guarda um valor composto; edite os campos dele")
	case ojson.Number:
		if value == string(t) {
			return nil
		}
		if value, err = tldNumber(string(t), value); err != nil {
			return err
		}
	}
	if len(texts) == 1 {
		return in.setNode(rest, value, write)
	}
	if err := in.setNode(rest, value, true); err != nil {
		return err
	}
	for i := len(texts) - 1; i > 0; i-- {
		t := texts[i]
		text := ojson.Rewrite(t.text, t.root)
		if bytes.Equal(text, t.text) {
			return nil
		}
		if t.section {
			if len(text) > maxTLDSection || d.size-len(t.text)+len(text) > maxTLDSections {
				return errTLDTooLarge
			}
			if write {
				text = d.pack(t.path[1], text, t.root)
				d.size += lzfSize(unpackTLD(string(text))) - len(t.text)
			}
		}
		out := &jsonDoc{root: texts[i-1].root}
		if err := out.setNode(t.path, string(text), i > 1 || write); err != nil {
			return err
		}
	}
	return nil
}

// export devolve o mesmo que treeJSON, sem criar um Node e um caminho por valor: em uma
// seção hostil, com milhões deles, isso multiplicaria a memória por quatro.
func (d *tldDoc) export() any {
	v, _ := ojson.Parse(ojson.Marshal(d.root))
	return d.expand(v, nil, 1, 0)
}

// expand troca os textos dentro de v pelo JSON que eles guardam. path só importa até a
// chave das seções, e depth é o nível de v na árvore.
func (d *tldDoc) expand(v any, path []string, level, depth int) any {
	inside := func(key string) []string {
		if len(path) > 2 {
			return path
		}
		return append(path[:len(path):len(path)], key)
	}
	switch t := v.(type) {
	case string:
		if in, ok := d.open(path, t, level, depth, true); ok {
			return d.expand(in.root, nil, level+1, depth)
		}
	case ojson.Number:
		// NaN e Infinity não existem em JSON e saem como texto.
		if strings.HasSuffix(string(t), "NaN") || strings.HasSuffix(string(t), "Infinity") {
			return string(t)
		}
	case *ojson.Array:
		at := inside("")
		for i, item := range t.Items {
			t.Items[i] = d.expand(item, at, level, depth+1)
		}
	case *ojson.Object:
		for _, key := range t.Keys() {
			t.Set(key, d.expand(field(t, key), inside(key), level, depth+1))
		}
	}
	return v
}

// restore também desfaz o tamanho das seções.
func (d *tldDoc) restore(data []byte) error {
	if err := d.jsonDoc.restore(data); err != nil {
		return err
	}
	d.size = 0
	for key := range d.sections {
		packed, _ := field(d.root.Object(tldSections), key).(string)
		d.size += lzfSize(unpackTLD(packed))
	}
	return nil
}

// pack devolve a seção key com o conteúdo text, já lido em root, que é consumido. Se
// todos os valores são os do arquivo, ela volta como o jogo a escreveu, mesmo que os
// escapes de um texto redigitado sejam outros, e o save deixa de ter mudança.
func (d *tldDoc) pack(key string, text []byte, root *ojson.Object) []byte {
	original := d.sections[key]
	if was, ok := d.open([]string{tldSections, key}, original, 1, 2, true); ok {
		values := func(o *ojson.Object) []byte { return ojson.Marshal(d.expand(o, nil, 2, 2)) }
		if bytes.Equal(values(was.root), values(root)) {
			return []byte(original)
		}
	}
	return base64.StdEncoding.AppendEncode(nil, toLZF(text))
}

// tldNumber confere um número digitado no lugar de current. Um inteiro continua inteiro
// e na faixa do tipo que parece guardá-lo: int, uint, long ou ulong. Os decimais são
// float.
func tldNumber(current, text string) (string, error) {
	n, err := strconv.ParseInt(current, 10, 64)
	if errors.Is(err, strconv.ErrSyntax) {
		text, err := pgmmvNumber(text, true)
		if err == nil {
			if _, err = strconv.ParseFloat(text, 32); err != nil {
				err = errors.New("número grande demais para o jogo")
			}
		}
		return text, err
	}
	lo, hi := int64(math.MinInt32), uint64(math.MaxInt32)
	switch {
	case err != nil && n > 0:
		lo, hi = 0, math.MaxUint64
	case n > math.MaxUint32 || n < math.MinInt32:
		lo, hi = math.MinInt64, math.MaxInt64
	case n > math.MaxInt32:
		lo, hi = 0, math.MaxUint32
	}
	text = strings.TrimSpace(text)
	signed, errSigned := strconv.ParseInt(text, 10, 64)
	unsigned, errUnsigned := strconv.ParseUint(text, 10, 64)
	if errSigned == nil && signed < 0 && signed >= lo && strconv.FormatInt(signed, 10) == text ||
		errUnsigned == nil && unsigned <= hi && strconv.FormatUint(unsigned, 10) == text {
		return text, nil
	}
	return "", fmt.Errorf("este campo só aceita números inteiros de %d a %d", lo, hi)
}

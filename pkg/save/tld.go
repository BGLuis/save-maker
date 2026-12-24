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
)

// tldDoc é um save do The Long Dark: um JSON em LZF em que cada valor de m_Dict é uma
// seção, o base64 de outro JSON em LZF. Dentro delas, quase todo valor é um texto com
// mais um JSON. Só o texto fica guardado, e a árvore o abre quando ele é visitado: uma
// seção sem edição volta ao arquivo como estava.
type tldDoc struct {
	TreeOnly
	*jsonDoc
	sections map[string]bool // as chaves de m_Dict que a árvore abre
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
}

// openTLD devolve nil se d não for um save do jogo.
func openTLD(d *jsonDoc) *tldDoc {
	names := append([]string{d.box.outer}, d.box.inner...)
	dict := d.root.Object(tldSections)
	if dict == nil || names[len(names)-1] != "lzf" {
		return nil
	}
	t := &tldDoc{jsonDoc: d, sections: map[string]bool{}}
	left := maxTLDSections
	for _, key := range dict.Keys() {
		packed, _ := field(dict, key).(string)
		size := lzfSize(decodeExact(base64.StdEncoding, []byte(packed)))
		if size > 0 && size <= min(left, maxTLDSection) {
			left -= size
			t.sections[key] = true
		}
	}
	if _, ok := t.open([]string{tldSections, "global"}, field(dict, "global"), 1, false); !ok || !t.sections["global"] {
		return nil
	}
	d.engine = engineTLD
	return t
}

// open abre o JSON que v guarda como texto. path é o caminho dele no JSON de fora, e
// level, quantos textos o envolvem. O resultado só pode ser alterado se for fresh.
func (d *tldDoc) open(path []string, v any, level int, fresh bool) (tldText, bool) {
	packed, _ := v.(string)
	section := level == 1 && len(path) == 2 && path[0] == tldSections && d.sections[path[1]]
	if level > maxTLDTexts || packed == "" || !section && packed[0] != '{' {
		return tldText{}, false
	}
	if last := d.last[level]; !fresh && last.packed == packed && last.section == section {
		last.path = path
		return last, true
	}
	t := tldText{path: path, packed: packed, section: section, text: []byte(packed)}
	if section {
		t.text = unlzf(decodeExact(base64.StdEncoding, t.text), maxTLDSection+1)
	}
	// O JToken do Newtonsoft, com que os editores leem o save, aceita NaN e Infinity, e o
	// jogo parece gravá-los.
	root, _ := ojson.ParseNotFinite(t.text)
	t.root, _ = root.(*ojson.Object)
	if t.root != nil && !fresh {
		d.last[level] = t
	}
	return t, t.root != nil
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
		if t, ok := d.open(path[start:i+1], cur, len(texts), fresh); ok {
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
			section := len(texts) == 1 && len(rest) == 1 && rest[0] == tldSections && d.sections[n.Key]
			node, ok := d.listed[n.Value]
			if !ok || !section {
				node = n
				if t, ok := d.open(at, n.Value, len(texts), false); ok {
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
	texts, rest, err := d.enter(path, write)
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
	if err := in.setNode(rest, value, write); err != nil || !write {
		return err
	}
	for i := len(texts) - 1; i > 0; i-- {
		t := texts[i]
		text := ojson.Rewrite(t.text, t.root)
		if bytes.Equal(text, t.text) {
			return nil
		}
		if t.section {
			text = base64.StdEncoding.AppendEncode(nil, toLZF(text))
		}
		out := &jsonDoc{root: texts[i-1].root}
		if err := out.setNode(t.path, string(text), true); err != nil {
			return err
		}
	}
	return nil
}

// tldNumber confere um número digitado no lugar de current. Um inteiro continua inteiro
// e na faixa do tipo que parece guardá-lo: int, uint ou long. Os decimais são float.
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
	lo, hi := int64(math.MinInt32), int64(math.MaxInt32)
	if n > hi && n <= math.MaxUint32 {
		lo, hi = 0, math.MaxUint32
	} else if n < lo || n > hi {
		lo, hi = math.MinInt64, math.MaxInt64
	}
	text = strings.TrimSpace(text)
	n, err = strconv.ParseInt(text, 10, 64)
	if err != nil || n < lo || n > hi || strconv.FormatInt(n, 10) != text {
		return "", fmt.Errorf("este campo só aceita números inteiros de %d a %d", lo, hi)
	}
	return text, nil
}

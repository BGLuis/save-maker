package save

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/BGLuis/save-maker/pkg/ojson"
)

const enginePixelCrushers = "Unity (Pixel Crushers)"

var errRecordKey = errors.New("a chave diz a que componente do jogo o registro pertence e não pode ser editada")

// pixelCrushersDoc é um save do Save System da Pixel Crushers, que o Dialogue System, o
// Quest Machine e o Love/Hate usam. Cada registro de m_list guarda em data o texto de um
// componente do jogo. Quando ele é um objeto ou vetor JSON, a árvore o mostra aberto.
//
// Cada edição num registro vai logo para text: comparado com o texto anterior, data só
// difere em um trecho, e os escapes do resto são copiados.
type pixelCrushersDoc struct {
	*genericDoc
	// keys são os nomes dos registros na árvore, na ordem de m_list. Não mudam enquanto o
	// save está aberto, porque as chaves são só para leitura.
	keys  []string
	index map[string]int
	// opened é o último data lido. Só um fica na memória, porque um JSON aberto ocupa
	// dezenas de vezes o texto dele.
	opened struct {
		text  string
		value any // nil se text não é um objeto ou vetor JSON
	}
}

func isPixelCrushers(root *ojson.Object) bool {
	_, version := field(root, "m_version").(ojson.Number)
	_, scene := field(root, "m_sceneName").(string)
	list, ok := field(root, "m_list").(*ojson.Array)
	if !version || !scene || !ok {
		return false
	}
	for _, item := range list.Items {
		record, _ := item.(*ojson.Object)
		if _, ok := field(record, "key").(string); !ok {
			return false
		}
	}
	return true
}

func openPixelCrushers(d *jsonDoc) *pixelCrushersDoc {
	doc := &pixelCrushersDoc{genericDoc: &genericDoc{d}}
	doc.nameRecords()
	return doc
}

func (d *pixelCrushersDoc) snapshot() ([]byte, error) { return ojson.Rewrite(d.text, d.file), nil }

func (d *pixelCrushersDoc) restore(data []byte) error {
	v, err := parseJSON(data)
	if err != nil {
		return err
	}
	if err := d.bind(v); err != nil {
		return err
	}
	d.text = data
	return nil
}

func (d *pixelCrushersDoc) records() []any { return arrayOf(field(d.root, "m_list")).Items }

// nameRecords numera as chaves repetidas.
func (d *pixelCrushersDoc) nameRecords() {
	records := d.records()
	d.keys, d.index = make([]string, len(records)), make(map[string]int, len(records))
	repeated := map[string]int{}
	for i, item := range records {
		base := field(item.(*ojson.Object), "key").(string)
		key := base
		for _, used := d.index[key]; used; _, used = d.index[key] {
			repeated[base]++
			key = fmt.Sprintf("%s (%d)", base, repeated[base]+1)
		}
		d.keys[i], d.index[key] = key, i
	}
}

// open lê o texto de um componente, ou devolve nil se ele não é um objeto ou vetor JSON.
func (d *pixelCrushersDoc) open(text string) any {
	if d.opened.text != text {
		d.opened.text, d.opened.value = text, nil
		if v, err := ojson.Parse([]byte(text)); err == nil && isContainerNode(v) {
			d.opened.value = v
		}
	}
	return d.opened.value
}

// view devolve um documento em que m_list só tem o registro chamado key, com o nome dele
// na árvore e com data aberto. O registro é uma cópia; os valores compostos, não.
func (d *pixelCrushersDoc) view(key string) (view *jsonDoc, record, shown *ojson.Object) {
	list, root := ojson.NewObject(), ojson.NewObject()
	root.Set("m_list", list)
	if i, ok := d.index[key]; ok {
		record, shown = d.records()[i].(*ojson.Object), ojson.NewObject()
		for _, k := range record.Keys() {
			shown.Set(k, field(record, k))
		}
		if text, ok := field(record, "data").(string); ok {
			if v := d.open(text); v != nil {
				shown.Set("data", v)
			}
		}
		list.Set(key, shown)
	}
	return &jsonDoc{root: root}, record, shown
}

func inRecord(path []string) bool { return len(path) > 1 && path[0] == "m_list" }

func (d *pixelCrushersDoc) Children(path []string) ([]Node, error) {
	if inRecord(path) {
		view, _, _ := d.view(path[1])
		nodes, err := view.Children(path)
		for i := range nodes {
			nodes[i].ReadOnly = len(path) == 2 && nodes[i].Key == "key"
		}
		return nodes, err
	}
	nodes, err := d.jsonDoc.Children(path)
	for i := range nodes {
		switch {
		case len(path) == 0 && nodes[i].Key == "m_list":
			nodes[i].Kind = "object"
		case len(path) == 1 && path[0] == "m_list":
			nodes[i].Key = d.keys[i]
		}
	}
	return nodes, err
}

func (d *pixelCrushersDoc) SetNode(path []string, value string) error {
	return d.setNode(path, value, true)
}

func (d *pixelCrushersDoc) CheckNode(path []string, value string) error {
	return d.setNode(path, value, false)
}

func (d *pixelCrushersDoc) setNode(path []string, value string, write bool) error {
	doc := d.jsonDoc
	var record, shown *ojson.Object
	if inRecord(path) {
		doc, record, shown = d.view(path[1])
	}
	current, err := doc.lookup(path)
	if err != nil {
		return err
	}
	if record != nil && len(path) == 3 && path[2] == "key" {
		return errRecordKey
	}
	if n, ok := current.(ojson.Number); ok {
		switch {
		case len(path) == 1 && path[0] == "m_version", record != nil && len(path) == 3 && path[2] == "sceneIndex":
			value, err = pgmmvNumber(value, false)
		case record != nil:
			value, err = unityNumber(value, isDecimal(string(n)))
		}
		if err != nil {
			return err
		}
	}
	if err := doc.setNode(path, value, write); err != nil || !write || record == nil {
		return err
	}
	edited := field(shown, path[2])
	if text, ok := field(record, path[2]).(string); ok && isContainerNode(edited) {
		edited = string(ojson.Rewrite([]byte(text), edited))
	}
	record.Set(path[2], edited)
	d.opened.text, d.opened.value = "", nil
	d.text = ojson.Rewrite(d.text, d.file)
	return nil
}

// unityNumber confere um número digitado. O JsonUtility escreve os campos decimais sempre
// com ponto, então um número sem ponto é um campo inteiro da classe do jogo. O arquivo não
// diz se ele tem 32 ou 64 bits.
func unityNumber(text string, decimal bool) (string, error) {
	n, err := pgmmvNumber(text, true)
	if err != nil || decimal {
		return n, err
	}
	v, _ := convert(nil, text)
	n = string(v.(ojson.Number))
	if _, err := strconv.ParseInt(n, 10, 64); err != nil {
		if _, err := strconv.ParseUint(n, 10, 64); err != nil {
			return "", errors.New("este campo só aceita números inteiros de até 64 bits")
		}
	}
	return n, nil
}

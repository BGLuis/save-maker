package save

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/visionaire"
)

// Grupos da árvore. Os textos e os decimais têm as mesmas chaves dos valores a que
// pertencem e ficam à parte para que a lista de valores mostre o número de cada um.
const (
	visConditions = "condições"
	visValues     = "valores"
	visTexts      = "textos dos valores"
	visFloats     = "decimais dos valores"
)

// visDoc é um save do Visionaire Studio. Um texto de outro tamanho mudaria o índice
// cifrado do arquivo, por isso só as condições e os inteiros podem ser trocados.
type visDoc struct {
	TreeOnly
	box                container
	file               *visionaire.File
	conditions, values visTable
	texts              int // valores com texto
}

// visTable dá uma chave única a cada registro: no Pillars of the Earth, um mesmo nome
// chega a se repetir 800 vezes.
type visTable struct {
	records []visionaire.Record
	keys    []string
	index   map[string]int
}

func newVisTable(records []visionaire.Record) visTable {
	t := visTable{records, make([]string, len(records)), make(map[string]int, len(records))}
	repeats := map[string]int{}
	for i, r := range records {
		key := r.Name
		for _, used := t.index[key]; used; _, used = t.index[key] {
			repeats[r.Name]++
			key = fmt.Sprintf("%s (%d)", r.Name, repeats[r.Name]+1)
		}
		t.keys[i], t.index[key] = key, i
	}
	return t
}

func openVisionaire(data []byte, box container) (Document, error) {
	d := &visDoc{box: box}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *visDoc) Engine() string            { return "Visionaire Studio" }
func (d *visDoc) Container() string         { return d.box.describe("VIS3") }
func (d *visDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.file.Bytes()), nil }
func (d *visDoc) snapshot() ([]byte, error) { return d.file.Bytes(), nil }

func (d *visDoc) restore(data []byte) error {
	f, err := visionaire.Parse(data)
	if err != nil {
		return err
	}
	d.file, d.conditions, d.values, d.texts = f, newVisTable(f.Conditions), newVisTable(f.Values), 0
	for _, r := range f.Values {
		if f.Text(r) != "" {
			d.texts++
		}
	}
	return nil
}

func (d *visDoc) Children(path []string) ([]Node, error) {
	nodes := []Node{}
	if len(path) == 0 {
		nodes = append(nodes,
			Node{Key: visConditions, Kind: "object", Children: len(d.conditions.keys)},
			Node{Key: visValues, Kind: "object", Children: len(d.values.keys)},
			Node{Key: visTexts, Kind: "object", Children: d.texts})
		if d.file.HasFloat {
			nodes = append(nodes, Node{Key: visFloats, Kind: "object", Children: len(d.values.keys)})
		}
		return nodes, nil
	}
	table, ok := d.group(path[0])
	if !ok || len(path) > 1 {
		return nil, noPath(path)
	}
	for i, r := range table.records {
		n := Node{Key: table.keys[i], Kind: "number"}
		switch path[0] {
		case visConditions:
			n.Kind, n.Value = "bool", strconv.FormatBool(d.file.On(r))
		case visValues:
			n.Value = strconv.Itoa(int(d.file.Number(r)))
		case visTexts:
			n.Kind, n.Value, n.ReadOnly = "string", d.file.Text(r), true
			if n.Value == "" {
				continue
			}
		case visFloats:
			n.Value, n.Type, n.ReadOnly = strconv.FormatFloat(float64(d.file.Float(r)), 'g', -1, 32), "float32", true
			// Sem isto, a janela chamaria 41 de número inteiro.
			if !strings.ContainsAny(n.Value, ".eEnN") {
				n.Value += ".0"
			}
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

func noPath(path []string) error {
	return fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
}

// group devolve os registros de um grupo da árvore.
func (d *visDoc) group(name string) (*visTable, bool) {
	switch name {
	case visConditions:
		return &d.conditions, true
	case visValues, visTexts:
		return &d.values, true
	case visFloats:
		return &d.values, d.file.HasFloat
	}
	return nil, false
}

func (d *visDoc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *visDoc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *visDoc) setNode(path []string, value string, write bool) error {
	if len(path) != 2 {
		return errors.New("só uma condição ou um valor pode ser trocado")
	}
	table, ok := d.group(path[0])
	if !ok {
		return noPath(path)
	}
	i, ok := table.index[path[1]]
	if !ok {
		return noPath(path)
	}
	r := table.records[i]
	switch path[0] {
	case visConditions:
		if value != "true" && value != "false" {
			return errors.New("o valor atual é lógico: use true ou false")
		}
		if write {
			d.file.SetOn(r, value == "true")
		}
	case visValues:
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil {
			return fmt.Errorf("este campo só aceita números inteiros de %d a %d", math.MinInt32, math.MaxInt32)
		}
		if write {
			d.file.SetNumber(r, int32(n))
		}
	default:
		return errors.New("este valor é somente leitura")
	}
	return nil
}

package save

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/sgb"
)

// sgbDoc é um save do Smile Game Builder. O arquivo não guarda nomes: personagens,
// switches e variáveis são numerados pela posição, a partir de 1.
type sgbDoc struct {
	TreeOnly
	box  container
	file *sgb.File
}

func openSGB(data []byte, box container) (Document, error) {
	d := &sgbDoc{box: box}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *sgbDoc) Engine() string            { return "Smile Game Builder" }
func (d *sgbDoc) Container() string         { return d.box.describe("SGS") }
func (d *sgbDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.file.Bytes()), nil }
func (d *sgbDoc) snapshot() ([]byte, error) { return d.file.Bytes(), nil }

func (d *sgbDoc) restore(data []byte) error {
	f, err := sgb.Parse(data)
	if err != nil {
		return err
	}
	d.file = f
	return nil
}

func (d *sgbDoc) Missing() []Section {
	return []Section{Section(gamedb.Items), Section(gamedb.Weapons), Section(gamedb.Armors)}
}

const (
	sgbCharacters = "Personagens"
	sgbMoney      = "Dinheiro"
	sgbSwitches   = "Switches"
	sgbVariables  = "Variáveis"
	sgbGUID       = "GUID"
	sgbLevel      = "Nível"
)

// O nível fica de fora: a experiência, que o acompanha, não foi localizada.
var sgbStats = []struct {
	key, label string
	field      sgb.Field
}{
	{"hp", "HP", sgb.HP}, {"maxhp", "HP máx.", sgb.MaxHP},
	{"mp", "MP", sgb.MP}, {"maxmp", "MP máx.", sgb.MaxMP},
}

// sgbEdit é uma edição já conferida, por aplicar.
type sgbEdit func()

func (e sgbEdit) apply(err error) error {
	if err == nil {
		e()
	}
	return err
}

func sgbNumber(text string, lo int64) (int32, error) {
	n, err := strconv.ParseInt(text, 10, 32)
	if err != nil || n < lo {
		return 0, fmt.Errorf("este campo só aceita números inteiros de %d a %d", lo, math.MaxInt32)
	}
	return int32(n), nil
}

// sgbIndex acha na lista de count valores o de número id.
func sgbIndex(id string, count int) (int, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n < 1 || n > count || strconv.Itoa(n) != id {
		return 0, fmt.Errorf("o id %s não existe no save", id)
	}
	return n - 1, nil
}

func (d *sgbDoc) editMoney(value string) (sgbEdit, error) {
	if _, ok := d.file.Money(); !ok {
		return nil, ErrUnsupported
	}
	n, err := sgbNumber(value, 0)
	return func() { d.file.SetMoney(n) }, err
}

func (d *sgbDoc) editStat(id string, field sgb.Field, value string) (sgbEdit, error) {
	i, err := sgbIndex(id, d.file.Characters())
	if err != nil {
		return nil, err
	}
	n, err := sgbNumber(value, 0)
	return func() { d.file.SetStat(i, field, n) }, err
}

func (d *sgbDoc) editSwitch(id string, on bool) (sgbEdit, error) {
	i, err := sgbIndex(id, d.file.Switches())
	return func() { d.file.SetSwitch(i, on) }, err
}

func (d *sgbDoc) editVariable(id, value string) (sgbEdit, error) {
	i, err := sgbIndex(id, d.file.Variables())
	if err != nil {
		return nil, err
	}
	n, err := sgbNumber(value, math.MinInt32)
	return func() { d.file.SetVariable(i, n) }, err
}

func (d *sgbDoc) Gold() (int, bool) {
	n, ok := d.file.Money()
	return int(n), ok
}

func (d *sgbDoc) SetGold(value int) error {
	edit, err := d.editMoney(strconv.Itoa(value))
	return edit.apply(err)
}

func (d *sgbDoc) Actors() []Actor {
	var out []Actor
	for i := range d.file.Characters() {
		id := strconv.Itoa(i + 1)
		a := Actor{ID: id, Name: "Personagem " + id, InParty: true}
		for _, s := range sgbStats {
			a.Stats = append(a.Stats, Stat{Key: s.key, Label: s.label, Value: int(d.file.Stat(i, s.field))})
		}
		out = append(out, a)
	}
	return out
}

func (d *sgbDoc) SetActor(id, key string, value int) error {
	for _, s := range sgbStats {
		if s.key == key {
			edit, err := d.editStat(id, s.field, strconv.Itoa(value))
			return edit.apply(err)
		}
	}
	return ErrUnsupported
}

func (d *sgbDoc) Switches() []Switch {
	out := make([]Switch, d.file.Switches())
	for i := range out {
		out[i] = Switch{ID: i + 1, Name: noNames.SwitchName(i + 1), Value: d.file.Switch(i)}
	}
	return out
}

func (d *sgbDoc) SetSwitch(id int, on bool) error {
	edit, err := d.editSwitch(strconv.Itoa(id), on)
	return edit.apply(err)
}

func (d *sgbDoc) Variables() []Variable {
	out := make([]Variable, d.file.Variables())
	for i := range out {
		out[i] = Variable{ID: i + 1, Name: noNames.VariableName(i + 1), Value: sgbText(d.file.Variable(i))}
	}
	return out
}

func (d *sgbDoc) SetVariable(id int, value string) error {
	edit, err := d.editVariable(strconv.Itoa(id), value)
	return edit.apply(err)
}

// noNames dá os nomes genéricos: um banco achado perto do save seria de outro motor.
var noNames = &gamedb.DB{}

func sgbText(n int32) string { return strconv.Itoa(int(n)) }

func (d *sgbDoc) Children(path []string) ([]Node, error) {
	list := func(count int, node func(i int) Node) []Node {
		nodes := make([]Node, count)
		for i := range nodes {
			nodes[i] = node(i)
			nodes[i].Key = strconv.Itoa(i + 1)
		}
		return nodes
	}
	switch {
	case len(path) == 0:
		nodes := []Node{{Key: sgbCharacters, Kind: "object", Children: d.file.Characters()}}
		if money, ok := d.file.Money(); ok {
			nodes = append(nodes, Node{Key: sgbMoney, Kind: "number", Value: sgbText(money)})
		}
		return append(nodes,
			Node{Key: sgbSwitches, Kind: "object", Children: d.file.Switches()},
			Node{Key: sgbVariables, Kind: "object", Children: d.file.Variables()}), nil
	case slices.Equal(path, []string{sgbCharacters}):
		return list(d.file.Characters(), func(int) Node { return Node{Kind: "object", Children: 2 + len(sgbStats)} }), nil
	case slices.Equal(path, []string{sgbSwitches}):
		return list(d.file.Switches(), func(i int) Node {
			return Node{Kind: "bool", Value: strconv.FormatBool(d.file.Switch(i))}
		}), nil
	case slices.Equal(path, []string{sgbVariables}):
		return list(d.file.Variables(), func(i int) Node {
			return Node{Kind: "number", Value: sgbText(d.file.Variable(i))}
		}), nil
	case len(path) == 2 && path[0] == sgbCharacters:
		i, err := sgbIndex(path[1], d.file.Characters())
		if err != nil {
			return nil, err
		}
		nodes := []Node{
			{Key: sgbGUID, Kind: "string", Value: d.file.GUID(i), ReadOnly: true},
			{Key: sgbLevel, Kind: "number", Value: sgbText(d.file.Stat(i, sgb.Level)), ReadOnly: true},
		}
		for _, s := range sgbStats {
			nodes = append(nodes, Node{Key: s.label, Kind: "number", Value: sgbText(d.file.Stat(i, s.field))})
		}
		return nodes, nil
	}
	return nil, sgbNoPath(path)
}

func sgbNoPath(path []string) error {
	return fmt.Errorf("caminho %q não existe ou não guarda outros valores", strings.Join(path, "."))
}

func (d *sgbDoc) SetNode(path []string, value string) error {
	edit, err := d.editNode(path, value)
	return edit.apply(err)
}

func (d *sgbDoc) CheckNode(path []string, value string) error {
	_, err := d.editNode(path, value)
	return err
}

func (d *sgbDoc) editNode(path []string, value string) (sgbEdit, error) {
	switch {
	case len(path) == 1 && path[0] == sgbMoney:
		return d.editMoney(value)
	case len(path) == 2 && path[0] == sgbSwitches:
		on, err := strconv.ParseBool(value)
		if err != nil {
			return nil, errors.New("o valor atual é lógico: use true ou false")
		}
		return d.editSwitch(path[1], on)
	case len(path) == 2 && path[0] == sgbVariables:
		return d.editVariable(path[1], value)
	case len(path) == 3 && path[0] == sgbCharacters:
		for _, s := range sgbStats {
			if s.label == path[2] {
				return d.editStat(path[1], s.field, value)
			}
		}
	}
	return nil, errors.New("este valor não pode ser editado")
}

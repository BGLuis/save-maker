package save

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

const enginePGMMV = "Pixel Game Maker MV"

var (
	errNotFinite      = errors.New("o JSON guarda NaN ou Infinity, que este programa ainda não lê; no Pixel Game Maker MV, é uma variável que o jogo dividiu por zero")
	errReadOnlyItem   = errors.New("este valor é calculado pelo jogo e não pode ser editado")
	errPGMMVEncrypted = errors.New("o save foi cifrado pelo jogo e não pode ser aberto")
)

// pgmmvDoc é um save do Pixel Game Maker MV. Os switches e as variáveis do projeto
// são listas de {"id", "value", "readOnly"}, em qualquer ordem. O jogo recalcula os
// que têm readOnly.
type pgmmvDoc struct{ *genericDoc }

func isPGMMV(root *ojson.Object) bool {
	play := root.Object("playData")
	_, switches := field(play, "switchList").(*ojson.Array)
	_, variables := field(play, "variableList").(*ojson.Array)
	return switches && variables
}

func (d *pgmmvDoc) Missing() []Section {
	return []Section{Section(gamedb.Items), Section(gamedb.Weapons), Section(gamedb.Armors), SectionParty}
}

func (d *pgmmvDoc) each(list string, f func(id int, item *ojson.Object, readOnly bool)) {
	for _, v := range arrayOf(field(d.root.Object("playData"), list)).Items {
		item, _ := v.(*ojson.Object)
		if id, ok := ojson.AsInt(field(item, "id")); ok {
			f(id, item, field(item, "readOnly") == true)
		}
	}
}

func (d *pgmmvDoc) editable(list string, id int) (item *ojson.Object, err error) {
	err = fmt.Errorf("o id %d não existe no save", id)
	d.each(list, func(found int, o *ojson.Object, readOnly bool) {
		switch {
		case found != id || item != nil:
		case readOnly:
			err = errReadOnlyItem
		default:
			item, err = o, nil
		}
	})
	return item, err
}

// Switches deixa de fora os que o jogo recalcula, que a interface não sabe mostrar só
// para leitura.
func (d *pgmmvDoc) Switches() []Switch {
	var out []Switch
	d.each("switchList", func(id int, item *ojson.Object, readOnly bool) {
		if !readOnly {
			out = append(out, Switch{ID: id, Name: d.db.SwitchName(id), Value: field(item, "value") == true})
		}
	})
	slices.SortStableFunc(out, func(a, b Switch) int { return a.ID - b.ID })
	return out
}

func (d *pgmmvDoc) SetSwitch(id int, on bool) error {
	item, err := d.editable("switchList", id)
	if err == nil {
		item.Set("value", on)
	}
	return err
}

func (d *pgmmvDoc) Variables() []Variable {
	var out []Variable
	d.each("variableList", func(id int, item *ojson.Object, readOnly bool) {
		v := variableOf(id, d.db.VariableName(id), field(item, "value"))
		if v.Value = strings.TrimSuffix(v.Value, ".0"); v.Value == "-0" {
			v.Value = "0"
		}
		v.Fixed = v.Fixed || readOnly
		out = append(out, v)
	})
	slices.SortStableFunc(out, func(a, b Variable) int { return a.ID - b.ID })
	return out
}

func (d *pgmmvDoc) SetVariable(id int, value string) error {
	item, err := d.editable("variableList", id)
	if err != nil {
		return err
	}
	n, err := pgmmvNumber(value, true)
	if err != nil {
		return err
	}
	item.Set("value", ojson.Number(n))
	return nil
}

func isDecimal(number string) bool { return strings.ContainsAny(number, ".eE") }

// pgmmvNumber confere um número digitado. O leitor do jogo recusa o arquivo inteiro se
// um decimal não couber em 64 bits, e lê os inteiros, como sceneId, com uma função que
// só aceita inteiros de 32 bits.
func pgmmvNumber(text string, decimal bool) (string, error) {
	v, _ := convert(nil, text)
	number, ok := v.(ojson.Number)
	if !ok {
		return "", fmt.Errorf("%q não é um número", text)
	}
	n := string(number)
	if !decimal {
		if _, err := strconv.ParseInt(n, 10, 32); err != nil {
			return "", fmt.Errorf("este campo só aceita números inteiros de %d a %d", math.MinInt32, math.MaxInt32)
		}
		return n, nil
	}
	f, err := strconv.ParseFloat(n, 64)
	if err != nil {
		return "", errors.New("número grande demais para o jogo")
	}
	// Ele também recusa zeros como 0e999 e textos de centenas de dígitos com expoente. Os
	// números que ele escreve têm menos de 30 caracteres e ficam como estão.
	short, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	if f == 0 || len(n) > 30 {
		n = string(short)
	}
	if !isDecimal(n) {
		n += ".0"
	}
	return n, nil
}

func (d *pgmmvDoc) Children(path []string) ([]Node, error) {
	nodes, err := d.jsonDoc.Children(path)
	if err == nil && d.readOnlyItem(path) {
		for i := range nodes {
			nodes[i].ReadOnly = true
		}
	}
	return nodes, err
}

func (d *pgmmvDoc) readOnlyItem(path []string) bool {
	v, _ := d.lookup(path)
	item, _ := v.(*ojson.Object)
	return field(item, "readOnly") == true
}

func (d *pgmmvDoc) SetNode(path []string, value string) error { return d.setNode(path, value, true) }

func (d *pgmmvDoc) CheckNode(path []string, value string) error { return d.setNode(path, value, false) }

func (d *pgmmvDoc) setNode(path []string, value string, write bool) error {
	current, err := d.lookup(path)
	if err != nil {
		return err
	}
	if len(path) > 0 && d.readOnlyItem(path[:len(path)-1]) {
		return errReadOnlyItem
	}
	if n, ok := current.(ojson.Number); ok {
		if value, err = pgmmvNumber(value, isDecimal(string(n))); err != nil {
			return err
		}
	}
	return d.jsonDoc.setNode(path, value, write)
}

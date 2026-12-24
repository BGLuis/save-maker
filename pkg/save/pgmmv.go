package save

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

const enginePGMMV = "Pixel Game Maker MV"

var (
	errNotFinite      = errors.New("o JSON guarda NaN ou Infinity, que este programa ainda não lê; no Pixel Game Maker MV, é uma variável que o jogo dividiu por zero")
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
			err = fmt.Errorf("o id %d é calculado pelo jogo e não pode ser editado", id)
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
		v.Value = strings.TrimSuffix(v.Value, ".0")
		v.Fixed = v.Fixed || readOnly
		out = append(out, v)
	})
	return out
}

func (d *pgmmvDoc) SetVariable(id int, value string) error {
	item, err := d.editable("variableList", id)
	if err != nil {
		return err
	}
	v, _ := convert(nil, value)
	n, ok := v.(ojson.Number)
	if !ok {
		return fmt.Errorf("%q não é um número", value)
	}
	item.Set("value", ojson.Number(asDecimal(string(n))))
	return nil
}

func isDecimal(number string) bool { return strings.ContainsAny(number, ".eE") }

func asDecimal(number string) string {
	if isDecimal(number) {
		return number
	}
	return number + ".0"
}

func (d *pgmmvDoc) SetNode(path []string, value string) error {
	value, err := d.sameKind(path, value)
	if err != nil {
		return err
	}
	return d.jsonDoc.SetNode(path, value)
}

func (d *pgmmvDoc) CheckNode(path []string, value string) error {
	value, err := d.sameKind(path, value)
	if err != nil {
		return err
	}
	return d.jsonDoc.CheckNode(path, value)
}

// sameKind mantém inteiro o que é inteiro: o jogo lê campos como sceneId com uma
// função que não aceita decimais.
func (d *pgmmvDoc) sameKind(path []string, value string) (string, error) {
	current, err := d.lookup(path)
	if err != nil {
		return "", err
	}
	n, ok := current.(ojson.Number)
	if !ok {
		return value, nil
	}
	value = strings.TrimSpace(value)
	switch {
	case isDecimal(string(n)):
		return asDecimal(value), nil
	case isDecimal(value):
		return "", errors.New("este campo só aceita números inteiros")
	}
	return value, nil
}

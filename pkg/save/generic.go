package save

import (
	"fmt"
	"strconv"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// genericDoc é um save JSON sem a estrutura do RPG Maker. Os dados são achados
// pelos nomes de chave mais comuns.
type genericDoc struct{ *jsonDoc }

var goldKeys = []string{"_gold", "gold", "money", "credits", "coins"}

func (d *genericDoc) Missing() []Section {
	var out []Section
	for _, kind := range gamedb.Kinds {
		if d.root.Object(d.bagKey(kind)) == nil {
			out = append(out, Section(kind))
		}
	}
	for _, s := range []struct {
		key     string
		section Section
	}{{"actors", SectionParty}, {"switches", SectionSwitches}, {"variables", SectionVariables}} {
		switch field(d.root, s.key).(type) {
		case *ojson.Array, *ojson.Object:
		default:
			out = append(out, s.section)
		}
	}
	return out
}

func (d *genericDoc) goldNode() (*ojson.Object, string) {
	for _, o := range []*ojson.Object{d.root, d.root.Object("party")} {
		for _, k := range goldKeys {
			if _, ok := ojson.AsInt(field(o, k)); ok {
				return o, k
			}
		}
	}
	return nil, ""
}

func (d *genericDoc) Gold() (int, bool) {
	o, k := d.goldNode()
	return ojson.AsInt(field(o, k))
}

func (d *genericDoc) SetGold(value int) error {
	o, k := d.goldNode()
	if o == nil {
		return ErrUnsupported
	}
	o.Set(k, ojson.Int(max(0, value)))
	return nil
}

func (d *genericDoc) Progress() (string, int) { return "", 0 }

var genericStats = []struct{ key, label string }{
	{"level", "Nível"}, {"exp", "Experiência"}, {"hp", "HP"}, {"max_hp", "HP máx."},
	{"mp", "MP"}, {"max_mp", "MP máx."}, {"tp", "TP"}, {"atk", "Ataque"}, {"def", "Defesa"},
	{"mat", "Ataque mágico"}, {"mdf", "Defesa mágica"}, {"agi", "Agilidade"}, {"luk", "Sorte"},
}

func present(o *ojson.Object, key string) string {
	for _, k := range []string{key, "_" + key} {
		if _, ok := ojson.AsInt(field(o, k)); ok {
			return k
		}
	}
	return ""
}

func (d *genericDoc) eachActor(f func(id string, o *ojson.Object) bool) {
	visit := func(key string, v any) bool {
		o, ok := v.(*ojson.Object)
		if !ok {
			return true
		}
		for _, k := range []string{"id", "_actorId"} {
			if id, ok := ojson.AsInt(field(o, k)); ok {
				return f(strconv.Itoa(id), o)
			}
		}
		return f(key, o)
	}
	switch t := field(d.root, "actors").(type) {
	case *ojson.Array:
		for i, v := range t.Items {
			if !visit(strconv.Itoa(i), v) {
				return
			}
		}
	case *ojson.Object:
		for _, k := range t.Keys() {
			if !visit(k, field(t, k)) {
				return
			}
		}
	}
}

func (d *genericDoc) Actors() []Actor {
	var out []Actor
	d.eachActor(func(id string, o *ojson.Object) bool {
		a := Actor{ID: id, Name: "Personagem #" + id}
		for _, k := range []string{"name", "_name"} {
			if n, ok := field(o, k).(string); ok && n != "" {
				a.Name = n
			}
		}
		for _, s := range genericStats {
			if k := present(o, s.key); k != "" {
				a.Stats = append(a.Stats, Stat{Key: s.key, Label: s.label, Value: intField(o, k)})
			}
		}
		out = append(out, a)
		return true
	})
	return out
}

func (d *genericDoc) SetActor(id, key string, value int) error {
	err := fmt.Errorf("personagem %s não existe no save", id)
	d.eachActor(func(found string, o *ojson.Object) bool {
		if found != id {
			return true
		}
		k := present(o, key)
		if k == "" {
			err = ErrUnsupported
		} else {
			o.Set(k, ojson.Int(value))
			err = nil
		}
		return false
	})
	return err
}

func (d *genericDoc) bagKey(kind gamedb.Kind) string {
	if d.root.Object("_"+string(kind)) != nil {
		return "_" + string(kind)
	}
	return string(kind)
}

func (d *genericDoc) Items(kind gamedb.Kind) []Item {
	return jsonItems(d.root.Object(d.bagKey(kind)), kind, d.db)
}

func (d *genericDoc) SetItem(kind gamedb.Kind, id string, quantity int) error {
	key := d.bagKey(kind)
	if d.root.Object(key) == nil {
		return ErrUnsupported
	}
	setJSONItem(d.root, key, id, quantity)
	return nil
}

func eachIndexed(v any, f func(id int, v any)) {
	switch t := v.(type) {
	case *ojson.Array:
		for i, item := range t.Items {
			if i > 0 {
				f(i, item)
			}
		}
	case *ojson.Object:
		for _, k := range t.Keys() {
			if id, err := strconv.Atoi(k); err == nil {
				f(id, field(t, k))
			}
		}
	}
}

func (d *genericDoc) setIndexed(key string, id int, next func(current any) (any, error)) error {
	if err := checkID(id); err != nil {
		return err
	}
	var current any
	eachIndexed(field(d.root, key), func(i int, v any) {
		if i == id {
			current = v
		}
	})
	v, err := next(current)
	if err != nil {
		return err
	}
	switch t := field(d.root, key).(type) {
	case *ojson.Array:
		grow(t, id+1, nil)
		t.Items[id] = v
	case *ojson.Object:
		t.Set(strconv.Itoa(id), v)
	default:
		return ErrUnsupported
	}
	return nil
}

func (d *genericDoc) Switches() []Switch {
	var out []Switch
	eachIndexed(field(d.root, "switches"), func(id int, v any) {
		on, _ := v.(bool)
		out = append(out, Switch{ID: id, Name: d.db.SwitchName(id), Value: on})
	})
	return out
}

func (d *genericDoc) SetSwitch(id int, on bool) error {
	return d.setIndexed("switches", id, func(any) (any, error) { return on, nil })
}

func (d *genericDoc) Variables() []Variable {
	var out []Variable
	eachIndexed(field(d.root, "variables"), func(id int, v any) {
		out = append(out, variableOf(id, d.db.VariableName(id), v))
	})
	return out
}

func (d *genericDoc) SetVariable(id int, value string) error {
	return d.setIndexed("variables", id, func(current any) (any, error) { return convert(current, value) })
}

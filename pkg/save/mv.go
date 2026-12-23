package save

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// mvDoc é um save do RPG Maker MV ou MZ.
type mvDoc struct{ *jsonDoc }

func (d *mvDoc) Missing() []Section { return nil }

func (d *mvDoc) party() *ojson.Object { return d.root.Object("party") }

func (d *mvDoc) Gold() (int, bool) { return ojson.AsInt(field(d.party(), "_gold")) }

func (d *mvDoc) SetGold(value int) error {
	d.party().Set("_gold", ojson.Int(max(0, value)))
	return nil
}

func (d *mvDoc) Progress() (string, int) {
	frames := intField(d.root.Object("system"), "_framesOnSave")
	return clock(frames / 60), intField(d.party(), "_steps")
}

// paramStats são os bônus de _paramPlus, na ordem do motor.
var paramStats = []struct{ key, label string }{
	{"mhp_plus", "Bônus HP máx."}, {"mmp_plus", "Bônus MP máx."},
	{"atk_plus", "Bônus ataque"}, {"def_plus", "Bônus defesa"},
	{"mat_plus", "Bônus ataque mágico"}, {"mdf_plus", "Bônus defesa mágica"},
	{"agi_plus", "Bônus agilidade"}, {"luk_plus", "Bônus sorte"},
}

// classBase devolve o valor da classe no nível, ou nil se o banco não o conhece.
func classBase(db *gamedb.DB, class, level, param int) *int {
	// A curva do editor vai até o nível 99, e a classe conhecida sempre dá HP.
	if level < 1 || level > 99 || db.ClassParam(class, 0, level) == 0 {
		return nil
	}
	v := db.ClassParam(class, param, level)
	return &v
}

// maxStats calcula o HP e o MP máximos. O motor não os grava: soma a curva da
// classe, o bônus e o equipamento.
func maxStats(db *gamedb.DB, class, level int, plus func(i int) int) []Stat {
	base := db.ClassParam(class, 0, level)
	if base == 0 {
		return nil
	}
	return []Stat{
		{Key: "mhp", Label: "HP máx. (sem equipamento)", Value: base + plus(0), ReadOnly: true},
		{Key: "mmp", Label: "MP máx. (sem equipamento)", Value: db.ClassParam(class, 1, level) + plus(1), ReadOnly: true},
	}
}

func (d *mvDoc) actorNodes() []*ojson.Object {
	var out []*ojson.Object
	if a := arrayOf(field(d.root.Object("actors"), "_data")); a != nil {
		for _, v := range a.Items {
			if o, ok := v.(*ojson.Object); ok {
				if _, ok := o.Get("_actorId"); ok {
					out = append(out, o)
				}
			}
		}
	}
	return out
}

func (d *mvDoc) Actors() []Actor {
	var members []int
	if a := arrayOf(field(d.party(), "_actors")); a != nil {
		for _, v := range a.Items {
			n, _ := ojson.AsInt(v)
			members = append(members, n)
		}
	}
	var out []Actor
	for _, o := range d.actorNodes() {
		id, class, level := intField(o, "_actorId"), intField(o, "_classId"), intField(o, "_level")
		name, _ := field(o, "_name").(string)
		if name == "" {
			name = d.db.ActorName(id)
		}
		plus := make([]int, 8)
		if a := arrayOf(field(o, "_paramPlus")); a != nil {
			for i := range min(8, len(a.Items)) {
				plus[i], _ = ojson.AsInt(a.Items[i])
			}
		}
		stats := []Stat{
			{Key: "level", Label: "Nível", Value: level},
			{Key: "exp", Label: "Experiência", Value: intField(o.Object("_exp"), strconv.Itoa(class))},
			{Key: "hp", Label: "HP", Value: intField(o, "_hp")},
			{Key: "mp", Label: "MP", Value: intField(o, "_mp")},
			{Key: "tp", Label: "TP", Value: intField(o, "_tp")},
		}
		stats = append(stats, maxStats(d.db, class, level, func(i int) int { return plus[i] })...)
		for i, p := range paramStats {
			stats = append(stats, Stat{Key: p.key, Label: p.label, Value: plus[i], Base: classBase(d.db, class, level, i)})
		}
		out = append(out, Actor{ID: strconv.Itoa(id), Name: name, InParty: slices.Contains(members, id), Stats: stats})
	}
	return out
}

func (d *mvDoc) SetActor(id, key string, value int) error {
	i := slices.IndexFunc(d.actorNodes(), func(o *ojson.Object) bool { return strconv.Itoa(intField(o, "_actorId")) == id })
	if i < 0 {
		return fmt.Errorf("personagem %s não existe no save", id)
	}
	o := d.actorNodes()[i]
	class := intField(o, "_classId")
	setExp := func(exp int) {
		node := o.Object("_exp")
		if node == nil {
			node = ojson.NewObject()
			o.Set("_exp", node)
		}
		node.Set(strconv.Itoa(class), ojson.Int(max(0, exp)))
	}
	switch key {
	case "level":
		value = min(max(1, value), 999)
		o.Set("_level", ojson.Int(value))
		// Sem a experiência correspondente o motor devolve o nível antigo na
		// próxima vez que o personagem ganha experiência.
		setExp(d.db.ExpForLevel(class, value))
		return nil
	case "exp":
		setExp(value)
		return nil
	case "hp", "mp", "tp":
		o.Set("_"+key, ojson.Int(max(0, value)))
		return nil
	}
	for i, p := range paramStats {
		if p.key == key {
			a := arrayOf(field(o, "_paramPlus"))
			if a == nil {
				a = &ojson.Array{}
				o.Set("_paramPlus", a)
			}
			grow(a, 8, ojson.Int(0))
			a.Items[i] = ojson.Int(value)
			return nil
		}
	}
	return ErrUnsupported
}

func (d *mvDoc) Items(kind gamedb.Kind) []Item {
	return jsonItems(d.party().Object("_"+string(kind)), kind, d.db)
}

func jsonItems(bag *ojson.Object, kind gamedb.Kind, db *gamedb.DB) []Item {
	var out []Item
	if bag == nil {
		return nil
	}
	for _, id := range bag.Keys() {
		if qty, ok := ojson.AsInt(field(bag, id)); ok && !strings.HasPrefix(id, "@") {
			out = append(out, Item{ID: id, Name: itemName(db, kind, id), Quantity: qty})
		}
	}
	return sortItems(out)
}

func setJSONItem(owner *ojson.Object, key, id string, quantity int) {
	bag := owner.Object(key)
	if bag == nil {
		bag = ojson.NewObject()
		owner.Set(key, bag)
	}
	if quantity <= 0 {
		bag.Delete(id)
	} else {
		bag.Set(id, ojson.Int(quantity))
	}
}

func (d *mvDoc) SetItem(kind gamedb.Kind, id string, quantity int) error {
	if n, err := strconv.Atoi(id); err != nil || checkID(n) != nil {
		return fmt.Errorf("id %q inválido", id)
	}
	setJSONItem(d.party(), "_"+string(kind), id, quantity)
	return nil
}

func (d *mvDoc) list(name string) *ojson.Array {
	return arrayOf(field(d.root.Object(name), "_data"))
}

func (d *mvDoc) setList(name string, id int, fill any, convert func(current any) (any, error)) error {
	if err := checkID(id); err != nil {
		return err
	}
	a := d.list(name)
	if a == nil {
		return ErrUnsupported
	}
	var current any
	if id < len(a.Items) {
		current = a.Items[id]
	}
	v, err := convert(current)
	if err != nil {
		return err
	}
	grow(a, id+1, fill)
	a.Items[id] = v
	return nil
}

func (d *mvDoc) Switches() []Switch {
	var out []Switch
	if a := d.list("switches"); a != nil {
		for i, v := range a.Items {
			if i > 0 {
				on, _ := v.(bool)
				out = append(out, Switch{ID: i, Name: d.db.SwitchName(i), Value: on})
			}
		}
	}
	return out
}

func (d *mvDoc) SetSwitch(id int, on bool) error {
	return d.setList("switches", id, nil, func(any) (any, error) { return on, nil })
}

func (d *mvDoc) Variables() []Variable {
	var out []Variable
	if a := d.list("variables"); a != nil {
		for i, v := range a.Items {
			if i > 0 {
				out = append(out, variableOf(i, d.db.VariableName(i), v))
			}
		}
	}
	return out
}

func (d *mvDoc) SetVariable(id int, value string) error {
	return d.setList("variables", id, nil, func(current any) (any, error) { return convert(current, value) })
}

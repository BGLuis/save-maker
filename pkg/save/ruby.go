package save

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/marshal"
)

// rubyDoc é um save do RPG Maker XP, VX ou VX Ace.
type rubyDoc struct {
	db     *gamedb.DB
	box    container
	engine string
	docs   []any

	party, actors, switches, variables, system *marshal.Object
}

const (
	engineXP  = "RPG Maker XP"
	engineVX  = "RPG Maker VX"
	engineAce = "RPG Maker VX Ace"
)

func openRuby(data []byte, box container, engine string, db *gamedb.DB) (Document, error) {
	d := &rubyDoc{db: db, box: box, engine: engine}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	if d.party == nil {
		return nil, errors.New("o arquivo é Ruby Marshal, mas não tem os dados de grupo (Game_Party) de um save")
	}
	return d, nil
}

func (d *rubyDoc) Engine() string            { return d.engine }
func (d *rubyDoc) Container() string         { return d.box.describe("Ruby Marshal 4.8") }
func (d *rubyDoc) Missing() []Section        { return nil }
func (d *rubyDoc) snapshot() ([]byte, error) { return marshal.WriteAll(d.docs) }

func (d *rubyDoc) Bytes() ([]byte, error) {
	raw, err := d.snapshot()
	if err != nil {
		return nil, err
	}
	return d.box.wrap(raw), nil
}

func (d *rubyDoc) restore(data []byte) error {
	docs, err := marshal.ReadAll(data)
	if err != nil {
		return err
	}
	d.docs = docs
	d.party, d.actors, d.switches, d.variables, d.system = nil, nil, nil, nil, nil
	// XP e VX gravam cada objeto em um documento; o VX Ace, todos em um hash.
	for _, doc := range docs {
		switch t := doc.(type) {
		case *marshal.Hash:
			for _, p := range t.Pairs {
				d.assign(p.Value)
			}
		case *marshal.Array:
			for _, v := range t.Items {
				d.assign(v)
			}
		default:
			d.assign(doc)
		}
	}
	return nil
}

func (d *rubyDoc) assign(v any) {
	o, ok := v.(*marshal.Object)
	if !ok {
		return
	}
	for name, slot := range map[string]**marshal.Object{
		"Game_Party": &d.party, "Game_Actors": &d.actors, "Game_Switches": &d.switches,
		"Game_Variables": &d.variables, "Game_System": &d.system,
	} {
		if string(o.Class) == name && *slot == nil {
			*slot = o
		}
	}
}

func rubyInt(o *marshal.Object, key string) (int, bool) {
	v, _ := o.Get(key)
	return marshal.AsInt(v)
}

func (d *rubyDoc) Gold() (int, bool) { return rubyInt(d.party, "gold") }

func (d *rubyDoc) SetGold(value int) error {
	d.party.Set("gold", int64(max(0, value)))
	return nil
}

func (d *rubyDoc) Progress() (string, int) {
	steps, _ := rubyInt(d.party, "steps")
	if frames, ok := rubyInt(d.system, "frames_on_save"); ok {
		return clock(frames / 60), steps
	}
	fps := 60
	if d.engine == engineXP {
		fps = 40
	}
	for _, doc := range d.docs {
		if frames, ok := doc.(int64); ok {
			return clock(int(frames) / fps), steps
		}
	}
	return "", steps
}

// Atributos por nome de variável de instância. Só aparecem os que o save tem:
// cada versão do motor usa um conjunto, e gravar um inexistente não teria efeito.
var rubyStats = []struct{ key, label, ivar string }{
	{"hp", "HP", "hp"},
	{"mp", "MP", "mp"},
	{"sp", "SP", "sp"},
	{"tp", "TP", "tp"},
	{"maxhp", "HP máx.", "maxhp"},
	{"maxmp", "MP máx.", "maxmp"},
	{"maxhp_plus", "Bônus HP máx.", "maxhp_plus"},
	{"maxmp_plus", "Bônus MP máx.", "maxmp_plus"},
	{"maxsp_plus", "Bônus SP máx.", "maxsp_plus"},
	{"atk_plus", "Bônus ataque", "atk_plus"},
	{"def_plus", "Bônus defesa", "def_plus"},
	{"spi_plus", "Bônus espírito", "spi_plus"},
	{"str_plus", "Bônus força", "str_plus"},
	{"dex_plus", "Bônus destreza", "dex_plus"},
	{"agi_plus", "Bônus agilidade", "agi_plus"},
	{"int_plus", "Bônus inteligência", "int_plus"},
	{"atk", "Ataque", "atk"},
	{"def", "Defesa", "def"},
}

func (d *rubyDoc) actorObjects() []*marshal.Object {
	v, _ := d.actors.Get("data")
	list, _ := v.(*marshal.Array)
	if list == nil {
		return nil
	}
	var out []*marshal.Object
	for _, item := range list.Items {
		if o, ok := item.(*marshal.Object); ok {
			if _, ok := rubyInt(o, "actor_id"); ok {
				out = append(out, o)
			}
		}
	}
	return out
}

func rubyExp(o *marshal.Object) (int, bool) {
	v, _ := o.Get("exp")
	if h, ok := v.(*marshal.Hash); ok {
		class, _ := rubyInt(o, "class_id")
		v, _ = h.Get(int64(class))
	}
	return marshal.AsInt(v)
}

func paramPlus(o *marshal.Object) *marshal.Array {
	v, _ := o.Get("param_plus")
	a, _ := v.(*marshal.Array)
	if a == nil || len(a.Items) < len(paramStats) {
		return nil
	}
	return a
}

func (d *rubyDoc) Actors() []Actor {
	members := map[int]bool{}
	if v, ok := d.party.Get("actors"); ok {
		if a, ok := v.(*marshal.Array); ok {
			for _, m := range a.Items {
				// O XP guarda os próprios Game_Actor no grupo; VX e Ace, os ids.
				if o, ok := m.(*marshal.Object); ok {
					id, _ := rubyInt(o, "actor_id")
					members[id] = true
				} else if id, ok := marshal.AsInt(m); ok {
					members[id] = true
				}
			}
		}
	}
	var out []Actor
	for _, o := range d.actorObjects() {
		id, _ := rubyInt(o, "actor_id")
		name := d.db.ActorName(id)
		if v, ok := o.Get("name"); ok {
			if s, ok := v.(*marshal.String); ok && len(s.Bytes) > 0 {
				name = strings.ToValidUTF8(string(s.Bytes), "\uFFFD")
			}
		}
		a := Actor{ID: strconv.Itoa(id), Name: name, InParty: members[id]}
		if v, ok := rubyInt(o, "level"); ok {
			a.Stats = append(a.Stats, Stat{Key: "level", Label: "Nível", Value: v})
		}
		if v, ok := rubyExp(o); ok {
			a.Stats = append(a.Stats, Stat{Key: "exp", Label: "Experiência", Value: v})
		}
		for _, s := range rubyStats {
			if v, ok := rubyInt(o, s.ivar); ok {
				a.Stats = append(a.Stats, Stat{Key: s.key, Label: s.label, Value: v})
			}
		}
		if plus := paramPlus(o); plus != nil {
			class, _ := rubyInt(o, "class_id")
			level, _ := rubyInt(o, "level")
			a.Stats = append(a.Stats, maxStats(d.db, class, level, func(i int) int {
				v, _ := marshal.AsInt(plus.Items[i])
				return v
			})...)
			for i, p := range paramStats {
				v, _ := marshal.AsInt(plus.Items[i])
				a.Stats = append(a.Stats, Stat{Key: p.key, Label: p.label, Value: v, Base: classBase(d.db, class, level, i)})
			}
		}
		out = append(out, a)
	}
	return out
}

func (d *rubyDoc) SetActor(id, key string, value int) error {
	for _, o := range d.actorObjects() {
		if n, _ := rubyInt(o, "actor_id"); strconv.Itoa(n) != id {
			continue
		}
		switch key {
		case "level":
			value = min(max(1, value), 999)
			o.Set("level", int64(value))
			d.setLevelExp(o, value)
			return nil
		case "exp":
			setRubyExp(o, max(0, value))
			return nil
		}
		for _, s := range rubyStats {
			if _, ok := rubyInt(o, s.ivar); ok && s.key == key {
				o.Set(s.ivar, int64(value))
				return nil
			}
		}
		if plus := paramPlus(o); plus != nil {
			for i, p := range paramStats {
				if p.key == key {
					plus.Items[i] = int64(value)
					return nil
				}
			}
		}
		return ErrUnsupported
	}
	return fmt.Errorf("personagem %s não existe no save", id)
}

func setRubyExp(o *marshal.Object, exp int) {
	v, ok := o.Get("exp")
	if h, isHash := v.(*marshal.Hash); isHash {
		class, _ := rubyInt(o, "class_id")
		h.Set(int64(class), int64(exp))
	} else if ok {
		o.Set("exp", int64(exp))
	}
}

// setLevelExp acompanha o nível com a experiência mínima dele; senão o motor
// recalcula o nível antigo na próxima batalha.
func (d *rubyDoc) setLevelExp(o *marshal.Object, level int) {
	if v, ok := o.Get("exp_list"); ok {
		if list, ok := v.(*marshal.Array); ok && level < len(list.Items) {
			if exp, ok := marshal.AsInt(list.Items[level]); ok {
				setRubyExp(o, exp)
			}
		}
		return
	}
	if d.engine == engineAce {
		class, _ := rubyInt(o, "class_id")
		setRubyExp(o, d.db.ExpForLevel(class, level))
	}
}

func (d *rubyDoc) bag(kind gamedb.Kind) *marshal.Hash {
	v, _ := d.party.Get(string(kind))
	h, _ := v.(*marshal.Hash)
	return h
}

func (d *rubyDoc) Items(kind gamedb.Kind) []Item {
	h := d.bag(kind)
	if h == nil {
		return nil
	}
	var out []Item
	for _, p := range h.Pairs {
		id, ok := marshal.AsInt(p.Key)
		qty, ok2 := marshal.AsInt(p.Value)
		if ok && ok2 {
			s := strconv.Itoa(id)
			out = append(out, Item{ID: s, Name: itemName(d.db, kind, s), Quantity: qty})
		}
	}
	return sortItems(out)
}

func (d *rubyDoc) SetItem(kind gamedb.Kind, id string, quantity int) error {
	n, err := strconv.Atoi(id)
	if err != nil || checkID(n) != nil {
		return fmt.Errorf("id %q inválido", id)
	}
	h := d.bag(kind)
	if h == nil {
		return ErrUnsupported
	}
	if quantity <= 0 {
		h.Delete(int64(n))
	} else {
		h.Set(int64(n), int64(quantity))
	}
	return nil
}

func rubyList(o *marshal.Object) *marshal.Array {
	v, _ := o.Get("data")
	a, _ := v.(*marshal.Array)
	return a
}

func (d *rubyDoc) Switches() []Switch {
	a := rubyList(d.switches)
	if a == nil {
		return nil
	}
	var out []Switch
	for i, v := range a.Items {
		if i > 0 {
			on, _ := v.(bool)
			out = append(out, Switch{ID: i, Name: d.db.SwitchName(i), Value: on})
		}
	}
	return out
}

func (d *rubyDoc) SetSwitch(id int, on bool) error {
	a := rubyList(d.switches)
	if a == nil {
		return ErrUnsupported
	}
	if err := checkID(id); err != nil {
		return err
	}
	for len(a.Items) <= id {
		a.Items = append(a.Items, nil)
	}
	a.Items[id] = on
	return nil
}

func (d *rubyDoc) Variables() []Variable {
	a := rubyList(d.variables)
	if a == nil {
		return nil
	}
	var out []Variable
	for i, v := range a.Items {
		if i == 0 {
			continue
		}
		item := Variable{ID: i, Name: d.db.VariableName(i)}
		switch t := v.(type) {
		case nil:
		case *marshal.String:
			item.Value = strings.ToValidUTF8(string(t.Bytes), "\uFFFD")
		case *marshal.Float:
			item.Value = string(t.Text)
		case bool:
			item.Value = strconv.FormatBool(t)
		default:
			if n, ok := marshal.AsInt(v); ok {
				item.Value = strconv.Itoa(n)
			} else {
				item.Value, item.Fixed = "(valor composto)", true
			}
		}
		out = append(out, item)
	}
	return out
}

func (d *rubyDoc) SetVariable(id int, value string) error {
	a := rubyList(d.variables)
	if a == nil {
		return ErrUnsupported
	}
	if err := checkID(id); err != nil {
		return err
	}
	var current any
	if id < len(a.Items) {
		current = a.Items[id]
	}
	next, err := d.convert(current, value)
	if err != nil {
		return err
	}
	for len(a.Items) <= id {
		a.Items = append(a.Items, nil)
	}
	a.Items[id] = next
	return nil
}

func (d *rubyDoc) convert(current any, text string) (any, error) {
	newString := func(ivars []marshal.Ivar) *marshal.String {
		return &marshal.String{Bytes: []byte(text), Ivars: ivars}
	}
	switch t := current.(type) {
	case *marshal.String:
		return newString(slices.Clone(t.Ivars)), nil
	case *marshal.Float:
		if _, err := strconv.ParseFloat(text, 64); err != nil {
			return nil, fmt.Errorf("%q não é um número", text)
		}
		return &marshal.Float{Text: []byte(text)}, nil
	case bool:
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, errors.New("o valor atual é lógico: use true ou false")
		}
		return b, nil
	case nil, int64, *marshal.Bignum:
		if n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err == nil {
			return n, nil
		}
		// O Ruby 1.9 do VX Ace marca strings UTF-8 com E=true; o 1.8 dos motores
		// anteriores não conhece essa marca.
		if d.engine == engineAce {
			return newString([]marshal.Ivar{{Name: "E", Value: true}}), nil
		}
		return newString(nil), nil
	}
	return nil, errors.New("esta variável guarda um valor composto")
}

package save

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/lcf"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
)

// Ids de campo conforme generator/csv/fields.csv do liblcf.
const (
	lsdSystem    = 0x65
	lsdActors    = 0x6C
	lsdInventory = 0x6D

	sysFrames        = 0x0B
	sysSwitchCount   = 0x1F
	sysSwitches      = 0x20
	sysVariableCount = 0x21
	sysVariables     = 0x22

	invParty      = 0x02
	invItemCount  = 0x0B
	invItemIDs    = 0x0C
	invItemQty    = 0x0D
	invItemUsage  = 0x0E
	invGold       = 0x15
	invSteps      = 0x2A
	lsdMaxPerItem = 99

	actorName = 0x01
)

var lsdHeader = []byte("\x0bLcfSaveData")

// lsdDoc é um save do RPG Maker 2000 ou 2003.
type lsdDoc struct {
	db        *gamedb.DB
	box       container
	root      lcf.Struct
	tail      []byte
	system    lcf.Struct
	inventory lcf.Struct
	actors    []lcf.Entry
}

func openLSD(data []byte, box container, db *gamedb.DB) (Document, error) {
	d := &lsdDoc{db: db, box: box}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *lsdDoc) Engine() string            { return "RPG Maker 2000/2003" }
func (d *lsdDoc) Container() string         { return d.box.describe("LCF") }
func (d *lsdDoc) Missing() []Section        { return []Section{SectionWeapons, SectionArmors} }
func (d *lsdDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.raw()), nil }
func (d *lsdDoc) snapshot() ([]byte, error) { return d.raw(), nil }

func (d *lsdDoc) restore(data []byte) error {
	body, ok := bytes.CutPrefix(data, lsdHeader)
	if !ok {
		return errors.New("o arquivo não tem o cabeçalho LcfSaveData do RPG Maker 2000/2003")
	}
	root, n, err := lcf.ParseStruct(body)
	if err != nil {
		return err
	}
	next := lsdDoc{db: d.db, box: d.box, root: root, tail: body[n:]}
	if n > 0 && body[n-1] == 0 && len(root.Bytes()) == n-1 {
		next.tail = body[n-1:]
	}
	if next.system, _, err = lcf.ParseStruct(root.Get(lsdSystem)); err != nil {
		return fmt.Errorf("SaveSystem: %w", err)
	}
	if next.inventory, _, err = lcf.ParseStruct(root.Get(lsdInventory)); err != nil {
		return fmt.Errorf("SaveInventory: %w", err)
	}
	if raw := root.Get(lsdActors); raw != nil {
		if next.actors, err = lcf.ParseArray(raw); err != nil {
			return fmt.Errorf("SaveActor: %w", err)
		}
	}
	*d = next
	return nil
}

func (d *lsdDoc) raw() []byte {
	root := slices.Clone(d.root)
	set := func(id int, data []byte) {
		if root.Get(id) != nil {
			root.Set(id, data)
		}
	}
	set(lsdSystem, append(d.system.Bytes(), 0))
	set(lsdInventory, append(d.inventory.Bytes(), 0))
	set(lsdActors, lcf.ArrayBytes(d.actors))
	return slices.Concat(lsdHeader, root.Bytes(), d.tail)
}

func (d *lsdDoc) Gold() (int, bool) { return d.inventory.Int(invGold, 0), true }

func (d *lsdDoc) SetGold(value int) error {
	d.inventory.SetInt(invGold, max(0, value))
	return nil
}

func (d *lsdDoc) Progress() (string, int) {
	return clock(d.system.Int(sysFrames, 0) / 60), d.inventory.Int(invSteps, 0)
}

func shorts(data []byte) []int {
	out := make([]int, 0, len(data)/2)
	for ; len(data) >= 2; data = data[2:] {
		out = append(out, int(int16(binary.LittleEndian.Uint16(data))))
	}
	return out
}

// lsdText decodifica um nome. O formato não informa a página de código.
func lsdText(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	if s, err := japanese.ShiftJIS.NewDecoder().Bytes(raw); err == nil && !bytes.ContainsRune(s, utf8.RuneError) {
		return string(s)
	}
	s, _ := charmap.Windows1252.NewDecoder().Bytes(raw)
	return string(s)
}

// Os campos com modified ausente no save valem 0; os outros, quando ausentes,
// vêm do banco do jogo e não são mostrados.
var lsdStats = []struct {
	key, label string
	id         int
	modifier   bool
}{
	{"level", "Nível", 0x1F, false},
	{"exp", "Experiência", 0x20, false},
	{"hp", "HP", 0x47, false},
	{"mp", "MP", 0x48, false},
	{"mhp_plus", "Bônus HP máx.", 0x21, true},
	{"mmp_plus", "Bônus MP máx.", 0x22, true},
	{"atk_plus", "Bônus ataque", 0x29, true},
	{"def_plus", "Bônus defesa", 0x2A, true},
	{"spi_plus", "Bônus espírito", 0x2B, true},
	{"agi_plus", "Bônus agilidade", 0x2C, true},
}

func (d *lsdDoc) Actors() []Actor {
	party := shorts(d.inventory.Get(invParty))
	var out []Actor
	for _, e := range d.actors {
		a := Actor{ID: strconv.Itoa(e.ID), Name: d.db.ActorName(e.ID), InParty: slices.Contains(party, e.ID)}
		// "\x01" é o marcador do motor para "nome igual ao do banco".
		if raw := e.Fields.Get(actorName); len(raw) > 0 && raw[0] != 1 {
			a.Name = lsdText(raw)
		}
		for _, s := range lsdStats {
			if s.modifier || e.Fields.Get(s.id) != nil {
				a.Stats = append(a.Stats, Stat{Key: s.key, Label: s.label, Value: e.Fields.Int(s.id, 0)})
			}
		}
		out = append(out, a)
	}
	return out
}

func (d *lsdDoc) SetActor(id, key string, value int) error {
	for i := range d.actors {
		if strconv.Itoa(d.actors[i].ID) != id {
			continue
		}
		for _, s := range lsdStats {
			if s.key == key {
				if !s.modifier {
					value = max(0, value)
				}
				d.actors[i].Fields.SetInt(s.id, value)
				return nil
			}
		}
		return ErrUnsupported
	}
	return fmt.Errorf("personagem %s não existe no save", id)
}

// Items só responde para itens: nestes motores armas e armaduras são itens.
func (d *lsdDoc) Items(kind gamedb.Kind) []Item {
	if kind != gamedb.Items {
		return nil
	}
	quantities := d.inventory.Get(invItemQty)
	var out []Item
	for i, id := range shorts(d.inventory.Get(invItemIDs)) {
		if i < len(quantities) {
			s := strconv.Itoa(id)
			out = append(out, Item{ID: s, Name: itemName(d.db, kind, s), Quantity: int(quantities[i])})
		}
	}
	return out
}

func (d *lsdDoc) SetItem(kind gamedb.Kind, id string, quantity int) error {
	if kind != gamedb.Items {
		return ErrUnsupported
	}
	n, err := strconv.Atoi(id)
	if err != nil || n < 1 || n > 0x7FFF {
		return fmt.Errorf("id %q inválido", id)
	}
	if quantity > lsdMaxPerItem {
		return fmt.Errorf("o RPG Maker 2000/2003 aceita no máximo %d de cada item", lsdMaxPerItem)
	}
	ids := shorts(d.inventory.Get(invItemIDs))
	pad := func(data []byte) []byte {
		out := make([]byte, len(ids))
		copy(out, data)
		return out
	}
	quantities, usage := pad(d.inventory.Get(invItemQty)), pad(d.inventory.Get(invItemUsage))

	i := slices.Index(ids, n)
	switch {
	case i >= 0 && quantity <= 0:
		ids, quantities, usage = slices.Delete(ids, i, i+1), slices.Delete(quantities, i, i+1), slices.Delete(usage, i, i+1)
	case i >= 0:
		quantities[i] = byte(quantity)
	case quantity > 0:
		// O motor mantém a lista ordenada por id.
		i, _ = slices.BinarySearch(ids, n)
		ids = slices.Insert(ids, i, n)
		quantities, usage = slices.Insert(quantities, i, byte(quantity)), slices.Insert(usage, i, 0)
	}
	var raw []byte
	for _, v := range ids {
		raw = binary.LittleEndian.AppendUint16(raw, uint16(v))
	}
	d.inventory.SetInt(invItemCount, len(ids))
	d.inventory.Set(invItemIDs, raw)
	d.inventory.Set(invItemQty, quantities)
	d.inventory.Set(invItemUsage, usage)
	return nil
}

func (d *lsdDoc) Switches() []Switch {
	var out []Switch
	for i, b := range d.system.Get(sysSwitches) {
		out = append(out, Switch{ID: i + 1, Name: d.db.SwitchName(i + 1), Value: b != 0})
	}
	return out
}

func (d *lsdDoc) SetSwitch(id int, on bool) error {
	if err := checkID(id); err != nil {
		return err
	}
	data := slices.Clone(d.system.Get(sysSwitches))
	for len(data) < id {
		data = append(data, 0)
	}
	data[id-1] = 0
	if on {
		data[id-1] = 1
	}
	d.system.SetInt(sysSwitchCount, len(data))
	d.system.Set(sysSwitches, data)
	return nil
}

func (d *lsdDoc) Variables() []Variable {
	data := d.system.Get(sysVariables)
	var out []Variable
	for i := 0; i+4 <= len(data); i += 4 {
		id := i/4 + 1
		v := int32(binary.LittleEndian.Uint32(data[i:]))
		out = append(out, Variable{ID: id, Name: d.db.VariableName(id), Value: strconv.Itoa(int(v))})
	}
	return out
}

func (d *lsdDoc) SetVariable(id int, value string) error {
	if err := checkID(id); err != nil {
		return err
	}
	v, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return fmt.Errorf("%q não é um número inteiro", value)
	}
	data := slices.Clone(d.system.Get(sysVariables))
	for len(data) < id*4 {
		data = append(data, 0)
	}
	binary.LittleEndian.PutUint32(data[(id-1)*4:], uint32(int32(v)))
	d.system.SetInt(sysVariableCount, len(data)/4)
	d.system.Set(sysVariables, data)
	return nil
}

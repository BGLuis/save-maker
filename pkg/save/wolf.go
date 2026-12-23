package save

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/wolf"
)

// wolfDoc é um save do Wolf RPG Editor. Cada jogo define as próprias tabelas,
// então ouro, personagens e inventário são localizados pelos nomes que o autor
// deu a elas em CDataBase.project: é um palpite, e depende desse arquivo.
type wolfDoc struct {
	*wolf.Save
	db  *gamedb.DB
	box container
}

func openWolf(data []byte, box container, db *gamedb.DB) (Document, error) {
	s, err := wolf.Parse(data)
	if err != nil {
		return nil, err
	}
	return &wolfDoc{s, db, box}, nil
}

func (d *wolfDoc) Engine() string { return "Wolf RPG Editor" }

func (d *wolfDoc) Container() string {
	if d.Compressed() {
		return d.box.describe("LZ4 + MT19937")
	}
	return d.box.describe("XOR")
}

func (d *wolfDoc) Missing() []Section {
	out := []Section{SectionSwitches}
	for _, kind := range gamedb.Kinds {
		if table, _ := d.inventoryTable(kind); table < 0 {
			out = append(out, Section(kind))
		}
	}
	if !slices.ContainsFunc(d.db.Wolf.Variable, func(t wolf.Type) bool { return gamedb.IsWolfKind(t.Name, gamedb.WolfActors) }) {
		out = append(out, SectionParty)
	}
	return out
}

func (d *wolfDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.Save.Bytes()), nil }
func (d *wolfDoc) snapshot() ([]byte, error) { return d.Save.Bytes(), nil }

func (d *wolfDoc) restore(data []byte) error {
	s, err := wolf.Parse(data)
	if err != nil {
		return err
	}
	d.Save = s
	return nil
}

func (d *wolfDoc) cell(table, row, col int) *wolf.Cell {
	if min(table, row, col) < 0 || table >= len(d.Tables) || row >= len(d.Tables[table].Rows) || col >= len(d.Tables[table].Rows[row]) {
		return nil
	}
	return d.Tables[table].Rows[row][col]
}

func (d *wolfDoc) intCell(table, row, col int) *wolf.Cell {
	if c := d.cell(table, row, col); c != nil && !c.IsString {
		return c
	}
	return nil
}

func setCell(c *wolf.Cell, value int) error {
	if value > math.MaxInt32 || value < math.MinInt32 {
		return fmt.Errorf("%d não cabe em um campo de 32 bits do Wolf RPG", value)
	}
	c.Int = int32(value)
	return nil
}

func containsAny(name string, words ...string) bool {
	name = strings.ToLower(name)
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(name, w) })
}

// single acha o primeiro campo cujo nome tem uma das palavras e devolve a célula
// dele na primeira linha.
func (d *wolfDoc) single(words ...string) *wolf.Cell {
	for i, t := range d.db.Wolf.Variable {
		for j, f := range t.Fields {
			if containsAny(f, words...) {
				return d.intCell(i, 0, j)
			}
		}
	}
	return nil
}

func (d *wolfDoc) goldCell() *wolf.Cell { return d.single("所持金", "gold", "money", "お金") }

func (d *wolfDoc) Gold() (int, bool) {
	c := d.goldCell()
	if c == nil {
		return 0, false
	}
	return int(c.Int), true
}

func (d *wolfDoc) SetGold(value int) error {
	c := d.goldCell()
	if c == nil {
		return ErrUnsupported
	}
	return setCell(c, max(0, value))
}

func (d *wolfDoc) Progress() (string, int) {
	steps := 0
	if c := d.single("歩数", "steps", "step count"); c != nil {
		steps = int(c.Int)
	}
	for i, t := range d.db.Wolf.Variable {
		if !containsAny(t.Name, "プレイ時間", "playtime", "play time") {
			continue
		}
		seconds, found := 0, false
		for j, f := range t.Fields {
			c := d.intCell(i, 0, j)
			if c == nil {
				continue
			}
			short, unit := strings.ToLower(f), 0
			switch {
			case containsAny(f, "時", "hour") || short == "h":
				unit = 3600
			case containsAny(f, "分", "min") || short == "m":
				unit = 60
			case containsAny(f, "秒", "sec") || short == "s":
				unit = 1
			}
			seconds += unit * int(c.Int)
			found = found || unit > 0
		}
		if found {
			return clock(seconds), steps
		}
	}
	return "", steps
}

var wolfStats = []struct {
	key, label string
	words      []string
}{
	{"level", "Nível", []string{"lv", "level", "レベル"}},
	{"exp", "Experiência", []string{"exp", "経験値"}},
	{"hp", "HP", []string{"hp", "体力"}},
	{"max_hp", "HP máx.", []string{"maxhp", "最大hp", "最大体力"}},
	{"mp", "MP", []string{"mp", "sp", "魔力"}},
	{"max_mp", "MP máx.", []string{"maxmp", "maxsp", "最大mp", "最大sp"}},
	{"tp", "TP", []string{"tp"}},
	{"atk", "Ataque", []string{"atk", "攻撃"}},
	{"def", "Defesa", []string{"def", "防御"}},
	{"mat", "Ataque mágico", []string{"mat", "魔攻", "魔法攻撃"}},
	{"mdf", "Defesa mágica", []string{"mdf", "魔防", "魔法防御"}},
	{"agi", "Agilidade", []string{"agi", "敏捷", "速さ"}},
	{"luk", "Sorte", []string{"luk", "運", "クリティカル率"}},
}

// statCells localiza as células de um personagem. Jogos costumam dividir os
// atributos em tabelas paralelas, com uma linha por personagem em cada uma.
func (d *wolfDoc) statCells(row int) map[string][]*wolf.Cell {
	out := map[string][]*wolf.Cell{}
	rows := -1
	for i, t := range d.db.Wolf.Variable {
		if !gamedb.IsWolfKind(t.Name, gamedb.WolfActors) || i >= len(d.Tables) {
			continue
		}
		if rows < 0 {
			rows = len(d.Tables[i].Rows)
		}
		if len(d.Tables[i].Rows) != rows {
			continue
		}
		for _, s := range wolfStats {
			for j, f := range t.Fields {
				isMax := containsAny(f, "最大", "max")
				if (s.key == "hp" || s.key == "mp") && isMax || !containsAny(f, s.words...) {
					continue
				}
				if c := d.intCell(i, row, j); c != nil {
					out[s.key] = append(out[s.key], c)
				}
				break
			}
		}
	}
	return out
}

// firstText devolve o primeiro texto da linha, onde alguns jogos guardam o nome.
func (d *wolfDoc) firstText(table, row int) string {
	for _, c := range d.Tables[table].Rows[row] {
		if c != nil && c.IsString {
			if s := strings.TrimSpace(d.Text(c)); s != "" {
				return s
			}
		}
	}
	return ""
}

func (d *wolfDoc) Actors() []Actor {
	type candidate struct {
		Actor
		keep bool
	}
	var list []candidate
	seen := false
	for i, t := range d.db.Wolf.Variable {
		if !gamedb.IsWolfKind(t.Name, gamedb.WolfActors) || i >= len(d.Tables) {
			continue
		}
		rows := d.Tables[i].Rows
		if !seen {
			seen = true
			list = make([]candidate, len(rows))
		}
		if len(rows) != len(list) {
			continue
		}
		fixed := d.db.Wolf.RowNames(i, gamedb.WolfActors)
		hasFixed := slices.ContainsFunc(fixed, func(s string) bool { return strings.TrimSpace(s) != "" })
		for r := range rows {
			if list[r].Name != "" {
				continue
			}
			name := ""
			if hasFixed {
				if r < len(fixed) {
					name = strings.TrimSpace(fixed[r])
				}
			} else if name = strings.TrimSpace(t.RowName(r)); name == "" {
				name = d.firstText(i, r)
			}
			list[r].Name = name
			// Com um catálogo de nomes, linha sem nome é espaço reservado do autor.
			list[r].keep = name != "" || !hasFixed && list[r].keep
		}
	}
	var out []Actor
	for r := range list {
		a := list[r].Actor
		a.ID = strconv.Itoa(r)
		alive := false
		cells := d.statCells(r)
		for _, s := range wolfStats {
			value, ok := 0, len(cells[s.key]) > 0
			for _, c := range cells[s.key] {
				if c.Int != 0 {
					value = int(c.Int)
				}
			}
			if ok {
				a.Stats = append(a.Stats, Stat{Key: s.key, Label: s.label, Value: value})
				alive = alive || value > 1
			}
		}
		if a.Name == "" {
			a.Name = "Personagem #" + a.ID
		}
		if list[r].keep || alive && !d.hasActorCatalog() {
			out = append(out, a)
		}
	}
	return out
}

func (d *wolfDoc) hasActorCatalog() bool {
	for i, t := range d.db.Wolf.Variable {
		if gamedb.IsWolfKind(t.Name, gamedb.WolfActors) && len(d.db.Wolf.RowNames(i, gamedb.WolfActors)) > 0 {
			return true
		}
	}
	return false
}

func (d *wolfDoc) SetActor(id, key string, value int) error {
	row, err := strconv.Atoi(id)
	if err != nil {
		return fmt.Errorf("id %q inválido", id)
	}
	cells := d.statCells(row)[key]
	if len(cells) == 0 {
		return ErrUnsupported
	}
	for _, c := range cells {
		if err := setCell(c, value); err != nil {
			return err
		}
	}
	return nil
}

// inventoryTable acha a tabela da categoria e o campo de quantidade (-1 se não
// houver).
func (d *wolfDoc) inventoryTable(kind gamedb.Kind) (table, quantity int) {
	for i, t := range d.db.Wolf.Variable {
		if !gamedb.IsWolfKind(t.Name, kind) || i >= len(d.Tables) {
			continue
		}
		for j, f := range t.Fields {
			if !containsAny(f, "撃破", "回数") && containsAny(f, "所持数", "個数", "数量", "qty", "quantity", "count", "数") {
				return i, j
			}
		}
		return i, -1
	}
	return -1, -1
}

func (d *wolfDoc) Items(kind gamedb.Kind) []Item {
	table, qtyField := d.inventoryTable(kind)
	if table < 0 {
		return nil
	}
	names := d.db.Wolf.RowNames(table, kind)
	var out []Item
	for r := range d.Tables[table].Rows {
		name := ""
		if r < len(names) {
			name = names[r]
		}
		if name == "" {
			name = d.db.Wolf.Variable[table].RowName(r)
		}
		if name == "" {
			name = d.firstText(table, r)
		}
		qty := 1
		if c := d.intCell(table, r, qtyField); c != nil {
			qty = int(c.Int)
		}
		// Tabelas grandes reservam centenas de linhas vazias.
		if len(d.Tables[table].Rows) > 16 && name == "" && (qtyField < 0 || qty <= 0) {
			continue
		}
		if name == "" {
			name = fmt.Sprintf("%s #%d", kind.Label(), r)
		}
		out = append(out, Item{ID: strconv.Itoa(r), Name: name, Quantity: qty})
	}
	return out
}

func (d *wolfDoc) SetItem(kind gamedb.Kind, id string, quantity int) error {
	row, err := strconv.Atoi(id)
	if err != nil {
		return fmt.Errorf("id %q inválido", id)
	}
	table, qtyField := d.inventoryTable(kind)
	if table < 0 || qtyField < 0 {
		return ErrUnsupported
	}
	c := d.intCell(table, row, qtyField)
	if c == nil {
		return fmt.Errorf("a linha %d não existe na tabela", row)
	}
	return setCell(c, max(0, quantity))
}

// Switches é vazio: o Wolf RPG não tem switches globais, só variáveis.
func (d *wolfDoc) Switches() []Switch { return nil }

func (d *wolfDoc) SetSwitch(int, bool) error { return ErrUnsupported }

// Tipos do SysDatabase com os nomes das variáveis de texto e do primeiro banco
// de variáveis inteiras.
const (
	sysStringNames = 4
	sysBankNames   = 14
)

// Variables numera em sequência, a partir de 1, as variáveis globais, as de
// texto e as de eventos.
func (d *wolfDoc) Variables() []Variable {
	var out []Variable
	add := func(name, fallback string, value string) {
		if name == "" {
			name = fallback
		}
		out = append(out, Variable{ID: len(out) + 1, Name: name, Value: value})
	}
	sysName := func(typ, i int) string {
		if typ < len(d.db.Wolf.System) {
			return d.db.Wolf.System[typ].RowName(i)
		}
		return ""
	}
	pos := 0
	for bank, size := range d.BankSizes {
		for i := range size {
			add(sysName(sysBankNames+bank, i), fmt.Sprintf("Variável %d:%d", bank, i), strconv.Itoa(int(d.Globals[pos].Int)))
			pos++
		}
	}
	for i, c := range d.Strings {
		add(sysName(sysStringNames, i), fmt.Sprintf("Texto #%d", i), d.Text(c))
	}
	for i, c := range d.EventVars {
		add("", fmt.Sprintf("Variável de evento #%d", i), strconv.Itoa(int(c.Int)))
	}
	return out
}

func (d *wolfDoc) SetVariable(id int, value string) error {
	cells := slices.Concat(d.Globals, d.Strings, d.EventVars)
	if id < 1 || id > len(cells) {
		return fmt.Errorf("variável %d não existe no save", id)
	}
	c := cells[id-1]
	if c.IsString {
		return d.SetText(c, value)
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return errors.New("esta variável só aceita números inteiros")
	}
	return setCell(c, n)
}

// Package gamedb descobre e carrega os nomes do jogo (itens, personagens,
// switches e variáveis) a partir da pasta de dados ao lado do save.
package gamedb

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/marshal"
	"github.com/BGLuis/save-maker/pkg/ojson"
	"github.com/BGLuis/save-maker/pkg/rgssad"
	"github.com/BGLuis/save-maker/pkg/wolf"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
)

// fileLimit é o maior arquivo de dados lido de um jogo.
const fileLimit = 256 << 20

// Kind é uma categoria de inventário.
type Kind string

const (
	Items   Kind = "items"
	Weapons Kind = "weapons"
	Armors  Kind = "armors"
)

// Kinds lista as categorias na ordem de exibição.
var Kinds = []Kind{Items, Weapons, Armors}

// Label é o nome da categoria no singular.
func (k Kind) Label() string {
	switch k {
	case Weapons:
		return "Arma"
	case Armors:
		return "Armadura"
	}
	return "Item"
}

// Entry é um registro nomeado do banco.
type Entry struct {
	ID          int
	Name        string
	Description string // em uma linha, sem os códigos de escape
}

type class struct {
	params [][]int
	exp    []float64
}

// DB guarda os nomes encontrados. O valor vazio é válido e responde com nomes
// genéricos.
type DB struct {
	Dir      string
	Title    string
	Currency string
	Wolf     Wolf

	catalog   map[Kind][]Entry
	actors    map[int]string
	classes   map[int]class
	switches  map[int]string
	variables map[int]string
}

// source lê um arquivo de dados pelo nome, sem diferenciar maiúsculas.
type source func(name string) []byte

// Discover procura a pasta de dados do jogo a que o save pertence. Quando nada é
// encontrado devolve um banco vazio.
func Discover(savePath string) *DB {
	abs, err := filepath.Abs(savePath)
	if err != nil {
		return &DB{}
	}
	dir := filepath.Dir(abs)
	// O save do MV/MZ fica em save/, irmã de data/; o do VX Ace, na raiz.
	for _, base := range []string{filepath.Dir(dir), dir, filepath.Dir(filepath.Dir(dir))} {
		for _, sub := range [][]string{{"data"}, {"www", "data"}, {"data", "BasicData"}} {
			if d := findDir(base, sub...); d != "" {
				if db := Load(d, dir); db != nil {
					return db
				}
			}
		}
		if db := loadPacked(base, dir); db != nil {
			return db
		}
	}
	return &DB{}
}

func findDir(base string, parts ...string) string {
	for _, p := range parts {
		entries, err := os.ReadDir(base)
		if err != nil {
			return ""
		}
		i := slices.IndexFunc(entries, func(e os.DirEntry) bool { return strings.EqualFold(e.Name(), p) })
		if i < 0 {
			return ""
		}
		base = filepath.Join(base, entries[i].Name())
	}
	return base
}

// Load carrega a pasta de dados dir. saveDir é onde o usuário pode deixar o
// wolf_name_map.json. Devolve nil se a pasta não tiver dados reconhecidos.
func Load(dir, saveDir string) *DB {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := map[string]string{}
	for _, e := range entries {
		names[strings.ToLower(e.Name())] = filepath.Join(dir, e.Name())
	}
	read := func(name string) []byte {
		path, ok := names[strings.ToLower(name)]
		if !ok {
			return nil
		}
		data, _ := fsutil.ReadFile(path, fileLimit)
		return data
	}
	db := load(read)
	if db == nil {
		return nil
	}
	db.Dir = dir
	db.Wolf.loadNameMap(saveDir, dir, filepath.Dir(dir))
	return db
}

func loadPacked(base, saveDir string) *DB {
	for _, pattern := range []string{"*.rgss3a", "*.rgss2a", "*.rgssad"} {
		matches, _ := filepath.Glob(filepath.Join(base, pattern))
		for _, m := range matches {
			// Abrir um pipe esperaria para sempre.
			if info, err := os.Stat(m); err != nil || !info.Mode().IsRegular() {
				continue
			}
			a, err := rgssad.Open(m)
			if err != nil {
				continue
			}
			db := load(func(name string) []byte {
				for _, e := range a.Entries {
					if strings.EqualFold(e.Path, "Data/"+name) && e.Size <= fileLimit {
						data, _ := a.Read(e)
						return data
					}
				}
				return nil
			})
			a.Close()
			if db != nil {
				db.Dir = m
				return db
			}
		}
	}

	dirs := []string{base}
	if d := findDir(base, "data"); d != "" {
		dirs = []string{d}
	} else if m, _ := filepath.Glob(filepath.Join(base, "[Dd]ata.wolf")); len(m) == 0 {
		return nil
	}
	p, err := wolfrpg.OpenPacked(base, dirs)
	if err != nil || p == nil {
		return nil
	}
	defer p.Close()
	pending := p.Pending()
	db := load(func(name string) []byte {
		for _, rel := range pending {
			if strings.EqualFold(filepath.Base(rel), name) {
				data, _ := p.Read(rel)
				return data
			}
		}
		return nil
	})
	if db != nil {
		db.Dir = dirs[0]
		db.Wolf.loadNameMap(saveDir, base)
	}
	return db
}

func load(read source) *DB {
	db := &DB{
		catalog: map[Kind][]Entry{}, actors: map[int]string{}, classes: map[int]class{},
		switches: map[int]string{}, variables: map[int]string{},
	}
	found := false
	table := func(base string, add func(id int, rec record)) {
		for _, rec := range readTable(read, base) {
			found = true
			if id, ok := rec.int("id"); ok {
				add(id, rec)
			}
		}
	}
	for kind, base := range map[Kind]string{Items: "Items", Weapons: "Weapons", Armors: "Armors"} {
		table(base, func(id int, rec record) {
			if name := strings.TrimSpace(rec.text("name")); name != "" {
				db.catalog[kind] = append(db.catalog[kind], Entry{id, name, plainText(rec.text("description"))})
			}
		})
	}
	table("Actors", func(id int, rec record) { db.actors[id] = rec.text("name") })
	table("Classes", func(id int, rec record) { db.classes[id] = rec.class() })

	if sys := readSystem(read); sys != nil {
		found = true
		db.Title, db.Currency = sys.text("gameTitle"), sys.text("currencyUnit")
		sys.names("switches", db.switches)
		sys.names("variables", db.variables)
	}
	if project := readObject(read, "project.json"); project != nil {
		found = nestedNames(project, "switchList", db.switches) || found
		found = nestedNames(project, "variableList", db.variables) || found
	}
	found = db.Wolf.load(read) || found
	if !found {
		return nil
	}
	return db
}

// escapeCodes são os comandos de texto do RPG Maker e dos plugins, como \C[1],
// \I[2] e \{. A barra dupla é uma barra.
var escapeCodes = regexp.MustCompile(`\\(\\|[A-Za-z]+(\[[^\]]*\]|<[^>]*>)|[Gg]|[{}$.|!<>^])`)

// plainText deixa uma descrição legível fora do jogo.
func plainText(s string) string {
	s = escapeCodes.ReplaceAllStringFunc(s, func(code string) string {
		if code == `\\` {
			return `\`
		}
		return ""
	})
	return strings.Join(strings.Fields(s), " ")
}

// record dá acesso uniforme a um registro JSON ou Ruby.
type record struct {
	json *ojson.Object
	ruby *marshal.Object
}

var rubyNames = map[string]string{"gameTitle": "game_title", "currencyUnit": "currency_unit", "expParams": "exp_params"}

func (r record) get(key string) any {
	if r.json != nil {
		v, _ := r.json.Get(key)
		return v
	}
	if alt, ok := rubyNames[key]; ok {
		key = alt
	}
	v, _ := r.ruby.Get(key)
	return v
}

func toInt(v any) (int, bool) {
	if i, ok := ojson.AsInt(v); ok {
		return i, true
	}
	return marshal.AsInt(v)
}

func toText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case *marshal.String:
		return strings.ToValidUTF8(string(t.Bytes), "\uFFFD")
	}
	return ""
}

func toList(v any) []any {
	switch t := v.(type) {
	case *ojson.Array:
		return t.Items
	case *marshal.Array:
		return t.Items
	}
	return nil
}

func (r record) int(key string) (int, bool) { return toInt(r.get(key)) }
func (r record) text(key string) string     { return toText(r.get(key)) }

func (r record) names(key string, into map[int]string) {
	for i, v := range toList(r.get(key)) {
		if name := strings.TrimSpace(toText(v)); i > 0 && name != "" {
			into[i] = name
		}
	}
}

func (r record) class() class {
	var c class
	for _, v := range toList(r.get("expParams")) {
		n, _ := toInt(v)
		c.exp = append(c.exp, float64(n))
	}
	if t, ok := r.get("params").(*marshal.UserDefined); ok {
		c.params = tableRows(t.Data)
	}
	for _, row := range toList(r.get("params")) {
		var values []int
		for _, v := range toList(row) {
			n, _ := toInt(v)
			values = append(values, n)
		}
		c.params = append(c.params, values)
	}
	return c
}

// tableRows decodifica uma Table do RGSS de duas dimensões: cinco int32
// (dimensões, x, y, z, total) seguidos dos int16, com x variando mais rápido.
func tableRows(data []byte) [][]int {
	if len(data) < 20 {
		return nil
	}
	x, y := int(binary.LittleEndian.Uint32(data[4:])), int(binary.LittleEndian.Uint32(data[8:]))
	if x <= 0 || y <= 0 || x > 1024 || y > 1024 || len(data) < 20+2*x*y {
		return nil
	}
	rows := make([][]int, x)
	for i := range x {
		for j := range y {
			rows[i] = append(rows[i], int(int16(binary.LittleEndian.Uint16(data[20+2*(j*x+i):]))))
		}
	}
	return rows
}

func readTable(read source, base string) []record {
	var out []record
	if data := read(base + ".json"); data != nil {
		v, err := ojson.Parse(data)
		if err != nil {
			return nil
		}
		for _, item := range toList(v) {
			if o, ok := item.(*ojson.Object); ok {
				out = append(out, record{json: o})
			}
		}
		return out
	}
	for _, item := range toList(readRuby(read, base)) {
		if o, ok := item.(*marshal.Object); ok {
			out = append(out, record{ruby: o})
		}
	}
	return out
}

func readRuby(read source, base string) any {
	for _, ext := range []string{".rvdata2", ".rvdata", ".rxdata"} {
		if data := read(base + ext); data != nil {
			if docs, err := marshal.ReadAll(data); err == nil {
				return docs[0]
			}
		}
	}
	return nil
}

func readObject(read source, name string) *ojson.Object {
	v, _ := ojson.Parse(read(name))
	o, _ := v.(*ojson.Object)
	return o
}

// nestedNames lê do project.json do Pixel Game Maker MV uma lista de nomes separada em
// pastas, que têm folder e children. Devolve false se não houver a lista.
func nestedNames(o *ojson.Object, key string, into map[int]string) bool {
	v, _ := o.Get(key)
	list, ok := v.(*ojson.Array)
	if !ok {
		return false
	}
	for _, v := range list.Items {
		item, ok := v.(*ojson.Object)
		if !ok || nestedNames(item, "children", into) {
			continue
		}
		rec := record{json: item}
		if id, ok := rec.int("id"); ok {
			into[id] = strings.TrimSpace(rec.text("name"))
		}
	}
	return true
}

func readSystem(read source) *record {
	if o := readObject(read, "System.json"); o != nil {
		return &record{json: o}
	}
	if o, ok := readRuby(read, "System").(*marshal.Object); ok {
		return &record{ruby: o}
	}
	return nil
}

// Loaded informa se algum banco foi encontrado.
func (db *DB) Loaded() bool { return db.Dir != "" }

// Catalog lista os registros nomeados de uma categoria.
func (db *DB) Catalog(kind Kind) []Entry { return db.catalog[kind] }

// ItemName devolve o nome do item, ou "" quando desconhecido.
func (db *DB) ItemName(kind Kind, id int) string {
	for _, e := range db.catalog[kind] {
		if e.ID == id {
			return e.Name
		}
	}
	return ""
}

func named(m map[int]string, id int, label string) string {
	if n := m[id]; n != "" {
		return n
	}
	return fmt.Sprintf("%s #%d", label, id)
}

// ActorName devolve o nome do personagem ou um nome genérico.
func (db *DB) ActorName(id int) string { return named(db.actors, id, "Personagem") }

// SwitchName devolve o nome do switch ou um nome genérico.
func (db *DB) SwitchName(id int) string { return named(db.switches, id, "Switch") }

// VariableName devolve o nome da variável ou um nome genérico.
func (db *DB) VariableName(id int) string { return named(db.variables, id, "Variável") }

// ClassParam devolve o valor base de um atributo no nível, ou 0.
func (db *DB) ClassParam(classID, param, level int) int {
	c := db.classes[classID]
	if param >= len(c.params) || len(c.params[param]) == 0 {
		return 0
	}
	row := c.params[param]
	return row[max(0, min(level, len(row)-1))]
}

// ExpForLevel é a fórmula de experiência do VX Ace, MV e MZ. Sem o banco do jogo
// usa os parâmetros padrão do editor.
func (db *DB) ExpForLevel(classID, level int) int {
	if level <= 1 {
		return 0
	}
	p := []float64{30, 20, 30, 30}
	if c := db.classes[classID]; len(c.exp) >= 4 {
		p = c.exp
	}
	lv := float64(level)
	accB := p[3]
	if accB == 0 {
		accB = 1
	}
	return int(math.Floor(p[0]*math.Pow(lv-1, 0.9+p[2]/250)*lv*(lv+1)/(6+lv*lv/50/accB) + (lv-1)*p[1] + 0.5))
}

// Wolf guarda os nomes dos bancos do Wolf RPG.
type Wolf struct {
	Variable []wolf.Type // CDataBase: rótulos do estado guardado no save
	Fixed    []wolf.Type // DataBase: itens, armas, armaduras
	System   []wolf.Type // SysDatabase: nomes de variáveis
	nameMap  map[int]int
}

func (w *Wolf) load(read source) bool {
	if data := read("CDataBase.project"); data != nil {
		w.Variable, _ = wolf.ParseProject(data)
	}
	if data := read("DataBase.dat"); data != nil {
		w.Fixed, _ = wolf.ParseFixed(data, read("DataBase.project"))
	}
	if data := read("SysDatabase.project"); data != nil {
		w.System, _ = wolf.ParseProject(data)
	}
	return len(w.Variable)+len(w.Fixed)+len(w.System) > 0
}

// loadNameMap lê o wolf_name_map.json, com que o usuário corrige o pareamento
// entre um tipo do save e um tipo do DataBase.
func (w *Wolf) loadNameMap(dirs ...string) {
	for _, d := range dirs {
		data, err := fsutil.ReadFile(filepath.Join(d, "wolf_name_map.json"), fileLimit)
		if err != nil {
			continue
		}
		v, err := ojson.Parse(data)
		o, ok := v.(*ojson.Object)
		if err != nil || !ok {
			return
		}
		w.nameMap = map[int]int{}
		for _, k := range o.Keys() {
			from, err := strconv.Atoi(k)
			raw, _ := o.Get(k)
			if to, ok := ojson.AsInt(raw); ok && err == nil {
				w.nameMap[from] = to
			}
		}
		return
	}
}

// Palavras com que os autores costumam nomear as tabelas.
var wolfKeywords = map[Kind][]string{
	Items:    {"アイテム", "item"},
	Weapons:  {"武器", "weapon"},
	Armors:   {"防具", "armor", "armour"},
	"actors": {"アクター", "キャラクター", "主人公", "キャラ名", "actor", "character", "hero"},
	"equip":  {"装備", "equip"},
}

// WolfActors identifica a categoria de personagens em RowNames e IsWolfKind.
const WolfActors Kind = "actors"

// IsWolfKind informa se o nome da tabela sugere a categoria.
func IsWolfKind(tableName string, kind Kind) bool {
	name := strings.ToLower(tableName)
	return slices.ContainsFunc(wolfKeywords[kind], func(k string) bool { return strings.Contains(name, k) })
}

// RowNames devolve os nomes do banco fixo para as linhas de uma tabela do save.
func (w *Wolf) RowNames(saveType int, kind Kind) []string {
	if to, ok := w.nameMap[saveType]; ok {
		if to >= 0 && to < len(w.Fixed) {
			return w.Fixed[to].Rows
		}
		return nil
	}
	match := func(k Kind) (out []wolf.Type) {
		for _, t := range w.Fixed {
			if IsWolfKind(t.Name, k) {
				out = append(out, t)
			}
		}
		return out
	}
	matches := match(kind)
	if len(matches) == 0 && (kind == Weapons || kind == Armors) {
		matches = match("equip")
	}
	if len(matches) == 0 {
		return nil
	}
	rows := 0
	if saveType < len(w.Variable) {
		rows = len(w.Variable[saveType].Rows)
	}
	if rows == 0 {
		return matches[0].Rows
	}
	// Tabelas com contagens diferentes não são paralelas: usar os nomes assim
	// rotularia itens errados.
	for _, t := range matches {
		if len(t.Rows) == rows && slices.ContainsFunc(t.Rows, func(s string) bool { return s != "" }) {
			return t.Rows
		}
	}
	return nil
}

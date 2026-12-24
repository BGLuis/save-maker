package native

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

// Filtros do segundo segmentado; o do meio é "Ligados" ou "Diferentes de zero".
const (
	everyRow = iota
	activeRows
	namedRows
)

// varField é o campo de uma variável. text diferente de base é um valor digitado
// e ainda não aplicado; clean é ele já conferido, como vai ser gravado.
type varField struct{ text, base, clean, problem string }

// switchKey é o que, mudando, refaz as linhas. Uma edição não refaz: nada pode
// sumir sob o ponteiro.
type switchKey struct {
	section save.Section
	filter  string
	mode    int
}

type switchState struct {
	tab    int
	mode   [2]int // um por aba
	filter string

	current int  // id da linha atual; zero é nenhuma
	reveal  bool // trazê-la para a vista
	edit    bool // e pôr o teclado no campo dela
	toList  bool // ou na tabela

	key         switchKey
	built       bool
	rows        []int // ids
	list        ui.ListState
	tabMark     slidingMark
	modeMark    slidingMark
	fields      map[int]*varField
	wasSwitches map[int]bool // como o save foi aberto
	wasVars     map[int]string

	switches    []save.Switch
	vars        []save.Variable
	switchAt    map[int]int // id → posição na lista
	varAt       map[int]int
	switchStats listStats
	varStats    listStats
}

// listStats é o que a tela conta numa lista, refeito só quando ela é relida.
type listStats struct {
	rev           int // d.rev lido, mais um; zero é nunca
	active, named int
	categories    bool
}

func (d *openSave) hasSwitches() bool {
	return d.has(save.SectionSwitches) || d.has(save.SectionVariables)
}

func (d *openSave) switchTabs() []save.Section {
	var out []save.Section
	for _, s := range []save.Section{save.SectionSwitches, save.SectionVariables} {
		if d.has(s) {
			out = append(out, s)
		}
	}
	return out
}

func (d *openSave) switchTab() save.Section {
	tabs := d.switchTabs()
	d.switches.tab = max(0, min(d.switches.tab, len(tabs)-1))
	return tabs[d.switches.tab]
}

// switchList são os switches do save, com os nomes prontos para a tela.
func (d *openSave) switchList() []save.Switch {
	v := &d.switches
	if v.switchStats.rev == d.rev+1 {
		return v.switches
	}
	v.switches = d.f.Doc.Switches()
	slices.SortStableFunc(v.switches, func(a, b save.Switch) int { return a.ID - b.ID })
	v.switchStats, v.switchAt = listStats{rev: d.rev + 1}, make(map[int]int, len(v.switches))
	for i := range v.switches {
		s := &v.switches[i]
		s.Name = library.Printable(s.Name)
		v.switchAt[s.ID] = i
		v.switchStats.count(s.ID, s.Name, s.Value)
	}
	return v.switches
}

// variableList são as variáveis do save, prontas para a tela. Um valor que um
// campo de uma linha cortaria vem como Fixed.
func (d *openSave) variableList() []save.Variable {
	v := &d.switches
	if v.varStats.rev == d.rev+1 {
		return v.vars
	}
	v.vars = d.f.Doc.Variables()
	slices.SortStableFunc(v.vars, func(a, b save.Variable) int { return a.ID - b.ID })
	v.varStats, v.varAt = listStats{rev: d.rev + 1}, make(map[int]int, len(v.vars))
	for i := range v.vars {
		x := &v.vars[i]
		x.Name = library.Printable(x.Name)
		if shown := library.Printable(x.Value); shown != x.Value {
			x.Value, x.Fixed = shown, true
		}
		v.varAt[x.ID] = i
		v.varStats.count(x.ID, x.Name, nonZero(x.Value))
	}
	return v.vars
}

func (s *listStats) count(id int, name string, active bool) {
	if active {
		s.active++
	}
	if isNamed(id, name) {
		s.named++
	}
	if category, _ := splitCategory(name); category != "" {
		s.categories = true
	}
}

// rememberSwitches guarda os valores como o save foi aberto.
func (d *openSave) rememberSwitches() {
	v := &d.switches
	v.wasSwitches, v.wasVars = map[int]bool{}, map[int]string{}
	for _, s := range d.switchList() {
		v.wasSwitches[s.ID] = s.Value
	}
	for _, x := range d.variableList() {
		v.wasVars[x.ID] = x.Value
	}
}

func nonZero(value string) bool { return value != "" && value != "0" && value != "false" }

// unnamed informa se name é o genérico que o banco dá a um id sem nome.
func unnamed(id int, name string) bool {
	n := strconv.Itoa(id)
	return name == "" || name == "Switch #"+n || name == "Variável #"+n
}

// isNamed também recusa os nomes que o Wolf monta pela posição da variável.
func isNamed(id int, name string) bool {
	return !unnamed(id, name) && !strings.HasPrefix(name, "Texto #") &&
		!strings.HasPrefix(name, "Variável de evento #") && !bankName(name)
}

func bankName(name string) bool {
	var bank, i int
	n, _ := fmt.Sscanf(name, "Variável %d:%d", &bank, &i)
	return n == 2 && name == fmt.Sprintf("Variável %d:%d", bank, i)
}

// splitCategory separa a categoria que o autor do jogo pôs entre colchetes no
// começo do nome. Só separa quando não há dúvida; senão a categoria é vazia.
func splitCategory(name string) (category, rest string) {
	for _, pair := range [][2]string{{"【", "】"}, {"[", "]"}, {"［", "］"}} {
		inner, ok := strings.CutPrefix(name, pair[0])
		if !ok {
			continue
		}
		category, rest, ok = strings.Cut(inner, pair[1])
		category, rest = strings.TrimSpace(category), strings.TrimSpace(rest)
		if ok && category != "" && rest != "" && !strings.ContainsAny(category, "【[［") {
			return category, rest
		}
	}
	return "", name
}

func switchID(id int) string { return fmt.Sprintf("%04d", id) }

// matches informa se a linha passa pelo filtro e pelo segmentado.
func matches(id int, name string, active bool, filter string, mode int) bool {
	switch {
	case mode == activeRows && !active, mode == namedRows && !isNamed(id, name):
		return false
	}
	want := fold(strings.TrimSpace(filter))
	return want == "" || strings.Contains(fold(name), want) || strings.Contains(switchID(id), want)
}

// switchRows devolve os ids da tabela, refeitos só quando a aba, o filtro ou o
// segmentado mudam.
func (d *openSave) switchRows() []int {
	v := &d.switches
	section := d.switchTab()
	key := switchKey{section, v.filter, v.mode[v.tab]}
	var at map[int]int
	if section == save.SectionSwitches {
		d.switchList()
		at = v.switchAt
	} else {
		d.variableList()
		at = v.varAt
	}
	if v.built && key == v.key {
		// Desfazer na árvore pode encurtar a lista.
		v.rows = slices.DeleteFunc(v.rows, func(id int) bool { _, ok := at[id]; return !ok })
		return v.rows
	}
	if v.built {
		v.list.ScrollTo(0, ui.Start)
		if key.section != v.key.section {
			v.current = 0
		}
	}
	v.key, v.built, v.rows = key, true, v.rows[:0]
	if section == save.SectionSwitches {
		for _, s := range v.switches {
			if matches(s.ID, s.Name, s.Value, key.filter, key.mode) {
				v.rows = append(v.rows, s.ID)
			}
		}
		return v.rows
	}
	for _, x := range v.vars {
		// Sem a linha não haveria como ver nem corrigir um valor que impede de salvar.
		if f := v.fields[x.ID]; f != nil && f.text != f.base || matches(x.ID, x.Name, nonZero(x.Value), key.filter, key.mode) {
			v.rows = append(v.rows, x.ID)
		}
	}
	return v.rows
}

// field devolve o campo da variável id, que hoje vale value.
func (s *switchState) field(id int, value string) *varField {
	if s.fields == nil {
		s.fields = map[int]*varField{}
	}
	f := s.fields[id]
	if f == nil || f.text == f.base && f.base != value {
		f = &varField{text: value, base: value}
		s.fields[id] = f
	}
	return f
}

// typedIDs são as variáveis com um valor por aplicar, em ordem.
func (s *switchState) typedIDs() []int {
	var ids []int
	for _, id := range slices.Sorted(maps.Keys(s.fields)) {
		if f := s.fields[id]; f.text != f.base {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *switchState) typed() bool {
	for _, f := range s.fields {
		if f.text != f.base {
			return true
		}
	}
	return false
}

func (s *switchState) check(a *app) bool {
	ids := s.typedIDs()
	values := make(map[int]string, len(ids))
	for _, id := range ids {
		values[id] = s.fields[id].text
	}
	clean, bad, err := a.doc.rehearse(values)
	if err != nil {
		s.fields[bad].problem = err.Error()
		a.showVariable(bad)
		return false
	}
	for id, value := range clean {
		s.fields[id].clean = value
	}
	return true
}

func (s *switchState) store(doc save.Document) error {
	for _, id := range s.typedIDs() {
		if err := doc.SetVariable(id, s.fields[id].clean); err != nil {
			return err
		}
	}
	return nil
}

func (s *switchState) settle() { clear(s.fields) }

func (s *switchState) sync(d *openSave) {
	// Sem nada digitado não há por que ler as variáveis fora da tela.
	if !s.typed() {
		clear(s.fields)
		return
	}
	vars := d.variableList()
	for id, f := range s.fields {
		if i, ok := s.varAt[id]; !ok || vars[i].Value != f.base || f.text == f.base {
			delete(s.fields, id)
		}
	}
}

var errRehearsal = errors.New("ensaio")

// rehearse grava values numa edição que é sempre desfeita, para saber como o
// formato trata cada um. Devolve o que gravar ou, com um erro, o id recusado.
func (d *openSave) rehearse(values map[int]string) (clean map[int]string, bad int, problem error) {
	clean = make(map[int]string, len(values))
	err := d.f.Edit(func(doc save.Document) error {
		for _, id := range slices.Sorted(maps.Keys(values)) {
			value, err := tryVariable(doc, d.engine, id, values[id])
			if err != nil {
				bad, problem = id, err
				break
			}
			clean[id] = value
		}
		return errRehearsal
	})
	// Se a volta do ensaio falhar, nada deve ser gravado.
	if problem == nil && err.Error() != errRehearsal.Error() {
		bad, problem = slices.Min(slices.Collect(maps.Keys(values))), err
	}
	return clean, bad, problem
}

func variableValue(doc save.Document, id int) string {
	for _, v := range doc.Variables() {
		if v.ID == id {
			return v.Value
		}
	}
	return ""
}

// holdsText informa se a variável id guarda texto: só um texto devolve " 1" como
// recebeu. Muda o documento, então só serve dentro do ensaio.
func holdsText(doc save.Document, id int) bool {
	const probe = " 1"
	return doc.SetVariable(id, probe) == nil && variableValue(doc, id) == probe
}

// tryVariable grava text na variável id e devolve como gravá-lo de verdade. Recusa
// o que o formato cortaria ou trocaria de tipo sem avisar.
func tryVariable(doc save.Document, engine string, id int, text string) (string, error) {
	current := variableValue(doc, id)
	number := current != "" && current != "true" && current != "false" && !holdsText(doc, id)
	if engine == enginePGMMV {
		text = trimNumber(text)
	} else if number || current == "" && !holdsText(doc, id) {
		text = plainNumber(text)
	}
	// O JSON aceitaria zeros à esquerda, que o jogo não sabe ler de volta.
	if isJSON(engine) && !holdsText(doc, id) && (number || current == "") {
		_, err := strconv.ParseFloat(text, 64)
		switch {
		case errors.Is(err, strconv.ErrRange):
			return "", errors.New("Número grande demais.")
		case err == nil && !json.Valid([]byte(text)):
			return "", errors.New("Escreva o número sem zeros à esquerda.")
		}
	}
	if number {
		if engine == "RPG Maker 2000/2003" || strings.HasPrefix(engine, "Wolf") {
			n, err := parseValue(text, math.MinInt32, math.MaxInt32)
			if err != nil {
				return "", err
			}
			text = strconv.Itoa(n)
		} else if n, err := strconv.ParseFloat(text, 64); err == nil && math.Abs(n) > 1<<53-1 && isJSON(engine) {
			return "", errors.New("Número grande demais: o jogo perderia dígitos.")
		}
	}
	if err := doc.SetVariable(id, text); err != nil {
		return "", errors.New(sentence(err.Error()))
	}
	if number && holdsText(doc, id) {
		if _, err := strconv.ParseFloat(text, 64); err == nil {
			return "", errors.New("Digite um número inteiro.")
		}
		return "", errors.New("Guarda um número: digite só números.")
	}
	return text, nil
}

// isJSON informa se o motor grava as variáveis em JSON, onde o número é o do
// JavaScript.
func isJSON(engine string) bool {
	return strings.HasSuffix(engine, "MV") || strings.HasSuffix(engine, "MZ") || engine == "JSON genérico" || engine == "Unity (Pixel Crushers)"
}

// enginePGMMV guarda todas as variáveis como decimais: nele, o ponto nunca é de milhar.
const enginePGMMV = "Pixel Game Maker MV"

func trimNumber(text string) string {
	return strings.Replace(strings.TrimSpace(text), "−", "-", 1)
}

// plainNumber tira de um número os espaços e os pontos de milhar do português,
// que o save leria como casas decimais.
func plainNumber(text string) string {
	s := trimNumber(text)
	groups := strings.Split(strings.TrimPrefix(s, "-"), ".")
	if len(groups) < 2 || len(groups[0]) > 3 || strings.HasPrefix(groups[0], "0") {
		return s
	}
	for i, g := range groups {
		if g == "" || strings.Trim(g, "0123456789") != "" || i > 0 && len(g) != 3 {
			return s
		}
	}
	return strings.ReplaceAll(s, ".", "")
}

// applyVariable põe no save o que foi digitado na variável id.
func (a *app) applyVariable(id int) {
	d := a.doc
	f := d.switches.fields[id]
	if d.leaving || f == nil || f.text == f.base {
		return
	}
	clean, _, err := d.rehearse(map[int]string{id: f.text})
	if err == nil {
		err = d.f.Edit(func(doc save.Document) error { return doc.SetVariable(id, clean[id]) })
	}
	if err != nil {
		f.problem = library.Printable(err.Error())
		return
	}
	delete(d.switches.fields, id)
	d.changed()
}

func (a *app) toggleSwitch(c *ui.Context, id int) {
	d := a.doc
	list := d.switchList()
	i, ok := d.switches.switchAt[id]
	if d.leaving || !ok {
		return
	}
	on := !list[i].Value
	if err := d.f.Edit(func(doc save.Document) error { return doc.SetSwitch(id, on) }); err != nil {
		c.Toast(library.Printable(err.Error()))
		return
	}
	d.changed()
}

// setVisible liga ou desliga todos os switches da tabela, numa edição só.
func (a *app) setVisible(c *ui.Context, on bool) {
	d := a.doc
	if d.leaving {
		return
	}
	list := d.switchList()
	var change []int
	for _, id := range d.switches.rows {
		if i, ok := d.switches.switchAt[id]; ok && list[i].Value != on {
			change = append(change, id)
		}
	}
	if len(change) == 0 {
		c.Toast("Nada mudou: já estava assim.")
		return
	}
	err := d.f.Edit(func(doc save.Document) error {
		for _, id := range change {
			if err := doc.SetSwitch(id, on); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.Toast(library.Printable(err.Error()))
		return
	}
	d.changed()
	done := "Ligados: "
	if !on {
		done = "Desligados: "
	}
	a.offerUndo(c, done+number(len(change))+plural(len(change), " switch", " switches"))
}

// showSwitch leva a janela até a linha do switch id.
func (a *app) showSwitch(id int) { a.showRow(save.SectionSwitches, id) }

// showVariable leva a janela até a linha da variável id.
func (a *app) showVariable(id int) { a.showRow(save.SectionVariables, id) }

func (a *app) showRow(section save.Section, id int) {
	d := a.doc
	v := &d.switches
	tab := slices.Index(d.switchTabs(), section)
	if tab < 0 {
		return
	}
	a.screen, v.tab = switchesView, tab
	v.current, v.reveal = id, true
	// As linhas já montadas valem, mesmo as que não bateriam mais com o filtro.
	if v.built && v.key == (switchKey{section, v.filter, v.mode[tab]}) && slices.Contains(v.rows, id) {
		return
	}
	v.built = false
	name, active := "", false
	if section == save.SectionSwitches {
		if list := d.switchList(); len(list) > 0 {
			s := list[v.switchAt[id]]
			name, active = s.Name, s.Value
		}
	} else if list := d.variableList(); len(list) > 0 {
		x := list[v.varAt[id]]
		name, active = x.Name, nonZero(x.Value)
	}
	if !matches(id, name, active, v.filter, v.mode[tab]) {
		v.filter, v.mode[tab] = "", everyRow
	}
}

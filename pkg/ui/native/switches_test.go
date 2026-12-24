package native

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

// swSave cria um save MV com switches e variáveis de todos os tipos.
func swSave(t *testing.T) string {
	t.Helper()
	path := mvSave(t, true)
	data := filepath.Join(filepath.Dir(filepath.Dir(path)), "data")
	write(t, filepath.Join(data, "System.json"), `{"gameTitle":"Academia",
"switches":["","[システム]メッセージ表示","【実績】表示許可","","Porta aberta"],
"variables":["","[Ato] Capítulo","Apelido","Vazia","Composta","Afeição"]}`)
	body := strings.Replace(mvBody, `"system":{`, `"switches":{"_data":[null,true,false,false,false]},
"variables":{"_data":[null,7,"Iro",null,{"a":1},0]},"system":{`, 1)
	return write(t, path, body)
}

func openSwitches(t *testing.T, path string) *harness {
	t.Helper()
	h := openFile(t, path)
	h.Key(ui.Cmd, ui.Key4)
	h.Advance(time.Second)
	if h.a.screen != switchesView {
		t.Fatalf("a tela não abriu: %q", h.Texts())
	}
	return h
}

func (h *harness) swOn(id int) bool {
	for _, s := range h.a.doc.f.Doc.Switches() {
		if s.ID == id {
			return s.Value
		}
	}
	h.t.Fatalf("sem o switch %d", id)
	return false
}

func (h *harness) swVar(id int) string { return variableValue(h.a.doc.f.Doc, id) }

// swDisk relê o arquivo gravado.
func swDisk(t *testing.T, path string) save.Document {
	t.Helper()
	f, err := save.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return f.Doc
}

func (h *harness) swRows() []int { return slices.Clone(h.a.doc.switches.rows) }

func (h *harness) swEnter(label, text string) {
	h.t.Helper()
	h.typeInto(label, text)
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
}

const (
	swChapter  = "Valor de 0001 [Ato] Capítulo"
	swNickname = "Valor de 0002 Apelido"
	swEmpty    = "Valor de 0003 Vazia"
)

func TestSwitchesShowSave(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.has("Switches", "Variáveis", "Ligados", "Com nome", "CATEGORIA", "システム", "メッセージ表示", "実績", "表示許可",
		"(sem nome)", "Porta aberta", "0001", "Ligado", "Desligado", "4 de 4 switches")
	h.atRest()
	h.typeInto("Filtro", "PORTA")
	if !slices.Equal(h.swRows(), []int{4}) {
		t.Errorf("filtro por nome: %v", h.swRows())
	}
	h.typeInto("Filtro", "実績")
	if !slices.Equal(h.swRows(), []int{2}) {
		t.Errorf("filtro por categoria: %v", h.swRows())
	}
	h.typeInto("Filtro", "0003")
	if !slices.Equal(h.swRows(), []int{3}) {
		t.Errorf("filtro por ID: %v", h.swRows())
	}
	h.typeInto("Filtro", "")
	h.click("Com nome")
	if !slices.Equal(h.swRows(), []int{1, 2, 4}) {
		t.Errorf("com nome: %v", h.swRows())
	}
	h.click("Variáveis")
	h.click("Diferentes de zero")
	if !slices.Equal(h.swRows(), []int{1, 2, 4}) {
		t.Errorf("diferentes de zero: %v", h.swRows())
	}
}

func TestSplitCategory(t *testing.T) {
	for name, want := range map[string][2]string{
		"【システム】表示":        {"システム", "表示"},
		"［戦闘］ 命中":         {"戦闘", "命中"},
		"[A] b":           {"A", "b"},
		"[só categoria]":  {"", "[só categoria]"},
		"[aberto sem fim": {"", "[aberto sem fim"},
		"[[x]] y":         {"", "[[x]] y"},
		"[] y":            {"", "[] y"},
		"meio [A] b":      {"", "meio [A] b"},
		"(A) b":           {"", "(A) b"},
	} {
		if c, r := splitCategory(name); c != want[0] || r != want[1] {
			t.Errorf("%q: %q %q", name, c, r)
		}
	}
}

// Uma linha mudada não sai da lista filtrada sob o ponteiro.
func TestSwitchToggleStaysAndSaves(t *testing.T) {
	path := swSave(t)
	h := openSwitches(t, path)
	h.click("Ligados")
	h.click("Switch 0001 [システム]メッセージ表示")
	h.Advance(time.Second)
	if h.swOn(1) || !slices.Equal(h.swRows(), []int{1}) {
		t.Fatalf("desligado e ainda listado: %v %v", h.swOn(1), h.swRows())
	}
	h.has("alterado", "1 de 4 switches")
	h.saveFile()
	if swDisk(t, path).Switches()[0].Value {
		t.Error("o arquivo não mudou")
	}
	h.click("Todos")
	h.click("Ligados")
	if len(h.swRows()) != 0 {
		t.Errorf("mudar o filtro refaz as linhas: %v", h.swRows())
	}
	h.has("Nada bate com o filtro.")
}

func TestSwitchKeyboard(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeySpace)
	if !h.swOn(2) || !h.swOn(1) {
		t.Fatalf("Espaço alterna a linha atual: %v %v", h.swOn(1), h.swOn(2))
	}
	// Com o foco num switch clicado, as setas levam o Espaço junto.
	h.click("Switch 0004 Porta aberta")
	h.Key(0, ui.KeyUp)
	h.Key(0, ui.KeySpace)
	if !h.swOn(3) || !h.swOn(4) {
		t.Errorf("Espaço vai na linha atual: %v %v", h.swOn(3), h.swOn(4))
	}
	rev := h.a.doc.rev
	h.typeInto("Filtro", "a")
	h.Key(0, ui.KeySpace)
	if h.a.doc.rev != rev {
		t.Error("no filtro o Espaço não alterna")
	}
}

func TestSwitchBatchIsOneUndo(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.typeInto("Filtro", "0001")
	h.click("Ligar visíveis")
	h.Advance(time.Second)
	if h.a.doc.f.Dirty() {
		t.Error("ligar o que já está ligado não edita")
	}
	if ok, _ := h.a.doc.f.Undo(); ok {
		t.Error("e não cria passo de desfazer")
	}
	h.typeInto("Filtro", "000")
	h.click("Desligar visíveis")
	h.click("Ligar visíveis")
	h.Advance(time.Second)
	if !h.swOn(1) || !h.swOn(2) || !h.swOn(3) || !h.swOn(4) {
		t.Fatal("o lote não ligou tudo")
	}
	h.Key(ui.Cmd, ui.KeyZ)
	if h.swOn(1) || h.swOn(4) {
		t.Errorf("um desfazer volta o lote inteiro: %v %v", h.swOn(1), h.swOn(4))
	}
	h.typeInto("Filtro", "Porta")
	h.Advance(10 * time.Second) // os avisos dos lotes anteriores saem
	h.click("Ligar visíveis")
	h.Advance(time.Second)
	if h.swOn(1) || h.swOn(2) || !h.swOn(4) {
		t.Error("só o que o filtro mostra")
	}
	h.click("Desfazer esta ação")
	if h.swOn(4) {
		t.Error("o aviso desfaz o lote")
	}
}

func TestVariableEdit(t *testing.T) {
	path := swSave(t)
	h := openSwitches(t, path)
	h.click("Variáveis")
	h.swEnter(swChapter, "1.200")
	h.swEnter(swNickname, "0012")
	h.swEnter(swEmpty, "5")
	if h.swVar(1) != "1200" || h.swVar(2) != "0012" || h.swVar(3) != "5" {
		t.Fatalf("%q %q %q", h.swVar(1), h.swVar(2), h.swVar(3))
	}
	h.has("alterado")
	h.saveFile()
	// O save MV vem comprimido: o tipo é conferido pelo ensaio do próprio formato.
	doc := swDisk(t, path)
	if variableValue(doc, 1) != "1200" || !holdsText(doc, 2) || holdsText(doc, 1) || holdsText(doc, 3) {
		t.Error("o arquivo não guarda os valores com os tipos")
	}
	// Ctrl+Z, depois de aplicar, volta a valer para o save.
	h.Key(ui.Cmd, ui.KeyZ)
	if h.swVar(3) != "" {
		t.Errorf("%q", h.swVar(3))
	}
}

func TestVariableKeyboard(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.click("Variáveis")
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
	h.Key(ui.Cmd, ui.KeyA)
	h.Type("9")
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
	if h.swVar(1) != "9" {
		t.Fatalf("%q", h.swVar(1))
	}
	// Aplicado, o teclado volta para a lista.
	h.Key(0, ui.KeyDown)
	if h.a.doc.switches.current != 2 {
		t.Errorf("linha atual %d", h.a.doc.switches.current)
	}
}

// Um valor que o formato trocaria de tipo não entra, impede de salvar e a janela
// leva até ele.
func TestInvalidVariableBlocksSave(t *testing.T) {
	path := swSave(t)
	before := read(t, path)
	h := openSwitches(t, path)
	h.click("Variáveis")
	h.typeInto(swChapter, "doze")
	if !h.a.doc.unsaved() {
		t.Fatal("o digitado conta como não salvo")
	}
	h.click("Switches")
	h.Key(ui.Cmd, ui.Key1)
	h.saveFile()
	h.has("Guarda um número: digite só números.")
	v := &h.a.doc.switches
	if h.a.screen != switchesView || h.a.doc.switchTab() != save.SectionVariables || v.current != 1 {
		t.Errorf("a janela não foi até o campo: %v %v %d", h.a.screen, v.tab, v.current)
	}
	if string(read(t, path)) != string(before) || h.swVar(1) != "7" || h.a.doc.f.Dirty() {
		t.Error("nada deveria ter mudado")
	}
	h.typeInto(swChapter, "12")
	h.saveFile()
	if got := variableValue(swDisk(t, path), 1); got != "12" {
		t.Errorf("o Salvar aplica o digitado: %q", got)
	}
}

func TestTypedVariableIsNotLost(t *testing.T) {
	path := swSave(t)
	h := openSwitches(t, path)
	h.click("Variáveis")
	h.typeInto(swChapter, "33")
	h.typeInto("Filtro", "nada disso")
	if !slices.Equal(h.swRows(), []int{1}) {
		t.Errorf("a linha digitada fica sob qualquer filtro: %v", h.swRows())
	}
	h.typeInto("Filtro", "")
	h.Key(ui.Cmd, ui.Key1)
	h.typeGold("5")
	h.Key(ui.Cmd, ui.KeyZ)
	h.Key(ui.Cmd, ui.Key4)
	h.Advance(time.Second)
	if f := h.a.doc.switches.fields[1]; f == nil || f.text != "33" {
		t.Fatalf("uma edição alheia apagou o digitado: %+v", f)
	}
	// Uma edição no mesmo valor vale mais que o digitado.
	if err := h.a.doc.f.Edit(func(d save.Document) error { return d.SetVariable(1, "50") }); err != nil {
		t.Fatal(err)
	}
	h.a.doc.changed()
	h.Frame()
	if h.a.doc.typed() {
		t.Error("o digitado sobre um valor que mudou deve sair")
	}
	h.typeInto(swChapter, "44")
	h.Key(ui.Cmd, ui.Key1)
	h.saveFile()
	if got := variableValue(swDisk(t, path), 1); got != "44" {
		t.Errorf("Ctrl+S noutra tela aplica: %q", got)
	}
}

func TestVariablesAreReadOnlyWhenShown(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.Key(ui.Cmd, ui.Key1)
	v := &h.a.doc.switches
	switches, vars := v.switchStats.rev, v.varStats.rev
	h.typeGold("99")
	if h.a.doc.rev == 0 || v.switchStats.rev != switches || v.varStats.rev != vars {
		t.Error("uma edição noutra tela não deve reler switches nem variáveis")
	}
}

func TestCompositeVariableIsViewOnly(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.click("Variáveis")
	if err := h.Click("Valor de 0004 Composta"); err == nil {
		t.Error("um valor composto não tem campo")
	}
	v := &h.a.doc.switches
	v.current = 4
	h.Frame()
	h.has("Este valor só se edita na Árvore de dados.")
}

func TestRecalculatedVariableDoesNotPointToTheTree(t *testing.T) {
	h := openSwitches(t, "../../save/testdata/pgmmv/Resources/save/play_1.json")
	h.click("Variáveis")
	h.a.doc.switches.current = 6
	h.Frame()
	h.has("O jogo recalcula este valor: ele só pode ser visto.")
}

// Neste motor toda variável é decimal: 1.125 não é mil cento e vinte e cinco.
func TestDecimalVariableKeepsItsPoint(t *testing.T) {
	h := openSwitches(t, "../../save/testdata/pgmmv/Resources/save/play_1.json")
	h.click("Variáveis")
	for text, want := range map[string]string{"1.125": "1.125", " −2.500 ": "-2.500"} {
		h.swEnter("Valor de 2010 Vidas", text)
		if got := h.swVar(2010); got != want {
			t.Errorf("%q virou %q, esperava %q", text, got, want)
		}
	}
}

// Um save da Pixel Crushers é JSON: se tiver ouro ou variáveis, valem os limites do JSON.
func TestPixelCrushersNumbersFollowTheJSONRules(t *testing.T) {
	h := openSwitches(t, write(t, filepath.Join(t.TempDir(), "save_1.dat"),
		`{"m_version":1,"m_sceneName":"","m_list":[],"gold":5,"variables":[0,3]}`))
	if h.a.doc.engine != "Unity (Pixel Crushers)" || formatLimit(h.a.doc.engine) != formatLimit("JSON genérico") {
		t.Errorf("%s: ouro até %d", h.a.doc.engine, formatLimit(h.a.doc.engine))
	}
	for _, text := range []string{"1e999", "9007199254740993"} {
		if _, err := tryVariable(h.a.doc.f.Doc, h.a.doc.engine, 1, text); err == nil {
			t.Errorf("a variável aceitou %s", text)
		}
	}
}

func TestShowSwitchAndVariable(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.typeInto("Filtro", "Porta")
	h.click("Ligados")
	h.Key(ui.Cmd, ui.Key1)
	h.a.showSwitch(2)
	h.Frame()
	v := &h.a.doc.switches
	if h.a.screen != switchesView || v.filter != "" || v.current != 2 || !slices.Contains(h.swRows(), 2) {
		t.Errorf("%v %q %d %v", h.a.screen, v.filter, v.current, h.swRows())
	}
	h.typeInto("Filtro", "Porta")
	h.a.showSwitch(4)
	h.Frame()
	if v.filter != "Porta" {
		t.Error("o filtro que mostra a linha fica")
	}
	h.a.showVariable(2)
	h.Frame()
	if h.a.doc.switchTab() != save.SectionVariables || v.current != 2 || !slices.Contains(h.swRows(), 2) {
		t.Errorf("%d %v", v.current, h.swRows())
	}
}

func TestSwitchThumbSettles(t *testing.T) {
	h := openSwitches(t, swSave(t))
	h.SetPreferences(ui.Preferences{})
	h.click("Switch 0002 【実績】表示許可")
	h.click("Variáveis")
	h.atRest()
}

func TestEveryEngineKeepsSwitchesAndVariables(t *testing.T) {
	fixture := func(name string) func(*testing.T) string {
		return func(t *testing.T) string { return fixtureCopy(t, name) }
	}
	lsd := func(t *testing.T) string {
		data, err := os.ReadFile("../../save/testdata/Save01.lsd")
		if err != nil {
			t.Fatal(err)
		}
		return write(t, filepath.Join(t.TempDir(), "Save01.lsd"), string(data))
	}
	for _, c := range []struct {
		name           string
		open           func(*testing.T) string
		refused, given []string
		want           []string
	}{
		{"MV", fixture("file2.rpgsave"), []string{"abc", "007", "1e999999"}, []string{"-12", "1.5"}, []string{"-12", "1.5"}},
		{"MZ", fixture("sample.rmmzsave"), []string{"abc", "9007199254740993"}, []string{" 3.000 "}, []string{"3000"}},
		{"VX Ace", fixture("sample.rvdata2"), []string{"abc", "1,5", "1.5", "99999999999999999999"}, []string{"5000000000"}, []string{"5000000000"}},
		{"VX", fixture("sample.rvdata"), []string{"abc"}, []string{"-4"}, []string{"-4"}},
		{"XP", fixture("sample.rxdata"), []string{"abc"}, []string{"8"}, []string{"8"}},
		{"2000", lsd, []string{"abc", "1.5", "3000000000"}, []string{"-2147483648"}, []string{"-2147483648"}},
		{"JSON", fixture("sample.json"), []string{"abc"}, []string{"64"}, []string{"64"}},
		{"Smile", func(t *testing.T) string { return sgbSave(t, 0) }, []string{"abc", "1.5", "2147483648"}, []string{"1.500", "-2147483648"}, []string{"1500", "-2147483648"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := c.open(t)
			h := openSwitches(t, path)
			sw := h.a.doc.switchList()[0]
			h.Key(0, ui.KeyDown)
			h.Key(0, ui.KeySpace)
			h.click("Variáveis")
			// Uma variável que já guarda um número.
			i := slices.IndexFunc(h.a.doc.variableList(), func(v save.Variable) bool {
				return v.Value != "" && strings.Trim(v.Value, "-0123456789") == ""
			})
			if i < 0 {
				t.Fatalf("sem variável numérica: %v", h.a.doc.variableList())
			}
			x := h.a.doc.variableList()[i]
			label := "Valor de " + switchID(x.ID) + " " + x.Name
			for _, text := range c.refused {
				h.swEnter(label, text)
				if got := h.swVar(x.ID); got != x.Value {
					t.Errorf("%q entrou como %q", text, got)
				} else if h.a.doc.switches.fields[x.ID].problem == "" {
					t.Errorf("%q: sem o motivo", text)
				}
			}
			for n, text := range c.given {
				h.swEnter(label, text)
				if got := h.swVar(x.ID); got != c.want[n] {
					t.Errorf("%q: %q, problema %+v", text, got, h.a.doc.switches.fields[x.ID])
				}
			}
			h.saveFile()
			doc := swDisk(t, path)
			if got := variableValue(doc, x.ID); got != c.want[len(c.want)-1] {
				t.Errorf("no arquivo: %q (%s)", got, h.a.notice)
			}
			if got := doc.Switches()[0].Value; got == sw.Value {
				t.Error("o switch não foi gravado")
			}
		})
	}
}

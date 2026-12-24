package native

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

func openTree(t *testing.T, path string) *harness {
	t.Helper()
	h := openFile(t, path)
	h.Key(ui.Cmd, ui.Key5)
	h.deliver() // o original foi lido
	if h.a.screen != treeView {
		t.Fatalf("a árvore não abriu: %q", h.Texts())
	}
	return h
}

// treeValue é o que o save guarda no caminho.
func treeValue(t *testing.T, doc save.Document, path ...string) string {
	t.Helper()
	nodes, err := doc.(save.Tree).Children(path[:len(path)-1])
	if err != nil {
		t.Fatal(err)
	}
	i := childIndex(nodes, path[len(path)-1])
	if i < 0 {
		t.Fatalf("não há %v", path)
	}
	return nodes[i].Value
}

func treeDisk(t *testing.T, file string, path ...string) string {
	t.Helper()
	f, err := save.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	return treeValue(t, f.Doc, path...)
}

func (h *harness) selected() string { return strings.Join(h.a.doc.nodes.sel, ".") }

// pick seleciona o nó como a busca faz.
func (h *harness) pick(path ...string) {
	h.a.showNode(path)
	h.Frame()
	h.Frame()
}

func (h *harness) typeValue(text string) {
	h.t.Helper()
	h.click("Valor")
	h.Key(ui.Cmd, ui.KeyA)
	h.Type(text)
}

func TestTreeKeyboardEditsAValue(t *testing.T) {
	path := mvSave(t, true)
	h := openTree(t, path)
	h.has("raiz", "system", "party", "actors", "3 chaves")
	// system, party: a segunda linha abaixo da raiz.
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyRight)
	h.Key(0, ui.KeyRight)
	if h.selected() != "party._gold" {
		t.Fatalf("as setas levaram a %q", h.selected())
	}
	h.has("12480", "Número (inteiro)", "Valor original", "Mesmo tipo do original")
	h.Key(0, ui.KeyEnter)
	h.Key(ui.Cmd, ui.KeyA)
	h.Type("500")
	if got := h.a.doc.nodes.pending(); len(got) != 1 || got[0].text != "500" {
		t.Fatalf("o Enter não levou ao campo: %q", h.Texts())
	}
	h.Key(ui.Cmd, ui.KeyEnter)
	if h.a.doc.gold != 500 || h.a.doc.nodes.typed() || !h.a.doc.f.CanUndo() {
		t.Fatalf("Ctrl+Enter não aplicou: %d", h.a.doc.gold)
	}
	h.has("12480") // o original não acompanha a edição
	h.Key(ui.Cmd, ui.KeyS)
	if got := treeDisk(t, path, "party", "_gold"); got != "500" {
		t.Errorf("no disco: %s", got)
	}
	// Esc volta à árvore, onde Esquerda vai ao pai e o fecha.
	h.Key(0, ui.KeyEscape)
	h.Key(0, ui.KeyLeft)
	h.Key(0, ui.KeyLeft)
	if h.selected() != "party" || h.HasText("_gold") {
		t.Errorf("Esquerda: %q %q", h.selected(), h.Texts())
	}
	h.Key(0, ui.KeyHome)
	if h.selected() != "" {
		t.Errorf("Home: %q", h.selected())
	}
	h.Key(0, ui.KeyEnd)
	if h.selected() != "actors" {
		t.Errorf("End: %q", h.selected())
	}
	h.atRest()
}

func TestTreeClickOpensAndSelects(t *testing.T) {
	h := openTree(t, mvSave(t, false))
	h.click("Abrir party")
	h.has("_gold", "_steps", "_actors")
	h.click("Nó party._steps")
	if h.selected() != "party._steps" {
		t.Fatalf("seleção: %q", h.selected())
	}
	h.click("Ir para party")
	if h.selected() != "party" {
		t.Errorf("o caminho leva ao nó: %q", h.selected())
	}
	h.has("Objetos e listas não são editados aqui", "6 chaves")
	h.click("Fechar party")
	if h.HasText("_steps") {
		t.Errorf("não fechou: %q", h.Texts())
	}
}

// Um valor digitado fica no nó dele, vale como não salvo, e o Salvar aplica todos
// num passo só.
func TestTreeDraftsStayPerNodeAndSaveTogether(t *testing.T) {
	path := mvSave(t, false)
	h := openTree(t, path)
	h.pick("party", "_gold")
	h.typeValue("7")
	h.pick("party", "_steps")
	h.typeValue("9")
	h.pick("party", "_gold")
	h.has("Alterações não salvas")
	if h.a.doc.f.Dirty() || len(h.a.doc.nodes.pending()) != 2 {
		t.Fatalf("digitar não edita: %v", h.a.doc.f.Dirty())
	}
	h.click("Valor por aplicar em party._steps")
	// Uma edição de outro valor não leva o que foi digitado; a do mesmo leva.
	h.a.setGold(100)
	h.Frame()
	if got := h.a.doc.nodes.pending(); len(got) != 1 || got[0].text != "9" {
		t.Fatalf("depois de mudar o ouro: %v", got)
	}
	h.a.undo()
	h.Frame()
	h.pick("party", "_gold")
	h.typeValue("7")
	h.Key(ui.Cmd, ui.KeyS)
	if g, s := treeDisk(t, path, "party", "_gold"), treeDisk(t, path, "party", "_steps"); g != "7" || s != "9" {
		t.Fatalf("no disco: %s %s", g, s)
	}
	h.a.undo()
	if h.a.doc.gold != 12480 || treeValue(t, h.a.doc.f.Doc, "party", "_steps") != "48215" || h.a.doc.f.CanUndo() {
		t.Error("o Salvar fez mais de um passo de desfazer")
	}
}

// O XML do Adventure Creator guarda 1 em um campo decimal: o tipo mostrado precisa dizer
// que ele aceita 1.5, e digitar de novo o valor mostrado não é uma edição.
func TestTreeShowsAWholeDecimalAsDecimal(t *testing.T) {
	const original = "XML<SaveData><mainData><timeScale>1</timeScale><currentPlayerID>1</currentPlayerID></mainData></SaveData>"
	path := write(t, filepath.Join(t.TempDir(), "jogo_0.save"), original)
	h := openTree(t, path)
	h.pick("principal", "mainData", "currentPlayerID")
	h.has("Número (inteiro)")
	h.pick("principal", "mainData", "timeScale")
	h.has("Número (decimal)", "1.0")
	h.typeValue("1.0")
	if h.a.doc.nodes.typed() {
		t.Error("o valor original digitado de novo ficou por aplicar")
	}
	for _, value := range []string{"1", "1.5", "2"} {
		h.typeValue(value)
		h.Key(ui.Cmd, ui.KeyS)
		if got, want := string(read(t, path)), strings.Replace(original, "<timeScale>1<", "<timeScale>"+value+"<", 1); got != want {
			t.Errorf("%s gravado como %s", value, got)
		}
		if value == "1" && h.a.doc.f.CanUndo() {
			t.Error("1 no lugar de 1.0 contou como edição")
		}
	}
}

// No Adventure Creator, o texto de uma lista e os itens dela são o mesmo dado, e "40 (2)"
// é o segundo 40 do texto atual: com os dois por aplicar, não dá para saber qual vale.
func TestTreeListTextAndItemDoNotMix(t *testing.T) {
	const original = `{"mainData":{"inventoryData":"40:1|12:3|40:2|40:4"}}||{"sceneNumber":2}`
	whole := []string{"principal", "mainData", "inventoryData"}
	item := []string{"principal", "mainData", "inventoryData (lista)", "40 (2)"}
	const clash = "foram mudados juntos"
	for _, c := range []struct {
		name        string
		first, last []string
	}{{"item por último", whole, item}, {"texto por último", item, whole}} {
		for _, text := range []string{"12:3|40:2|40:4", "12:3"} { // a chave passa a ser de outro item, ou some
			for _, key := range []ui.Key{ui.KeyS, ui.KeyEnter} {
				path := write(t, filepath.Join(t.TempDir(), "jogo_0.save"), original)
				h := openTree(t, path)
				typed := map[string]string{strings.Join(whole, "."): text, strings.Join(item, "."): "77"}
				for _, at := range [][]string{c.first, c.last} {
					h.pick(at...)
					if h.HasText(clash) {
						t.Fatalf("%s: só selecionar o outro já mostrou o aviso", c.name)
					}
					h.typeValue(typed[strings.Join(at, ".")])
				}
				h.Key(ui.Cmd, key)
				h.Frame()
				if h.a.doc.f.CanUndo() || string(read(t, path)) != original {
					t.Fatalf("%s, %q: um dos dois foi aplicado", c.name, text)
				}
				if len(h.a.doc.nodes.pending()) != 2 {
					t.Fatalf("%s, %q: o que foi digitado se perdeu", c.name, text)
				}
				for _, at := range [][]string{whole, item} {
					h.pick(at...)
					h.has(clash)
				}
				// Sem um dos dois, o outro volta a valer.
				h.pick(whole...)
				h.click("Reverter")
				h.pick(item...)
				if h.HasText(clash) {
					t.Fatalf("%s: o aviso continuou", c.name)
				}
				h.Key(ui.Cmd, ui.KeyS)
				if got := treeDisk(t, path, whole...); got != "40:1|12:3|40:77|40:4" {
					t.Errorf("%s: no disco: %s", c.name, got)
				}
			}
		}
	}
	// Dois itens da mesma lista não mudam de lugar e são aplicados juntos.
	path := write(t, filepath.Join(t.TempDir(), "jogo_0.save"), original)
	h := openTree(t, path)
	h.pick(item...)
	h.typeValue("77")
	h.pick("principal", "mainData", "inventoryData (lista)", "12")
	h.typeValue("8")
	h.Key(ui.Cmd, ui.KeyS)
	if got := treeDisk(t, path, whole...); got != "40:1|12:8|40:77|40:4" {
		t.Errorf("no disco: %s", got)
	}
}

// Desfazer ou refazer a edição do texto troca o item de cada chave: o que foi digitado
// em um não pode ir para o outro, nem quando os dois têm o mesmo valor.
func TestTreeItemDraftStaysOnItsItem(t *testing.T) {
	const (
		body  = `{"mainData":{"inventoryData":"%s"}}||{"sceneNumber":2}`
		start = "40:2:a|12:3:b|40:2:c"
	)
	whole := []string{"principal", "mainData", "inventoryData"}
	item := func(key string) []string { return []string{"principal", "mainData", "inventoryData (lista)", key} }
	apply := func(h *harness, path []string, value string) {
		h.pick(path...)
		h.typeValue(value)
		h.Key(ui.Cmd, ui.KeyEnter)
	}
	undo, redo := (*app).undo, (*app).redo
	for _, c := range []struct {
		name, applied string
		before, after []func(*app) // em volta de digitar 77 no item 40
		want          string
	}{
		{"desfazer", "12:3:b|40:2:c", nil, []func(*app){undo}, start},
		{"refazer", "12:3:b|40:2:c", []func(*app){undo}, []func(*app){redo}, "12:3:b|40:2:c"},
		// As chaves não mudam, mas o primeiro 40 passa a ser outro.
		{"mesmas chaves", "40:2:c|12:3:b|40:2:a", nil, []func(*app){undo}, start},
	} {
		path := write(t, filepath.Join(t.TempDir(), "jogo_0.save"), fmt.Sprintf(body, start))
		h := openTree(t, path)
		apply(h, whole, c.applied)
		for _, do := range c.before {
			do(h.a)
		}
		h.pick(item("40")...)
		h.typeValue("77")
		for _, do := range c.after {
			do(h.a)
		}
		h.Frame()
		if h.a.doc.nodes.typed() {
			t.Errorf("%s: o valor digitado ficou em outro item", c.name)
		}
		h.Key(ui.Cmd, ui.KeyS)
		if got := treeDisk(t, path, whole...); got != c.want {
			t.Errorf("%s: no disco: %s", c.name, got)
		}
	}

	// Desfazer a edição de outro item não tira nenhum do lugar.
	path := write(t, filepath.Join(t.TempDir(), "jogo_0.save"), fmt.Sprintf(body, start))
	h := openTree(t, path)
	apply(h, item("12"), "9")
	h.pick(item("40 (2)")...)
	h.typeValue("77")
	h.a.undo()
	h.Frame()
	h.Key(ui.Cmd, ui.KeyS)
	if got := treeDisk(t, path, whole...); got != "40:2:a|12:3:b|40:77:c" {
		t.Errorf("item vizinho: no disco: %s", got)
	}
}

func TestTreeOriginalOfAMovedItem(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), "jogo_0.save"), `{"mainData":{"inventoryData":"40:1|12:3|40:2"}}||{"sceneNumber":2}`)
	h := openTree(t, path)
	item := []string{"principal", "mainData", "inventoryData (lista)", "40"}
	h.pick(item...)
	h.typeValue("7")
	h.Key(ui.Cmd, ui.KeyEnter)
	h.has("Valor original")
	h.pick("principal", "mainData", "inventoryData")
	h.has("Valor original")
	h.typeValue("12:3|40:2")
	h.Key(ui.Cmd, ui.KeyEnter)
	h.pick(item...)
	if h.HasText("Valor original") {
		t.Error("mostrou o valor original de outro item")
	}
}

func TestTreeInvalidValueBlocksSaving(t *testing.T) {
	path := mvSave(t, false)
	original := read(t, path)
	h := openTree(t, path)
	h.pick("party", "_steps")
	h.typeValue("muitos")
	h.has(`não é um número`)
	h.Key(ui.Cmd, ui.KeyEnter)
	h.click("Ir para raiz")
	h.click("Fechar raiz")
	h.Key(ui.Cmd, ui.Key1)
	h.Key(ui.Cmd, ui.KeyS)
	if h.a.screen != treeView || h.selected() != "party._steps" {
		t.Fatalf("o Salvar não levou ao valor: %v %q", h.a.screen, h.selected())
	}
	h.Frame()
	h.has(`não é um número`, "muitos")
	if !h.Focused("Valor") {
		t.Error("o foco não foi para o campo")
	}
	if h.a.doc.f.CanUndo() || !bytes.Equal(read(t, path), original) {
		t.Error("o valor inválido mudou o save")
	}
	h.click("Reverter")
	if h.a.doc.unsaved() || h.HasText("muitos") {
		t.Error("Reverter não descartou o digitado")
	}
}

func TestTreeKeepsStringsExactly(t *testing.T) {
	const text = "  olá\r\n\tfim\x01 "
	body, err := json.Marshal(map[string]any{"nota": text, "n": 1})
	if err != nil {
		t.Fatal(err)
	}
	path := write(t, filepath.Join(t.TempDir(), "dados.json"), string(body))
	h := openTree(t, path)
	h.pick("nota")
	h.has("caracteres de controle")
	if h.a.doc.unsaved() {
		t.Fatal("mostrar o texto já o mudou")
	}
	h.click("Valor")
	h.Key(ui.Cmd, ui.KeyA)
	h.Key(0, ui.KeyRight)
	h.Type("x\n ")
	h.Key(ui.Cmd, ui.KeyS)
	if got := treeDisk(t, path, "nota"); got != text+"x\n " {
		t.Errorf("gravado: %q", got)
	}
}

func TestTreeBoolAndViewOnly(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), "dados.json"), `{"ligado":false,"nada":null}`)
	h := openTree(t, path)
	h.pick("nada")
	h.has("Um valor nulo não diz que tipo o jogo espera")
	if h.HasText("Valor original") == false {
		t.Errorf("%q", h.Texts())
	}
	if _, ok := h.Find("Valor"); ok {
		t.Error("null não tem campo")
	}
	h.pick("ligado")
	h.click("Valor")
	h.click("Aplicar valor")
	if got := treeValue(t, h.a.doc.f.Doc, "ligado"); got != "true" {
		t.Errorf("a chave não ligou: %s", got)
	}
}

// Depois de salvar, o arquivo já não guarda o original: ele tem de ter sido lido
// antes.
func TestTreeOriginalSurvivesSaveBeforeFirstVisit(t *testing.T) {
	path := mvSave(t, false)
	h := openFile(t, path)
	h.typeGold("100")
	h.Key(ui.Cmd, ui.KeyS)
	h.Key(ui.Cmd, ui.Key5)
	h.deliver()
	h.pick("party", "_gold")
	h.has("Valor original", "12480")
}

func TestTreeSelectionFallsBackToParent(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), "dados.json"), `{"party":{"gold":1,"_items":{}},"items":{}}`)
	h := openTree(t, path)
	err := h.a.doc.f.Edit(func(d save.Document) error { return d.SetItem("items", "3", 2) })
	if err != nil {
		t.Fatal(err)
	}
	h.a.doc.changed()
	h.pick("items", "3")
	if h.selected() != "items.3" {
		t.Fatalf("seleção: %q", h.selected())
	}
	h.a.undo()
	h.Frame()
	if h.selected() != "items" {
		t.Errorf("o nó sumiu: %q", h.selected())
	}
}

func bigSave(t testing.TB, items int) string {
	var b strings.Builder
	b.WriteString(`{"gold":1,"list":[`)
	for i := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":%d,"name":"item %d","note":"%s"}`, i, i, strings.Repeat("x", 160))
	}
	b.WriteString(`]}`)
	path := filepath.Join(t.TempDir(), "grande.json")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTreeHugeArray(t *testing.T) {
	const items = 100_000
	path := bigSave(t, items)
	begin := time.Now()
	h := openTree(t, path)
	t.Logf("abrir o save e a árvore: %v", time.Since(begin))
	begin = time.Now()
	h.pick("list")
	h.Key(0, ui.KeyRight)
	t.Logf("abrir a lista: %v", time.Since(begin))
	if n := len(h.a.doc.nodes.rows); n != 3+treePage+1 {
		t.Fatalf("linhas: %d", n)
	}
	h.Key(0, ui.KeyEnd)
	h.Key(0, ui.KeyEnter)
	if h.selected() != "list."+strconv.Itoa(treePage) {
		t.Errorf("carregar mais: %q", h.selected())
	}
	begin = time.Now()
	h.pick("list", strconv.Itoa(items-1), "name")
	for range 20 {
		h.Wheel(500, 400, 0, -300)
	}
	t.Logf("ir ao último e rolar: %v", time.Since(begin))
	h.has("item 99999")
	if h.selected() != "list.99999.name" {
		t.Errorf("seleção: %q", h.selected())
	}
	begin = time.Now()
	h.typeValue("novo")
	h.Key(ui.Cmd, ui.KeyEnter)
	t.Logf("digitar e aplicar: %v", time.Since(begin))
	begin = time.Now()
	for range 20 {
		h.Frame()
	}
	t.Logf("20 quadros parados: %v", time.Since(begin))
	h.atRest()
}

// CheckNode tem de recusar exatamente o que SetNode recusa, sem mudar o save.
func TestTreeCheckNodeAgreesWithSetNode(t *testing.T) {
	files := []string{"../../save/testdata/easysave.es3", "../../save/testdata/gamemaker.ini"}
	for _, pattern := range []string{"../../save/testdata/gvas/*", "../../save/testdata/nrbf/*", "../../save/testdata/visionaire/*", "../../save/testdata/adventurecreator/*", "../../godot/testdata/*"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	files = append(files, mvSave(t, false))
	values := []string{"", "0", " 12 ", "-1", "1.5", "300", "70000", "3000000000", "1e400", "true", "abc", "a", "a\nb", `a\`,
		`"'`, "2024-12-31T23:59:59", "1.02:03:04", "00112233-4455-6677-8899-AABBCCDDEEFF", "nul\x00", strings.Repeat("n", 1100)}
	checked := map[string]bool{}
	for _, name := range files {
		f, err := save.Open(name)
		if err != nil {
			continue
		}
		tree, ok := f.Doc.(save.Tree)
		if !ok {
			continue
		}
		var walk func(path []string)
		seen := 0
		walk = func(path []string) {
			nodes, err := tree.Children(path)
			if err != nil {
				return
			}
			for _, n := range nodes {
				at := append(slices.Clone(path), n.Key)
				if container(n) {
					walk(at)
					continue
				}
				if !editable(n) || seen >= 40 {
					continue
				}
				seen++
				checked[f.Doc.Engine()] = true
				for _, v := range values {
					before, _ := f.Doc.Bytes()
					want := tree.CheckNode(at, v)
					if after, _ := f.Doc.Bytes(); !bytes.Equal(before, after) {
						t.Fatalf("%s %v: CheckNode mudou o save com %q", name, at, v)
					}
					got := f.Edit(func(save.Document) error { return tree.SetNode(at, v) })
					// Só o que aparece ao reler o arquivo alterado escapa da conferência.
					if got != nil && strings.Contains(got.Error(), "modo como o arquivo é lido") {
						got = nil
					}
					if (want == nil) != (got == nil) {
						t.Errorf("%s %v %q: CheckNode=%v SetNode=%v", name, at, v, want, got)
					}
					if _, err := f.Undo(); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		walk(nil)
	}
	if len(checked) < 5 {
		t.Errorf("poucos formatos conferidos: %v", checked)
	}
}

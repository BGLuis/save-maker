package native

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/egoist/mygo/ui"
)

// invSave cria um save MV com itens, armas e um banco com um item que ele não tem.
func invSave(t *testing.T) string {
	t.Helper()
	path := mvSave(t, true)
	data := filepath.Join(filepath.Dir(filepath.Dir(path)), "data")
	write(t, filepath.Join(data, "Items.json"), `[null,
{"id":1,"name":"Poção","description":"Recupera \\C[2]500\\C[0] HP."},
{"id":2,"name":"Éter","description":"Recupera MP."},
{"id":3,"name":"Antídoto","description":"Cura veneno."}]`)
	return write(t, path, strings.Replace(mvBody, `"_items":{},"_weapons":{}`, `"_items":{"1":5,"2":9},"_weapons":{"1":1}`, 1))
}

func openInventory(t *testing.T, path string) *harness {
	t.Helper()
	h := openFile(t, path)
	h.Key(ui.Cmd, ui.Key3)
	h.Advance(time.Second)
	if h.a.screen != inventoryView {
		t.Fatalf("o inventário não abriu: %q", h.Texts())
	}
	return h
}

func (h *harness) qty(id string) int { return h.a.doc.owned[gamedb.Items][id] }

func (h *harness) ids() []string {
	var out []string
	for _, r := range h.a.doc.inv.rows {
		out = append(out, r.id)
	}
	return out
}

func (h *harness) typeInto(label, text string) {
	h.t.Helper()
	h.click(label)
	h.Key(ui.Cmd, ui.KeyA)
	h.Type(text)
}

func TestInventoryShowsSave(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.has("Inventário", "Itens", "Armas", "Armaduras", "001", "Poção", "Recupera 500 HP.", "002", "Éter",
		"mostrando 2 de 2 itens", "Completar com BD", "Adicionar item")
	h.atRest()
	h.click("Armaduras")
	h.has("O save não tem nada em Armaduras.")
	h.click("Itens")
	h.typeInto("Filtro", "ETER")
	if !slices.Equal(h.ids(), []string{"2"}) {
		t.Errorf("o filtro ignora maiúsculas e acentos: %v", h.ids())
	}
	h.typeInto("Filtro", "001")
	if !slices.Equal(h.ids(), []string{"1"}) {
		t.Errorf("o filtro acha pelo ID: %v", h.ids())
	}
	h.typeInto("Filtro", "nada disso")
	h.has("Nada bate com o filtro.")
}

func TestCompleteFromDatabaseDoesNotEdit(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.click("Completar com BD")
	h.Advance(time.Second)
	h.has("Antídoto", "não possui")
	if h.a.doc.f.Dirty() || h.a.doc.unsaved() {
		t.Error("listar o banco não muda o save")
	}
	h.atRest()
}

// Nada some nem muda de lugar sob o ponteiro, mesmo ordenando por quantidade.
func TestRowsStayPut(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.click("Ordenar por QUANTIDADE")
	if !slices.Equal(h.ids(), []string{"1", "2"}) {
		t.Fatalf("%v", h.ids())
	}
	for range 5 {
		h.click("Menos Poção")
	}
	h.Advance(time.Second)
	h.has("Poção", "não possui", "alterado · era 5")
	if h.qty("1") != 0 || !slices.Equal(h.ids(), []string{"1", "2"}) {
		t.Errorf("a linha zerada fica: %d %v", h.qty("1"), h.ids())
	}
	rev := h.a.doc.rev
	h.click("Menos Poção") // desabilitado em zero
	if h.a.doc.rev != rev {
		t.Error("menos em zero não edita")
	}
	for range 20 {
		h.click("Mais Poção")
	}
	if !slices.Equal(h.ids(), []string{"1", "2"}) {
		t.Errorf("a linha mudou de lugar: %v", h.ids())
	}
	h.click("Ordenar por QUANTIDADE")
	h.click("Ordenar por QUANTIDADE")
	if !slices.Equal(h.ids(), []string{"2", "1"}) {
		t.Errorf("trocar a ordem reordena: %v", h.ids())
	}
}

func TestSelectionAndBatchEdit(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.click("Selecionar Poção")
	h.has("1 selecionado")
	h.typeInto("Filtro", "er")
	if len(h.a.doc.selection()) != 0 {
		t.Error("o filtro limpa a seleção")
	}
	h.click("Selecionar tudo")
	h.click("Definir ×99")
	h.Advance(time.Second)
	if h.qty("2") != 99 || h.qty("1") != 5 {
		t.Errorf("só o que o filtro mostra: %d %d", h.qty("1"), h.qty("2"))
	}
	h.typeInto("Filtro", "")
	h.Advance(10 * time.Second) // o aviso da primeira ação sai
	h.click("Selecionar tudo")
	h.click("Remover")
	h.Advance(time.Second)
	if h.qty("1") != 0 || h.qty("2") != 0 {
		t.Fatalf("%d %d", h.qty("1"), h.qty("2"))
	}
	h.click("Desfazer esta ação")
	if h.qty("1") != 5 || h.qty("2") != 99 {
		t.Errorf("o lote é um desfazer só: %d %d", h.qty("1"), h.qty("2"))
	}
	h.click("Selecionar tudo") // tudo já marcado: desmarca
	h.click("Selecionar Éter")
	h.click("Definir quantidade…")
	h.Advance(time.Second)
	h.Type("7")
	h.Key(0, ui.KeyEnter)
	if h.qty("2") != 7 {
		t.Errorf("%d %q", h.qty("2"), h.a.doc.inv.panelErr)
	}
}

func TestTypedQuantityIsNotLost(t *testing.T) {
	path := invSave(t)
	original := read(t, path)
	h := openInventory(t, path)
	h.typeInto("Quantidade de Poção", "42")
	if h.qty("1") != 5 || !h.a.doc.unsaved() {
		t.Fatalf("digitado conta como alteração: %d", h.qty("1"))
	}
	h.has("Alterações não salvas")
	// Outra edição, outra aba e outra tela não o perdem.
	h.click("Mais Éter")
	h.click("Armas")
	h.Key(ui.Cmd, ui.Key1)
	h.typeInto("Ouro", "777")
	h.Key(ui.Cmd, ui.Key3)
	h.click("Itens")
	h.click("Mais Éter")
	if h.a.doc.fields[itemKey(gamedb.Items, "1")].text != "42" || h.a.doc.draft != "777" {
		t.Fatalf("perdeu o digitado: %q %q", h.a.doc.fields[itemKey(gamedb.Items, "1")].text, h.a.doc.draft)
	}
	if !bytes.Equal(read(t, path), original) {
		t.Fatal("gravou sem pedir")
	}
	h.click("Salvar")
	h.Frame()
	if h.qty("1") != 42 || h.a.doc.gold != 777 || h.a.doc.unsaved() {
		t.Fatalf("salvar aplica: %d %d", h.qty("1"), h.a.doc.gold)
	}
	h.click("Desfazer")
	if h.qty("1") != 5 || h.a.doc.gold != 12480 {
		t.Errorf("o que Salvar aplicou é uma edição: %d %d", h.qty("1"), h.a.doc.gold)
	}
}

func TestInvalidQuantityBlocksSaving(t *testing.T) {
	path := invSave(t)
	original := read(t, path)
	h := openInventory(t, path)
	h.click("Mais Éter")
	h.typeInto("Quantidade de Poção", "abc")
	h.click("Armas")
	h.Key(ui.Cmd, ui.Key1)
	h.Key(ui.Cmd, ui.KeyS)
	h.Advance(time.Second)
	h.has("Digite um número inteiro")
	if h.a.screen != inventoryView || h.a.doc.kind() != gamedb.Items {
		t.Errorf("a janela vai até o erro: %v", h.a.screen)
	}
	if !bytes.Equal(read(t, path), original) || h.qty("1") != 5 {
		t.Error("um valor inválido não grava nada")
	}
}

func TestEnterAppliesQuantity(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.typeInto("Quantidade de Poção", "1.000")
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
	if h.qty("1") != 1000 || h.a.doc.typed() {
		t.Fatalf("%d", h.qty("1"))
	}
	h.Key(ui.Cmd, ui.KeyZ)
	if h.qty("1") != 5 {
		t.Errorf("Ctrl+Z vale para o save depois do Enter: %d", h.qty("1"))
	}
	h.atRest()
}

func TestAddItem(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.click("Adicionar item")
	h.Advance(time.Second)
	h.Type("abc")
	h.click("Adicionar")
	h.has("Digite o ID: um número de 1 a 1.048.576.")
	h.typeInto("Campo ID do item", "3")
	h.has("Antídoto")
	h.click("Adicionar")
	h.Advance(time.Second)
	if h.qty("3") != 1 || h.a.doc.inv.adding || !slices.Equal(h.ids(), []string{"1", "2", "3"}) {
		t.Fatalf("%d %v %q", h.qty("3"), h.ids(), h.a.doc.inv.panelErr)
	}
	h.click("Desfazer esta ação")
	h.Advance(time.Second)
	if h.qty("3") != 0 || !slices.Equal(h.ids(), []string{"1", "2", "3"}) {
		t.Errorf("desfeito, a linha fica: %d %v", h.qty("3"), h.ids())
	}
}

func TestLSDQuantityLimit(t *testing.T) {
	data, err := os.ReadFile("../../../tests/fixtures/sample.lsd")
	if err != nil {
		t.Fatal(err)
	}
	h := openInventory(t, write(t, filepath.Join(t.TempDir(), "Save01.lsd"), string(data)))
	if h.HasText("Armas") {
		t.Error("o 2000/2003 não tem abas de armas")
	}
	h.click("Adicionar item")
	h.Advance(time.Second)
	h.Type("40000")
	h.click("Adicionar")
	h.has("de 1 a 32.767")
	h.typeInto("Campo ID do item", "200")
	h.typeInto("Campo Quantidade", "100")
	h.click("Adicionar")
	h.has("o máximo é 99")
	h.typeInto("Campo Quantidade", "99")
	h.click("Adicionar")
	h.Advance(time.Second)
	if h.qty("200") != 99 {
		t.Fatalf("%d %q", h.qty("200"), h.a.doc.inv.panelErr)
	}
	h.typeInto("Filtro", "200")
	name := h.a.doc.inv.rows[0].name
	rev := h.a.doc.rev
	h.click("Mais " + name)
	h.Advance(time.Second)
	if h.qty("200") != 99 || h.a.doc.rev != rev {
		t.Errorf("no limite não muda: %d", h.qty("200"))
	}
	h.typeInto("Quantidade de "+name, "256")
	h.Key(0, ui.KeyEnter)
	h.has("o máximo é 99")
	if h.qty("200") != 99 {
		t.Errorf("truncou: %d", h.qty("200"))
	}
	for engine, want := range map[string]int{"RPG Maker 2000/2003": 99, "RPG Maker VX Ace": 1<<31 - 1, "Wolf RPG Editor": 1<<31 - 1} {
		if got := itemLimit(engine); got != want {
			t.Errorf("%s: %d", engine, got)
		}
	}
	if maxItemID("Wolf RPG Editor") != 0 {
		t.Error("no Wolf não se cria item")
	}
}

// O item tirado do save sai da lista ao trocar de aba; com um valor inválido
// digitado nele, a janela ainda tem de mostrar o que impede de salvar.
func TestInvalidQuantityStaysReachable(t *testing.T) {
	h := openInventory(t, invSave(t))
	h.click("Completar com BD")
	h.typeInto("Quantidade de Antídoto", "abc")
	h.click("Completar com BD")
	h.click("Armas")
	h.Key(ui.Cmd, ui.KeyS)
	h.Advance(time.Second)
	h.has("Antídoto")
	h.has("Digite um número inteiro")
	h.typeInto("Quantidade de Antídoto", "2")
	h.Key(ui.Cmd, ui.KeyS)
	h.Advance(time.Second)
	if h.qty("3") != 2 || h.a.doc.unsaved() {
		t.Errorf("corrigido, tem de salvar: %d", h.qty("3"))
	}
}

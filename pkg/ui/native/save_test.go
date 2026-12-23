package native

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const mvBody = `{"system":{"_framesOnSave":3139620},
"party":{"_gold":12480,"_steps":48215,"_actors":[1,2],"_items":{},"_weapons":{},"_armors":{}},
"actors":{"_data":[null,
{"_actorId":1,"_name":"Himeno Iroha","_level":12,"_classId":1,"_hp":20,"_mp":5,"_paramPlus":[0,0,0,0,0,0,0,0]},
{"_actorId":2,"_name":"Lírio","_level":9,"_classId":1,"_hp":100,"_mp":1,"_paramPlus":[0,0,0,0,0,0,0,0]},
{"_actorId":3,"_name":"Sai","_level":3,"_classId":1,"_hp":1,"_mp":1,"_paramPlus":[0,0,0,0,0,0,0,0]}]}}`

// mvSave cria um save MV; com database, o jogo dele tem o banco ao lado.
func mvSave(t *testing.T, database bool) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Academia")
	if database {
		curve := "[0"
		for range 99 {
			curve += ",200"
		}
		curve += "]"
		data := filepath.Join(root, "www", "data")
		write(t, filepath.Join(data, "System.json"), `{"gameTitle":"Academia dos Sonhos","currencyUnit":"G","switches":[""],"variables":[""]}`)
		write(t, filepath.Join(data, "Classes.json"), `[null,{"id":1,"name":"Aluna","params":[`+curve+`,`+curve+`]}]`)
		write(t, filepath.Join(data, "Items.json"), `[null,{"id":1,"name":"Poção"},{"id":2,"name":"Éter"}]`)
		write(t, filepath.Join(data, "Weapons.json"), `[null,{"id":1,"name":"Espada"}]`)
		write(t, filepath.Join(data, "Armors.json"), `[null,{"id":1,"name":"Escudo"}]`)
	}
	return write(t, filepath.Join(root, "www", "save", "file1.rpgsave"), mvBody)
}

// openFile solta o save na janela e espera a visão geral assentar.
func openFile(t *testing.T, path string) *harness {
	t.Helper()
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.drop(path)
	h.Advance(time.Second)
	if h.a.screen != saveView {
		t.Fatalf("o save não abriu: %q", h.Texts())
	}
	return h
}

// answer faz as próximas perguntas receberem choice e guarda o que foi perguntado.
func (h *harness) answer(choice int) *[]string {
	asked := new([]string)
	h.a.message = func(o mygo.MessageOptions) (int, error) {
		*asked = append(*asked, o.Message)
		return choice, nil
	}
	return asked
}

func (h *harness) typeGold(text string) {
	h.t.Helper()
	h.click("Ouro")
	h.Key(ui.Cmd, ui.KeyA)
	h.Type(text)
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
}

func gold(t *testing.T, path string) int {
	t.Helper()
	f, err := save.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := f.Doc.Gold()
	return n
}

func TestEditGoldAndSave(t *testing.T) {
	path := mvSave(t, true)
	original := read(t, path)
	h := openFile(t, path)
	h.has("Visão geral", "Ouro do grupo", "12.480", "G", "14h 32m 07s", "48.215", "2 de 3",
		"Himeno Iroha", "HI", "Nível 12", "20 / 200", "Curar o grupo",
		"Adiciona os 2 itens do banco × 99", "Adiciona 1 arma do banco × 1", "file1.rpgsave")
	if h.HasText("Alterações não salvas") {
		t.Error("nada mudou ainda")
	}
	h.typeGold("20.000")
	h.has("20.000", "+7.520 desde o carregamento", "Alterações não salvas")
	if got := gold(t, path); got != 12480 {
		t.Errorf("editar não grava: %d", got)
	}
	// O Ctrl+S vale logo depois do Enter, sem clicar fora do campo.
	h.Key(ui.Cmd, ui.KeyS)
	h.deliverSlots()
	if got := gold(t, path); got != 20000 {
		t.Errorf("gravado: %d", got)
	}
	if !bytes.Equal(read(t, path+".bak"), original) {
		t.Error("o .bak não é o original")
	}
	if h.HasText("Alterações não salvas") {
		t.Error("o selo sai depois de gravar")
	}
	h.atRest()
}

// deliverSlots entrega a releitura dos saves do jogo aberto.
func (h *harness) deliverSlots() {
	h.t.Helper()
	h.Frame()
	h.read()
}

func TestUndoRedo(t *testing.T) {
	h := openFile(t, mvSave(t, true))
	h.typeGold("100")
	h.Key(ui.Cmd, ui.KeyZ)
	h.Advance(time.Second)
	if h.a.doc.gold != 12480 || h.a.doc.f.Dirty() {
		t.Errorf("Ctrl+Z: %d", h.a.doc.gold)
	}
	h.Key(ui.Cmd, ui.KeyY)
	if h.a.doc.gold != 100 {
		t.Errorf("Ctrl+Y: %d", h.a.doc.gold)
	}
	h.click("Desfazer")
	h.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if h.a.doc.gold != 100 {
		t.Errorf("Ctrl+Shift+Z: %d", h.a.doc.gold)
	}
	h.click("Desfazer")
	h.click("Refazer")
	if h.a.doc.gold != 100 {
		t.Errorf("botões: %d", h.a.doc.gold)
	}
}

// Ctrl+Z num campo que está sendo digitado desfaz a digitação, não o save.
func TestTextFieldKeepsItsUndo(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	h.typeGold("100")
	h.click("Ouro")
	h.Type("5")
	h.Key(ui.Cmd, ui.KeyZ)
	if h.a.doc.gold != 100 {
		t.Errorf("o save foi desfeito: %d", h.a.doc.gold)
	}
}

func TestInvalidGoldChangesNothing(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	for text, message := range map[string]string{
		"abc": "Digite um número inteiro", "-5": "Digite um número inteiro", "1.2.3": "Digite um número inteiro",
		"": "Digite um número inteiro", "99999999999999999999": "não cabe no save",
	} {
		h.typeGold(text)
		h.has(message)
		if h.a.doc.gold != 12480 || h.a.doc.f.Dirty() {
			t.Errorf("%q mudou o save: %d", text, h.a.doc.gold)
		}
	}
	h.typeGold("123456789") // acima do máximo do motor, mas cabe
	if h.a.doc.gold != 123456789 || h.HasText("Digite um número inteiro") {
		t.Errorf("%d %q", h.a.doc.gold, h.a.doc.problem)
	}
}

func TestGoldLimits(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	h.click("Máximo · 99.999.999")
	h.Advance(time.Second)
	rev := h.a.doc.rev
	h.click("+10 mil")
	h.Advance(time.Second)
	if h.a.doc.gold != 99999999 || h.a.doc.rev != rev {
		t.Errorf("no limite a soma não muda nada: %d", h.a.doc.gold)
	}
	h.click("Zerar")
	h.click("+1 milhão")
	if h.a.doc.gold != 1_000_000 {
		t.Errorf("%d", h.a.doc.gold)
	}
	h.typeGold("99999000")
	h.click("+100 mil")
	if h.a.doc.gold != 99999999 {
		t.Errorf("a soma para no máximo: %d", h.a.doc.gold)
	}
	h.atRest()
	for engine, want := range map[string]int{
		"RPG Maker XP": 9_999_999, "RPG Maker VX": 9_999_999, "RPG Maker 2000/2003": 999_999,
		"RPG Maker VX Ace": 99_999_999, "RPG Maker MZ": 99_999_999, "Wolf RPG": 0, "JSON genérico": 0,
	} {
		if got := maxGold(engine); got != want {
			t.Errorf("%s: %d", engine, got)
		}
	}
}

func TestQuickActionsOfferUndo(t *testing.T) {
	h := openFile(t, mvSave(t, true))
	hp := func() int { v, _ := h.a.doc.party[0].Stat("hp"); return v }
	h.click("Curar o grupo")
	h.Advance(time.Second)
	if hp() != 200 {
		t.Fatalf("não curou: %d", hp())
	}
	// Sem nada para mudar, não se oferece desfazer a edição anterior.
	h.click("Curar o grupo")
	h.Advance(time.Second)
	h.has("Nada mudou: já estava assim.")
	h.click("Desfazer esta ação")
	if hp() != 20 {
		t.Errorf("o Desfazer do aviso: %d", hp())
	}
}

func TestQuickActionFailureChangesNothing(t *testing.T) {
	h := openFile(t, mvSave(t, false)) // sem banco, o HP máximo não é conhecido
	h.click("Curar o grupo")
	h.Advance(time.Second)
	h.has("o HP máximo não é conhecido", "Adiciona os itens conhecidos × 99")
	if h.a.doc.f.Dirty() || h.a.doc.f.CanUndo() {
		t.Error("a ação que falhou mudou o save")
	}
}

func TestSaveWithoutGoldOrParty(t *testing.T) {
	h := openFile(t, write(t, filepath.Join(t.TempDir(), "dados.json"), `{"nome":"x"}`))
	h.has("dados.json", "Este formato não mostra o ouro do grupo.", "Campanha", "Salvo em")
	for _, absent := range []string{"Ouro do grupo", "Aplicar", "Grupo atual", "Tempo de jogo", "Heróis no grupo", "Curar o grupo"} {
		if h.HasText(absent) {
			t.Errorf("sobrou %q", absent)
		}
	}
	h.atRest()
}

func TestUnsavedChangesAreAskedAbout(t *testing.T) {
	for name, c := range map[string]struct {
		choice         int
		fail, switched bool
		saved          int
	}{
		"salvar":          {choice: saveChoice, switched: true, saved: 100},
		"descartar":       {choice: discardChoice, switched: true, saved: 12480},
		"cancelar":        {choice: cancelChoice, saved: 12480},
		"falha ao gravar": {choice: saveChoice, fail: true, saved: 12480},
	} {
		t.Run(name, func(t *testing.T) {
			path, other := mvSave(t, false), mvSave(t, false)
			h := openFile(t, path)
			h.typeGold("100")
			asked := h.answer(c.choice)
			if c.fail {
				// Uma pasta no lugar do .bak impede a gravação.
				if err := os.MkdirAll(filepath.Join(path+".bak", "x"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			h.drop(other)
			h.Advance(time.Second)
			if len(*asked) != 1 {
				t.Fatalf("perguntas: %v", *asked)
			}
			want := path
			if c.switched {
				want = other
			}
			if h.a.doc.f.Path != want || h.a.doc.f.Dirty() == c.switched {
				t.Errorf("aberto: %s sujo=%v", h.a.doc.f.Path, h.a.doc.f.Dirty())
			}
			if got := gold(t, path); got != c.saved {
				t.Errorf("no disco: %d", got)
			}
			if c.fail {
				h.has("Não consegui salvar")
			}
			h.atRest()
		})
	}
}

func TestReopeningTheSameSaveKeepsEdits(t *testing.T) {
	path := mvSave(t, false)
	h := openFile(t, path)
	h.typeGold("100")
	asked := h.answer(discardChoice)
	h.click("Biblioteca")
	h.drop(path)
	if h.a.screen != saveView || h.a.doc.gold != 100 || len(*asked) != 0 {
		t.Errorf("%v %d %v", h.a.screen, h.a.doc.gold, *asked)
	}
}

func TestClosingAsksFirst(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	quit := 0
	mayClose := func() bool { return h.a.mayClose(func() { quit++ }) }
	if !mayClose() {
		t.Error("sem alterações a janela fecha")
	}
	h.typeGold("100")
	for _, choice := range []int{cancelChoice, discardChoice} {
		quit = 0
		h.answer(choice)
		if mayClose() {
			t.Fatal("fechou sem perguntar")
		}
		h.deliver()
		if want := map[int]int{discardChoice: 1}[choice]; quit != want {
			t.Errorf("resposta %d: saiu %d vezes", choice, quit)
		}
	}
	// Com um trabalho em andamento, confirmar a saída ainda pergunta pelo save.
	h.a.job.state = working
	quit = 0
	asked := h.answer(1) // "Sair mesmo assim" e, depois, "Descartar"
	mayClose()
	h.deliver()
	h.deliver()
	if quit != 1 || len(*asked) != 2 {
		t.Errorf("saiu %d vezes, perguntou %v", quit, *asked)
	}
	h.a.job.state = ready
	quit = 0
	h.a.message = func(mygo.MessageOptions) (int, error) { return 0, errors.New("sem diálogo") }
	mayClose()
	h.deliver()
	if quit != 0 || !h.a.doc.f.Dirty() {
		t.Error("sem resposta a janela não pode fechar")
	}
}

func TestShortcutsChangeScreen(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	h.Key(ui.Cmd, ui.Key0)
	h.read()
	h.has("1 jogo · 1 save", "file1.rpgsave")
	h.Key(ui.Cmd, ui.Key1)
	h.has("Ouro do grupo")
	h.atRest()
}

func TestExport(t *testing.T) {
	path := mvSave(t, false)
	h := openFile(t, path)
	out := filepath.Join(t.TempDir(), "x.json")
	for _, target := range []string{out, path} {
		h.a.saveDialog = func(string, string) (string, error) { return target, nil }
		h.click("Exportar JSON")
		h.deliver()
	}
	if !bytes.Contains(read(t, out), []byte(`"_gold"`)) {
		t.Error("o JSON não saiu")
	}
	if string(read(t, path)) != mvBody {
		t.Error("exportar por cima do próprio save o destruiria")
	}
	h.has("este é o próprio save")
}

func TestGameListsItsSaves(t *testing.T) {
	root := filepath.Dir(filepath.Dir(filepath.Dir(mvSave(t, true))))
	write(t, filepath.Join(root, "www", "js", "rpg_core.js"), "x")
	h := gameScreen(t, root)
	h.has("Saves deste jogo", "file1.rpgsave", "Escolha um save abaixo.")
	h.click("file1.rpgsave")
	h.finish()
	h.Advance(time.Second)
	h.has("Ouro do grupo", "JOGO", "SAVE ABERTO")
	h.typeGold("1")
	h.Key(ui.Cmd, ui.KeyS)
	h.deliverSlots()
	h.click("Resumo")
	h.has("Editado", "Aberto agora")
	h.atRest()
}

func TestMotionSettles(t *testing.T) {
	h := openFile(t, mvSave(t, true))
	h.SetPreferences(ui.Preferences{})
	h.click("+10 mil")
	h.atRest()
	h.click("Salvar")
	h.atRest()
	h.click("Biblioteca")
	h.atRest()
}

func TestTypedGoldIsNotLost(t *testing.T) {
	path := mvSave(t, false)
	h := openFile(t, path)
	typed := func(text string) {
		h.click("Ouro")
		h.Key(ui.Cmd, ui.KeyA)
		h.Type(text)
	}
	typed("abc")
	h.Key(ui.Cmd, ui.KeyS)
	h.has("Digite um número inteiro, de zero para cima.")
	if got := gold(t, path); got != 12480 {
		t.Errorf("gravou um valor inválido: %d", got)
	}
	typed("700")
	h.answer(cancelChoice)
	if h.a.mayClose(func() {}) {
		t.Fatal("fechou sem perguntar pelo valor digitado")
	}
	h.deliver()
	h.Key(ui.Cmd, ui.KeyS)
	if got := gold(t, path); got != 700 {
		t.Errorf("no disco: %d", got)
	}
}

// Desistir da troca devolve o save aberto à edição.
func TestLeavingHalfwayKeepsTheSaveEditable(t *testing.T) {
	h := openFile(t, mvSave(t, false))
	h.drop(mvSave(t, false))
	if h.a.next == nil {
		t.Fatal("o save novo deveria esperar a mordida")
	}
	h.click("Biblioteca")
	h.click("Visão geral")
	h.typeGold("100")
	if h.a.doc.gold != 100 {
		t.Errorf("a edição foi ignorada: %d", h.a.doc.gold)
	}
}

// Quem clica várias vezes seguidas não pode ver o botão sair de baixo do ponteiro.
func TestGoldButtonsStayInPlace(t *testing.T) {
	for _, size := range [][2]int{{860, 560}, {1120, 740}, {1440, 900}} {
		h := start(t, nil, t.TempDir(), size[0], size[1])
		h.a.open(mvSave(t, true))
		h.finish()
		h.Advance(time.Second)
		before, _ := h.Find("+10 mil")
		h.click("Máximo · 99.999.999")
		h.Advance(time.Second)
		if after, ok := h.Find("+10 mil"); !ok || after != before {
			t.Errorf("%v: o botão foi de %v para %v", size, before, after)
		}
	}
}

func TestCtrlOPicksAFile(t *testing.T) {
	path := mvSave(t, true)
	h := start(t, nil, t.TempDir(), 1440, 900)
	h.a.fileDialog = func() (string, error) { return path, nil }
	h.Key(ui.Cmd, ui.KeyO)
	h.deliver()
	h.finish()
	h.Advance(time.Second)
	if h.a.doc == nil || h.a.doc.f.Path != path {
		t.Fatalf("o save escolhido não abriu: %q", h.Texts())
	}
}

// Um formato sem os dados de RPG não pode oferecer telas que não editam nada.
func TestTreeOnlySaveHidesRPGScreens(t *testing.T) {
	data := read(t, "../../godot/testdata/config.cfg")
	path := filepath.Join(t.TempDir(), "config.cfg")
	write(t, path, string(data))
	h := openFile(t, path)
	h.has("Árvore de dados")
	for _, label := range []string{"Personagens", "Inventário", "Switches & variáveis"} {
		if h.HasText(label) {
			t.Errorf("%q aparece sem ter o que editar", label)
		}
	}
	h.Key(ui.Cmd, ui.Key2)
	if h.a.screen == charactersView {
		t.Error("Ctrl+2 abriu uma tela que o save não tem")
	}
}

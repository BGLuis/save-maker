package native

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

func openCharacters(t *testing.T, path string) *harness {
	t.Helper()
	h := openFile(t, path)
	h.Key(ui.Cmd, ui.Key2)
	h.Advance(time.Second)
	if h.a.screen != charactersView {
		t.Fatalf("a tela de personagens não abriu: %q", h.Texts())
	}
	return h
}

func (h *harness) stat(hero, key string) int {
	return h.a.doc.stats[fieldKey{hero: hero, id: key}]
}

func savedStat(t *testing.T, path, hero, key string) int {
	t.Helper()
	f, err := save.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range f.Doc.Actors() {
		if a.ID == hero {
			v, ok := a.Stat(key)
			if !ok {
				t.Fatalf("%s sem %s", hero, key)
			}
			return v
		}
	}
	t.Fatalf("herói %s sumiu", hero)
	return 0
}

func (h *harness) enter(label, text string) {
	h.t.Helper()
	h.typeInto(label, text)
	h.Key(0, ui.KeyEnter)
	h.Advance(time.Second)
}

func (h *harness) saveFile() {
	h.t.Helper()
	h.Key(ui.Cmd, ui.KeyS)
	h.Advance(time.Second)
}

func TestCharactersShowSave(t *testing.T) {
	h := openCharacters(t, mvSave(t, true))
	h.has("Personagens", "Heróis", "2 no grupo · 3 no save", "NO GRUPO", "FORA DO GRUPO", "Himeno Iroha", "Lírio", "Sai",
		"Recursos", "máximo sem equipamento", "Atributos", "Bônus gravado no save", "total sem equipamento", "total 200",
		"Mudar o nível leva a EXP ao mínimo dele na curva da classe.")
	h.atRest()
	h.typeInto("Filtrar heróis", "lirio")
	h.has("Lírio")
	h.typeInto("Filtrar heróis", "ninguém")
	h.has("Nenhum herói bate com o filtro.")
}

func TestHeroSurvivesScreensAndArrows(t *testing.T) {
	h := openCharacters(t, mvSave(t, true))
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyDown)
	if h.a.doc.chars.hero != "3" {
		t.Fatalf("setas: %q", h.a.doc.chars.hero)
	}
	h.Key(0, ui.KeyUp)
	h.click("Mais Nível")
	h.Key(ui.Cmd, ui.KeyZ)
	h.Key(ui.Cmd, ui.Key1)
	h.Key(ui.Cmd, ui.Key2)
	if h.a.doc.chars.hero != "2" {
		t.Errorf("o herói escolhido se perdeu: %q", h.a.doc.chars.hero)
	}
}

func TestTypedStatIsNotLost(t *testing.T) {
	path := mvSave(t, true)
	original := read(t, path)
	h := openCharacters(t, path)
	h.typeInto("Campo HP atual", "150")
	if h.stat("1", "hp") != 20 || !h.a.doc.unsaved() {
		t.Fatal("digitado conta como alteração")
	}
	h.click("Herói Lírio")
	h.click("Mais Nível")
	h.Key(ui.Cmd, ui.Key1)
	h.Key(ui.Cmd, ui.Key2)
	if got := h.a.doc.fields[fieldKey{hero: "1", id: "hp"}].text; got != "150" || !bytes.Equal(read(t, path), original) {
		t.Fatalf("perdeu o digitado ou gravou sem pedir: %q", got)
	}
	h.saveFile()
	if savedStat(t, path, "1", "hp") != 150 || savedStat(t, path, "2", "level") != 10 {
		t.Error("salvar aplica tudo")
	}
}

func TestStatErrorIsReachableUnderFilter(t *testing.T) {
	path := mvSave(t, true)
	original := read(t, path)
	h := openCharacters(t, path)
	h.typeInto("Campo Bônus ataque", "abc")
	h.click("Herói Lírio")
	h.typeInto("Filtrar heróis", "lír")
	h.has("Himeno Iroha") // quem tem valor digitado continua na lista
	h.Key(ui.Cmd, ui.Key1)
	h.saveFile()
	if h.a.screen != charactersView || h.a.doc.chars.hero != "1" || h.a.doc.chars.filter != "" {
		t.Errorf("a janela vai até o erro: %v %q %q", h.a.screen, h.a.doc.chars.hero, h.a.doc.chars.filter)
	}
	h.has("Digite um número inteiro.")
	if !bytes.Equal(read(t, path), original) {
		t.Error("um valor inválido não grava nada")
	}
}

func TestStatLimits(t *testing.T) {
	path := mvSave(t, true)
	h := openCharacters(t, path)
	h.enter("Campo Bônus ataque", "-30")
	if h.stat("1", "atk_plus") != -30 {
		t.Fatalf("bônus aceita negativo: %d", h.stat("1", "atk_plus"))
	}
	h.click("Menos Bônus ataque")
	if h.stat("1", "atk_plus") != -31 {
		t.Errorf("%d", h.stat("1", "atk_plus"))
	}
	// O MV cortaria o nível em 1..999 sem avisar.
	h.enter("Campo Nível", "1000")
	h.has("o máximo é 999")
	h.enter("Campo Nível", "0")
	h.has("O mínimo é 1.")
	if h.stat("1", "level") != 12 {
		t.Errorf("cortou o nível: %d", h.stat("1", "level"))
	}
	h.enter("Campo Nível", "999")
	rev := h.a.doc.rev
	h.click("Mais Nível")
	if h.a.doc.rev != rev {
		t.Error("no limite não muda")
	}
	h.enter("Campo HP atual", "-1")
	h.has("de zero para cima")
}

// O máximo calculado pela classe não limita: o equipamento pode aumentá-lo.
func TestComputedMaximumDoesNotLimit(t *testing.T) {
	path := mvSave(t, true)
	h := openCharacters(t, path)
	h.enter("Campo HP atual", "5000")
	if h.stat("1", "hp") != 5000 {
		t.Fatalf("%d", h.stat("1", "hp"))
	}
}

func TestStoredMaximumLimits(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), "save.json"),
		`{"gold":1,"actors":[{"id":1,"name":"Ana","hp":50,"max_hp":100,"level":3}]}`)
	h := openCharacters(t, path)
	h.has("Valores atuais não podem exceder o máximo", "só o nível muda.")
	h.enter("Campo HP atual", "150")
	h.has("Acima do máximo (100).")
	if h.stat("1", "hp") != 50 {
		t.Fatalf("%d", h.stat("1", "hp"))
	}
	original := read(t, path)
	h.saveFile()
	if !bytes.Equal(read(t, path), original) {
		t.Error("não grava acima do máximo")
	}
	// Os dois digitados juntos valem juntos.
	h.typeInto("Campo HP máximo", "200")
	h.saveFile()
	if savedStat(t, path, "1", "hp") != 150 || savedStat(t, path, "1", "max_hp") != 200 {
		t.Errorf("%s", read(t, path))
	}
	h.enter("Campo HP máximo", "10")
	h.has("Abaixo do valor atual (150).")
}

func TestHeroActionsAreOneUndo(t *testing.T) {
	h := openCharacters(t, mvSave(t, true))
	h.click("Herói Lírio")
	h.click("Curar")
	h.Advance(time.Second)
	if h.stat("2", "hp") != 200 || h.stat("2", "mp") != 200 || h.stat("1", "hp") != 20 {
		t.Fatalf("só o herói aberto: %d %d", h.stat("2", "hp"), h.stat("1", "hp"))
	}
	h.click("Desfazer esta ação")
	h.Advance(time.Second)
	if h.stat("2", "hp") != 100 || h.stat("2", "mp") != 1 || h.a.doc.f.CanUndo() {
		t.Error("um desfazer por ação")
	}
	h.click("Maximizar atributos")
	h.Advance(time.Second)
	if h.stat("2", "atk_plus") != 999 || h.stat("1", "atk_plus") != 0 {
		t.Errorf("%d %d", h.stat("2", "atk_plus"), h.stat("1", "atk_plus"))
	}
	h.has("era 0 · total")
}

// fixtureCopy copia um save de tests/fixtures com o banco do jogo ao lado.
func fixtureCopy(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../../tests/fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return write(t, filepath.Join(t.TempDir(), name), string(data))
}

// sgbSave cria um save do Smile Game Builder com um personagem, dois switches, duas
// variáveis e, antes do dinheiro, a palavra before.
func sgbSave(t *testing.T, before int32) string {
	t.Helper()
	var hero, party, system []byte
	put := func(to *[]byte, values ...int32) {
		for _, v := range values {
			*to = binary.LittleEndian.AppendUint32(*to, uint32(v))
		}
	}
	block := func(to *[]byte, data []byte) {
		put(to, int32(len(data)))
		*to = append(*to, data...)
	}
	hero = make([]byte, 16)
	put(&hero, 1, 30, 20, 30, 20)
	put(&party, 1)
	block(&party, hero)
	put(&party, before, 0, 500)
	block(&system, []byte{1, 0})
	put(&system, 2, 0, 7)
	out := []byte("YUKRDATA")
	put(&out, 1)
	block(&out, party)
	block(&out, system)
	block(&out, nil)
	return write(t, filepath.Join(t.TempDir(), "Save_00.sgs"), string(out))
}

// Sem a posição do dinheiro, a janela não pode mostrar zero nem um campo para ele.
func TestSmileGameBuilderWithoutMoney(t *testing.T) {
	for before, has := range map[int32]bool{0: true, 1: false} {
		h := openFile(t, sgbSave(t, before))
		if h.a.doc.hasGold != has || len(h.a.doc.party) != 1 {
			t.Errorf("%d antes: dinheiro %v, grupo %+v", before, h.a.doc.hasGold, h.a.doc.party)
		}
	}
}

func TestEveryEngineKeepsAnEditedStat(t *testing.T) {
	// Os fixtures de LSD e JSON não têm heróis: o LSD usa o save do liblcf e o
	// JSON ganha um herói.
	lsd := func(t *testing.T) string {
		data, err := os.ReadFile("../../save/testdata/Save01.lsd")
		if err != nil {
			t.Fatal(err)
		}
		return write(t, filepath.Join(t.TempDir(), "Save01.lsd"), string(data))
	}
	generic := func(t *testing.T) string {
		path := fixtureCopy(t, "sample.json")
		body := strings.Replace(string(read(t, path)), "{", `{"actors":[{"id":1,"name":"Ana","atk":5}],`, 1)
		return write(t, path, body)
	}
	fixture := func(name string) func(*testing.T) string {
		return func(t *testing.T) string { return fixtureCopy(t, name) }
	}
	for _, c := range []struct {
		name, hero, label, key, value string
		open                          func(*testing.T) string
		want                          int
	}{
		{"MV", "1", "Bônus ataque", "atk_plus", "7", fixture("file2.rpgsave"), 7},
		{"MZ", "1", "Bônus ataque", "atk_plus", "-7", fixture("sample.rmmzsave"), -7},
		{"VX Ace", "1", "Ataque", "atk", "70", fixture("sample.rvdata2"), 70},
		{"VX", "1", "Ataque", "atk", "70", fixture("sample.rvdata"), 70},
		{"XP", "1", "HP atual", "hp", "120", fixture("sample.rxdata"), 120},
		{"2000", "3", "Bônus ataque", "atk_plus", "-12", lsd, -12},
		{"JSON", "1", "Ataque", "atk", "70", generic, 70},
		{"Smile", "1", "HP máximo", "maxhp", "2147483647", func(t *testing.T) string { return sgbSave(t, 0) }, 2147483647},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := c.open(t)
			h := openCharacters(t, path)
			h.click("Herói " + h.heroName(c.hero))
			h.enter("Campo "+c.label, c.value)
			h.saveFile()
			if got := savedStat(t, path, c.hero, c.key); got != c.want {
				t.Errorf("%s = %d: %q", c.key, got, h.a.notice)
			}
		})
	}
}

func (h *harness) heroName(id string) string {
	for _, a := range h.a.doc.actors {
		if a.ID == id {
			return a.Name
		}
	}
	h.t.Fatalf("sem o herói %s", id)
	return ""
}

// No XP e no VX a EXP só acompanha o nível se o save traz a tabela dela.
func TestLevelNoteFollowsTheSave(t *testing.T) {
	h := openCharacters(t, fixtureCopy(t, "sample.rxdata"))
	h.has("O save não guarda a EXP deste herói: só o nível muda.")
}

// O LSD não guarda atributos com o mesmo limite de um byte dos itens.
func TestLSDStatRange(t *testing.T) {
	a := &app{doc: &openSave{engine: "RPG Maker 2000/2003"}}
	for key, want := range map[string][2]int{"level": {1, 1<<31 - 1}, "hp": {0, 1<<31 - 1}, "atk_plus": {-1 << 31, 1<<31 - 1}} {
		if lo, hi := a.doc.limits(fieldKey{hero: "1", id: key}); lo != want[0] || hi != want[1] {
			t.Errorf("%s: %d %d", key, lo, hi)
		}
	}
}

func TestCharactersRestAfterMoving(t *testing.T) {
	h := openCharacters(t, mvSave(t, true))
	h.SetPreferences(ui.Preferences{})
	h.click("Herói Lírio")
	h.click("Mais Nível")
	h.click("Curar")
	h.Advance(10 * time.Second)
	h.atRest()
}

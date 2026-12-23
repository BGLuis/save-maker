package save

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// treeDoc é um formato só de árvore, como os dos motores gerais: usa o JSON como
// arquivo e trata a chave "raw" como dado que o leitor não conhece.
type treeDoc struct {
	TreeOnly
	*jsonDoc
}

func (d treeDoc) Children(path []string) ([]Node, error) {
	nodes, err := d.jsonDoc.Children(path)
	for i := range nodes {
		nodes[i].ReadOnly = nodes[i].Key == "raw"
	}
	return nodes, err
}

func (d treeDoc) SetNode(path []string, value string) error {
	if len(path) > 0 && path[len(path)-1] == "raw" {
		return ErrUnsupported
	}
	return d.jsonDoc.SetNode(path, value)
}

const treeText = `{"player":{"name":"Ana","hp":12.5,"alive":true,"slots":[1,{"id":7}],"raw":"00ff"},"none":null,"empty":{}}`

func openTree(t *testing.T) *File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "save.json")
	if err := os.WriteFile(path, []byte(treeText), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	f.Doc = treeDoc{jsonDoc: f.Doc.(*genericDoc).jsonDoc}
	return f
}

func nodeAt(t *testing.T, f *File, path ...string) Node {
	t.Helper()
	nodes, err := f.Doc.(Tree).Children(path[:len(path)-1])
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if n.Key == path[len(path)-1] {
			return n
		}
	}
	t.Fatalf("nó %v não existe", path)
	return Node{}
}

func TestTreeDocEditUndoRedo(t *testing.T) {
	f := openTree(t)
	set := func(value string, path ...string) error {
		return f.Edit(func(d Document) error { return d.(Tree).SetNode(path, value) })
	}
	id := []string{"player", "slots", "1", "id"}
	if err := set("42", id...); err != nil {
		t.Fatal(err)
	}
	if n := nodeAt(t, f, id...); n.Value != "42" || !f.Dirty() {
		t.Errorf("após editar: %+v", n)
	}
	f.Undo()
	if n := nodeAt(t, f, id...); n.Value != "7" || f.Dirty() {
		t.Errorf("após desfazer: %+v", n)
	}
	f.Redo()
	if n := nodeAt(t, f, id...); n.Value != "42" || !f.Dirty() {
		t.Errorf("após refazer: %+v", n)
	}
	if n := nodeAt(t, f, "player", "raw"); !n.ReadOnly || set("11", "player", "raw") == nil {
		t.Error("dado preservado sem interpretar não pode ser editado")
	}
	f = saveAndReopen(t, f)
	if n := nodeAt(t, f, id...); n.Value != "42" {
		t.Errorf("após reabrir: %+v", n)
	}
}

// Sem erro, a interface anunciaria uma edição que não aconteceu.
func TestTreeDocRefusesRPGEdits(t *testing.T) {
	d := openTree(t).Doc
	for name, err := range map[string]error{
		"ouro": d.SetGold(1), "personagem": d.SetActor("1", "hp", 1), "item": d.SetItem(gamedb.Items, "1", 1),
		"switch": d.SetSwitch(1, true), "variável": d.SetVariable(1, "1"),
	} {
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestExportTreeDocHasEveryValue(t *testing.T) {
	out := openTree(t).Export()
	v, err := ojson.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"format":"tree","engine":"JSON genérico","data":` + treeText + `}`
	if got := string(ojson.Marshal(v)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, err := Import(out, "none"); err == nil {
		t.Error("a árvore exportada não guarda o formato do arquivo e não pode virar um save")
	}
}

// Formatos binários têm números que o JSON não representa.
func TestExportNumberOutsideJSON(t *testing.T) {
	if got := treeJSON(nil, nil, Node{Kind: "number", Value: "NaN"}); got != "NaN" {
		t.Errorf("got %v", got)
	}
}

// Seção vazia aceita itens novos e precisa aparecer; só some a que o formato não
// tem como editar.
func TestMissingSections(t *testing.T) {
	all := TreeOnly{}.Missing()
	for _, c := range []struct {
		name, data string
		want       []Section
	}{
		{"MV sem itens", `{"party":{"_gold":1}}`, nil},
		{"genérico só com a árvore", `{"money":5}`, all},
		{"genérico com listas vazias", `{"items":{},"weapons":{},"armors":{},"actors":[],"switches":[],"variables":{}}`, nil},
		{"genérico com itens em vetor", `{"items":[1],"_weapons":{"1":1},"variables":[0,1]}`, []Section{SectionItems, SectionArmors, SectionParty, SectionSwitches}},
	} {
		d, err := Decode("a.json", []byte(c.data), &gamedb.DB{})
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Missing(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, esperava %v", c.name, got, c.want)
		}
	}
	// No RPG Maker 2000 e 2003, armas e armaduras são itens.
	if got := mustOpen(t, "testdata/Save01.lsd").Doc.Missing(); !reflect.DeepEqual(got, []Section{SectionWeapons, SectionArmors}) {
		t.Errorf("LSD: %v", got)
	}
}

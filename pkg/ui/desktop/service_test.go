package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"reflect"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
)

func service(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	data, err := os.ReadFile("../../../tests/fixtures/file2.rpgsave")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Aventura", "www", "save", "file2.rpgsave")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, data, 0o644)
	lib, err := library.Load(filepath.Join(dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewService(lib, path), path
}

func TestEditSaveAndReopen(t *testing.T) {
	s, path := service(t)
	if _, err := s.SetGold(1); err == nil {
		t.Error("editar sem save aberto deveria falhar")
	}
	if s.Initial() != path || s.Initial() != "" {
		t.Error("o caminho inicial só pode ser entregue uma vez")
	}
	if _, err := s.Open(path, false); err != nil {
		t.Fatal(err)
	}
	st, err := s.SetGold(4321)
	if err != nil || st.Gold != 4321 || !st.Dirty || !st.CanUndo {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := s.Open(path, false); err == nil {
		t.Error("abrir outro save não pode descartar alterações sem confirmação")
	}
	if st, err = s.Save(); err != nil || st.Dirty || s.dirty() {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err = s.Open(path, false); err != nil || st.Gold != 4321 {
		t.Fatalf("%+v %v", st, err)
	}
	if lib := s.Library(); len(lib.Recent) != 1 || lib.Games[0].Title != "Aventura" {
		t.Errorf("%+v", lib)
	}
}

type jsonTree struct {
	save.Document
	save.Tree
}

// treeDoc é um formato só de árvore: TreeOnly encobre os dados de RPG do JSON.
type treeDoc struct {
	save.TreeOnly
	jsonTree
}

func TestTreeOnlyDocumentHidesRPGSections(t *testing.T) {
	s, _ := service(t)
	path := filepath.Join(t.TempDir(), "save.json")
	os.WriteFile(path, []byte(`{"gold":5,"player":{"hp":12}}`), 0o644)
	if _, err := s.Open(path, false); err != nil {
		t.Fatal(err)
	}
	s.file.Doc = treeDoc{jsonTree: jsonTree{s.file.Doc, s.file.Doc.(save.Tree)}}
	st := s.Current()
	want := []save.Section{"items", "weapons", "armors", "party", "switches", "variables"}
	if !reflect.DeepEqual(st.Missing, want) || !st.HasTree || st.HasGold {
		t.Errorf("%+v", st)
	}
	// A página esconde a seção pelo id; com outro nome ela continuaria aparecendo.
	js, _ := distFS.ReadFile("dist/app.js")
	for _, id := range want {
		if !strings.Contains(string(js), "['"+string(id)+"', '") {
			t.Errorf("app.js não tem a seção %q", id)
		}
	}
	if st, err := s.SetNode([]string{"player", "hp"}, "99"); err != nil || !st.Dirty {
		t.Fatalf("%+v %v", st, err)
	}
	if nodes, err := s.Children([]string{"player"}); err != nil || nodes[0].Value != "99" {
		t.Errorf("%+v %v", nodes, err)
	}
}

func TestMVShowsEverySection(t *testing.T) {
	s, path := service(t)
	st, err := s.Open(path, false)
	if err != nil || len(st.Missing) > 0 || !st.HasTree || !st.HasGold {
		t.Errorf("%+v %v", st, err)
	}
}

// A página chama os métodos pelo nome; um erro de digitação só apareceria ao
// clicar.
func TestPageCallsExistingMethods(t *testing.T) {
	js, err := distFS.ReadFile("dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	calls := regexp.MustCompile(`(?:call|travel)\('(\w+)'`).FindAllSubmatch(js, -1)
	if len(calls) < 20 {
		t.Fatalf("só %d chamadas encontradas", len(calls))
	}
	typ := reflect.TypeFor[*Service]()
	for _, c := range calls {
		if _, ok := typ.MethodByName(string(c[1])); !ok {
			t.Errorf("app.js chama Maker.%s, que não existe", c[1])
		}
	}
}

package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"reflect"

	"github.com/BGLuis/save-maker/pkg/library"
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

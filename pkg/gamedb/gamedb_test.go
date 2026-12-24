package gamedb

import (
	"path/filepath"
	"testing"
)

func TestDiscoverNextToSave(t *testing.T) {
	for _, save := range []string{"../../save/file2.rpgsave", "../../tests/fixtures/file2.rpgsave"} {
		path, _ := filepath.Abs(save)
		db := Discover(path)
		if !db.Loaded() {
			t.Errorf("%s: banco não encontrado", save)
			continue
		}
		if got := db.ItemName(Items, 116); got != "[System] Refresh Menu Sprite" {
			t.Errorf("%s: item 116 = %q", save, got)
		}
		if db.ClassParam(1, 0, 1) <= 0 || db.ExpForLevel(1, 2) <= 0 {
			t.Errorf("%s: classe sem parâmetros", save)
		}
	}
}

func TestMissingDatabaseStillAnswers(t *testing.T) {
	db := Discover(filepath.Join(t.TempDir(), "file1.rpgsave"))
	if db.Loaded() || db.ItemName(Items, 1) != "" || db.ActorName(2) == "" || db.SwitchName(3) == "" {
		t.Error("sem banco os nomes devem ser genéricos")
	}
	// Curva padrão do editor (30, 20, 30, 30).
	if got := db.ExpForLevel(1, 1); got != 0 {
		t.Errorf("exp do nível 1 = %d", got)
	}
}

func TestCatalogDescriptionsArePlainText(t *testing.T) {
	db := load(func(name string) []byte {
		if name != "Items.json" {
			return nil
		}
		return []byte(`[null,{"id":1,"name":"Poção","description":"Cura \\C[2]500\\C[0] HP\\I[12].\n\\{Muito\\} bom\\! \\V[3]\\G a\\\\b"},{"id":2,"name":"Éter"}]`)
	})
	got := db.Catalog(Items)
	if len(got) != 2 || got[0].Description != `Cura 500 HP. Muito bom a\b` || got[1].Description != "" {
		t.Errorf("%+v", got)
	}
}

// O project.json de um jogo cifrado não é JSON: os nomes ficam genéricos.
func TestEncryptedPixelGameMakerProjectHasNoNames(t *testing.T) {
	db := load(func(name string) []byte {
		if name == "project.json" {
			return []byte("enc\x01\x02")
		}
		return nil
	})
	if db != nil {
		t.Errorf("%+v", db)
	}
}

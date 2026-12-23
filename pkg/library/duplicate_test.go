package library

import (
	"os"
	"path/filepath"
	"testing"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDuplicateNeverOverwrites(t *testing.T) {
	for name, c := range map[string]struct {
		source  string
		already []string
		want    string
		slot    bool
	}{
		"MV só lista pelo global":    {"file2.rpgsave", nil, "file2.1.rpgsave", false},
		"cópia de cópia":             {"file2.1.rpgsave", []string{"file2.rpgsave"}, "file2.2.rpgsave", false},
		"VX Ace ganha um slot":       {"Save01.rvdata2", []string{"save02.rvdata2"}, "Save03.rvdata2", true},
		"slot apagado com .bak":      {"Save1.rvdata", []string{"Save2.rvdata.bak"}, "Save3.rvdata", true},
		"XP sem slot livre":          {"Save1.rxdata", []string{"Save2.rxdata", "Save3.rxdata", "Save4.rxdata"}, "Save1.1.rxdata", false},
		"2000/2003 com dois dígitos": {"Save09.lsd", nil, "Save01.lsd", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, filepath.Join(dir, c.source), "origem")
			for _, other := range c.already {
				put(t, filepath.Join(dir, other), "alheio")
			}
			dst, slot, err := Duplicate(filepath.Join(dir, c.source))
			if err != nil || filepath.Base(dst) != c.want || slot != c.slot {
				t.Fatalf("%s %v %v", dst, slot, err)
			}
			if data, _ := os.ReadFile(dst); string(data) != "origem" {
				t.Errorf("copiou %q", data)
			}
			for _, other := range c.already {
				if data, _ := os.ReadFile(filepath.Join(dir, other)); string(data) != "alheio" {
					t.Errorf("sobrescreveu %s", other)
				}
			}
			listed := false
			for _, s := range Slots(dir) {
				listed = listed || s.Path == dst
			}
			if !listed {
				t.Errorf("a lista de saves não reconhece %s", dst)
			}
		})
	}
}

func TestAddedFolderStaysInTheSameFormat(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "Aeris")
	if err := os.MkdirAll(filepath.Join(game, "save"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "library.json")
	l, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Add(game, filepath.Join(game, "save"), "RPG Maker MZ"); err != nil {
		t.Fatal(err)
	}
	if err := l.Rename(game, "Meu nome"); err != nil {
		t.Fatal(err)
	}
	if err := l.Add(game, filepath.Join(game, "save"), "outro"); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	g := again.Games[game]
	if g.Title != "Meu nome" || g.Engine != "RPG Maker MZ" || g.SaveDir != filepath.Join(game, "save") || g.LastOpened == 0 {
		t.Errorf("%+v", g)
	}
	if len(again.Recent) != 0 {
		t.Errorf("abrir a pasta não é abrir um save: %v", again.Recent)
	}
}

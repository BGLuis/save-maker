package gameinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectEngines(t *testing.T) {
	for engine, files := range map[string][]string{
		"RPG Maker MV":        {"www/js/rpg_core.js", "www/save/file1.rpgsave"},
		"RPG Maker MZ":        {"js/rmmz_core.js"},
		"RPG Maker VX Ace":    {"Data/System.rvdata2"},
		"RPG Maker VX":        {"Data/System.rvdata"},
		"RPG Maker XP":        {"Data/System.rxdata"},
		"RPG Maker 2000/2003": {"RPG_RT.ldb"},
		"Wolf RPG Editor":     {"Data/BasicData/Game.dat"},
		"":                    {"leia.txt"},
	} {
		root := t.TempDir()
		for _, f := range files {
			p := filepath.Join(root, f)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte("x"), 0o644)
		}
		info, err := Inspect(root)
		if err != nil || info.Engine != engine {
			t.Errorf("%v: %q, esperava %q (%v)", files, info.Engine, engine, err)
		}
		if engine == "" && len(info.Steps) != 0 {
			t.Errorf("jogo desconhecido não tem próximo passo: %v", info.Steps)
		}
	}
}

func TestInspectSuggestsDecryptFromASaveFile(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"www/js/rpg_core.js", "www/save/file1.rpgsave", "www/img/a.rpgmvp"} {
		p := filepath.Join(root, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	info, err := Inspect(filepath.Join(root, "www/save/file1.rpgsave"))
	if err != nil {
		t.Fatal(err)
	}
	if dir, err := Inspect(filepath.Join(root, "www/save")); err != nil || dir.Root != root {
		t.Errorf("a partir da pasta de saves: %q %v", dir.Root, err)
	}
	if info.Root != root || info.Encrypted != 1 || info.Saves != 1 || !strings.Contains(strings.Join(info.Steps, "\n"), "save-maker decrypt") {
		t.Errorf("%+v", info)
	}
}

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

func TestInspectGodot(t *testing.T) {
	for _, c := range []struct{ name, content, engine string }{
		{"Jogo.pck", "GDPC\x02\x00\x00\x00", "Godot"},
		{"project.godot", "config_version=5\n", "Godot"},
		{"audio/sons.pck", "AKPK\x00\x00\x00\x00", ""}, // pacote de sons do Wwise
		{"vazio.pck", "", ""},
	} {
		root := t.TempDir()
		p := filepath.Join(root, c.name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c.content), 0o644)
		info, err := Inspect(root)
		if err != nil || info.Engine != c.engine {
			t.Errorf("%s: %q, esperava %q (%v)", c.name, info.Engine, c.engine, err)
		}
		if len(info.Steps) != 0 {
			t.Errorf("%s: o Slime não traduz jogos do Godot: %v", c.name, info.Steps)
		}
	}
}

func TestInspectGameMaker(t *testing.T) {
	for _, name := range []string{"data.win", "assets/game.unx", "Contents/Resources/game.ios", "game.droid"} {
		root := t.TempDir()
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("FORM"), 0o644)
		info, err := Inspect(root)
		if err != nil || info.Engine != "GameMaker" {
			t.Errorf("%s: %q (%v)", name, info.Engine, err)
		}
		if len(info.Steps) != 0 {
			t.Errorf("%s: o Slime não traduz jogos do GameMaker: %v", name, info.Steps)
		}
	}
}

func TestInspectUnreal(t *testing.T) {
	for name, engine := range map[string]string{
		"Aventura.uproject":                         "Unreal Engine",
		"Engine/Binaries/ThirdParty/NVIDIA/a.dll":   "Unreal Engine",
		"Aventura/Content/Paks/pakchunk0-Win64.pak": "Unreal Engine",
		"Content/Paks/pakchunk0-Win64.pak":          "Unreal Engine", // a pasta do projeto dentro do jogo
		"id1/pak0.pak":                              "",              // Quake
		"Content/Paks/leia.txt":                     "",
	} {
		root := t.TempDir()
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		info, err := Inspect(root)
		if err != nil || info.Engine != engine {
			t.Errorf("%s: %q, esperava %q (%v)", name, info.Engine, engine, err)
		}
		if len(info.Steps) != 0 {
			t.Errorf("%s: o Slime não traduz jogos da Unreal: %v", name, info.Steps)
		}
	}
}

func TestInspectPixelGameMakerMV(t *testing.T) {
	sample := filepath.Join("..", "save", "testdata", "pgmmv")
	for _, path := range []string{sample, filepath.Join(sample, "Resources", "save", "play_1.json")} {
		info, err := Inspect(path)
		if err != nil || info.Engine != "Pixel Game Maker MV" || info.Saves != 1 {
			t.Errorf("%s: %q com %d saves (%v)", path, info.Engine, info.Saves, err)
		}
		if len(info.Steps) != 1 {
			t.Errorf("o Slime não traduz jogos do Pixel Game Maker MV: %v", info.Steps)
		}
	}
	// São nomes comuns: um deles sozinho não identifica o motor.
	for _, name := range []string{"info.json", "project.json"} {
		root := t.TempDir()
		p := filepath.Join(root, "Resources", "data", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("{}"), 0o644)
		if info, err := Inspect(root); err != nil || info.Engine != "" {
			t.Errorf("só %s: %q (%v)", name, info.Engine, err)
		}
	}
}

func TestInspectSmileGameBuilder(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Data.SGBPACK", "savedata/Save_00.sgs"} {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	info, err := Inspect(root)
	if err != nil || info.Engine != "Smile Game Builder" || info.Saves != 1 {
		t.Errorf("%q com %d saves (%v)", info.Engine, info.Saves, err)
	}
	if len(info.Steps) != 1 {
		t.Errorf("o Slime não traduz jogos do Smile Game Builder: %v", info.Steps)
	}
	// O Bakin também grava .sgs, então o save sozinho não identifica o motor.
	os.Remove(filepath.Join(root, "Data.SGBPACK"))
	if info, err := Inspect(root); err != nil || info.Engine != "" {
		t.Errorf("só o save: %q (%v)", info.Engine, err)
	}
}

func TestInspectVisionaire(t *testing.T) {
	for _, c := range []struct{ name, content, engine string }{
		{"data.vis", "VIS3\x00\x00\x03\xE8", "Visionaire Studio"},
		{"Jogo.VIS", "VIS5\x00\x00\x03\xE8", "Visionaire Studio"},
		{"nuvens.vis", "V5D\n\x00\x00\x00\x00", ""}, // o Vis5D e outros programas usam a extensão
		{"curto.vis", "VIS", ""},
		{"savegame01.dat", "VIS3\x00\x00\x00\x02", ""}, // um save sozinho não é o jogo
	} {
		root := t.TempDir()
		os.WriteFile(filepath.Join(root, c.name), []byte(c.content), 0o644)
		info, err := Inspect(root)
		if err != nil || info.Engine != c.engine {
			t.Errorf("%s: %q, esperava %q (%v)", c.name, info.Engine, c.engine, err)
		}
		if strings.Contains(strings.Join(info.Steps, "\n"), "slime") {
			t.Errorf("%s: o Slime não traduz jogos do Visionaire: %v", c.name, info.Steps)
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

func TestQuoteDoesNotLetAFolderNameRunCommands(t *testing.T) {
	for _, c := range []struct{ goos, path, want string }{
		{"linux", "/j/Meu Jogo", "'/j/Meu Jogo'"},
		{"linux", "/j/$(id)", "'/j/$(id)'"},
		{"linux", "/j/a'; id", `'/j/a'\''; id'`},
		{"linux", "/j/a\nid", "<caminho>"},
		{"linux", `/j/x\'; id #`, "<caminho>"},
		{"windows", `C:\Jogos\A & B`, `"C:\Jogos\A & B"`},
		{"windows", `C:\Jogos\$(calc)`, "<caminho>"},
		{"windows", `C:\Jogos\a”; calc; “`, "<caminho>"},
	} {
		if got := quote(c.path, c.goos); got != c.want {
			t.Errorf("%s %q: %s, esperava %s", c.goos, c.path, got, c.want)
		}
	}
}

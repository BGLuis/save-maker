package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

func touch(t *testing.T, path, body string) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTitlePrefersCleanMetadata(t *testing.T) {
	root := t.TempDir()
	mv := filepath.Join(root, "Aventura")
	touch(t, filepath.Join(mv, "package.json"), `{"name":"","window":{"title":"Lecia [TL: Fulano]"}}`)
	ini := filepath.Join(root, "Pasta Boa")
	touch(t, filepath.Join(ini, "Game.ini"), "[Game]\r\nTitle=Meu Jogo\r\n")
	for _, c := range []struct{ dir, db, want string }{
		{mv, "Do Banco", "Do Banco"},
		{mv, "v1.01 | TL: DazedAnon[Pular balão: Z | Pular texto: CTRL]", "Lecia"},
		{mv, "SaveData02", "Lecia"},
		{ini, "", "Meu Jogo"},
		{filepath.Join(root, "Só Pasta"), "", "Só Pasta"},
	} {
		if got := Title(c.dir, c.db); got != c.want {
			t.Errorf("Title(%q, %q) = %q, esperava %q", filepath.Base(c.dir), c.db, got, c.want)
		}
	}
}

func TestOpenedRenameAndReload(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "cfg", "library.json")
	save1 := filepath.Join(root, "Jogo A", "www", "save", "file1.rpgsave")
	save2 := filepath.Join(root, "Jogo A", "www", "save", "file2.rpgsave")
	l, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{save1, save2, save1} {
		if err := l.Opened(p, "RPG Maker MV", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	game := filepath.Join(root, "Jogo A")
	if len(l.Recent) != 2 || l.Recent[0].Path != save1 || len(l.Games) != 1 || l.Games[game].Title != "Jogo A" {
		t.Fatalf("%+v", l)
	}
	if err := l.Rename(game, "Meu nome"); err != nil {
		t.Fatal(err)
	}
	if l, err = Load(cfg); err != nil {
		t.Fatal(err)
	}
	l.Opened(save1, "RPG Maker MV", "Título do banco", "")
	if l.Games[game].Title != "Meu nome" || l.Recent[0].Title != "Meu nome" {
		t.Errorf("abrir o save desfez o nome dado pelo usuário: %+v", l.Games[game])
	}
}

// library.json gravado pela versão Python.
func TestReadsPythonLibrary(t *testing.T) {
	cfg := touch(t, filepath.Join(t.TempDir(), "library.json"), `{"recent_files":[{"path":"/j/save/file1.rpgsave","filename":"file1.rpgsave","engine":"RPG Maker MV","title":"J","last_opened":1757.25}],
	"games":{"/j":{"path":"/j","title":"J","save_dir":"/j/save","data_dir":"","engine":"RPG Maker MV","last_opened":1757.25,"custom_title":true}}}`)
	l, err := Load(cfg)
	if err != nil || len(l.Recent) != 1 || !l.Games["/j"].CustomTitle {
		t.Errorf("%+v %v", l, err)
	}
}

func TestCorruptLibraryIsNotOverwritten(t *testing.T) {
	cfg := touch(t, filepath.Join(t.TempDir(), "library.json"), `{"recent`)
	if _, err := Load(cfg); err == nil {
		t.Error("esperava erro em vez de uma biblioteca vazia")
	}
}

func TestSlotsIgnoreGlobalAndOrderByNumber(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"file10.rpgsave", "file2.rpgsave", "file2.rpgsave.bak", "global.rpgsave", "config.rpgsave"} {
		touch(t, filepath.Join(root, "A", "www", "save", n), "x")
	}
	touch(t, filepath.Join(root, "B", "Save01.rvdata2"), "x")
	touch(t, filepath.Join(root, "B", "Data", "Actors.rvdata2"), "x")
	got := Slots(filepath.Join(root, "A"))
	if len(got) != 2 || got[0].Number != 2 || !got[0].Backup || got[1].Number != 10 || got[1].Backup {
		t.Errorf("%+v", got)
	}
	l, _ := Load(filepath.Join(root, "library.json"))
	l.Opened(got[0].Path, "RPG Maker MV", "", "")
	if n := l.Neighbors(); len(n) != 1 || n[0].Title != "B" {
		t.Errorf("vizinhos: %+v", n)
	}
}

func TestTitleHasNoTerminalEscapes(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Game.ini"), "[Game]\nTitle=Jogo\x1b]52;c;eA==\x07\x7f\u009b1\n")
	if got := Title(root, ""); !strings.HasPrefix(got, "Jogo") || strings.ContainsFunc(got, unicode.IsControl) {
		t.Errorf("%q", got)
	}
}

// SaveFile.es3 é o nome padrão do Easy Save, mas sem número não dá para saber se
// é um slot ou as opções do jogo.
func TestSlotsIncludeNumberedEasySave(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"SaveFile2.es3", "SaveFile.es3", "Settings.es3"} {
		touch(t, filepath.Join(root, n), "x")
	}
	if got := Slots(root); len(got) != 1 || got[0].Number != 2 {
		t.Errorf("%+v", got)
	}
}

func TestSlotsOfSmileGameBuilder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "savedata")
	for _, n := range []string{"Save_10.sgs", "Save_00.sgs", "Save_auto.sgs", "Save_xx.sgs", "MySave_3.sgs", "Save_01.rpgsave"} {
		touch(t, filepath.Join(dir, n), "x")
	}
	if _, _, err := Duplicate(filepath.Join(dir, "Save_10.sgs")); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range Slots(root) {
		got = append(got, s.Filename)
	}
	if want := "Save_00.sgs Save_10.1.sgs Save_10.sgs"; strings.Join(got, " ") != want {
		t.Errorf("%v, esperava %s", got, want)
	}
	if got := GameDir(dir); got != root {
		t.Errorf("raiz %s", got)
	}
}

func TestSlotsOfPixelGameMakerMV(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Resources", "save")
	for _, n := range []string{"play_10.json", "play_2.json", "config.json", "play_x.json", "replay_3.json"} {
		touch(t, filepath.Join(dir, n), "x")
	}
	// A cópia feita aqui também precisa aparecer na lista.
	if _, _, err := Duplicate(filepath.Join(dir, "play_2.json")); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range Slots(root) {
		got = append(got, s.Filename)
	}
	if want := "play_2.1.json play_2.json play_10.json"; strings.Join(got, " ") != want {
		t.Errorf("%v, esperava %s", got, want)
	}
	if got := GameDir(dir); got != root {
		t.Errorf("raiz %s", got)
	}
	// O GameDir sobe da pasta com qualquer grafia, então a lista precisa achá-la também.
	for _, name := range []string{"play_1.json", "file2.rpgsave"} {
		save := touch(t, filepath.Join(t.TempDir(), "jogo", "resources", "save", name), "x")
		if got := Slots(GameDir(filepath.Dir(save))); len(got) != 1 || got[0].Path != save {
			t.Errorf("%s em minúsculas: %+v", name, got)
		}
	}
	// No macOS, Contents/Resources é a pasta de dados de qualquer jogo.
	if got, want := GameDir(filepath.Join(root, "Contents", "Resources", "save")), filepath.Join(root, "Contents", "Resources"); got != want {
		t.Errorf("raiz %s, esperava %s", got, want)
	}
	// Fora da pasta de saves, Resources é uma pasta como outra qualquer.
	if got := GameDir(filepath.Join(root, "Resources")); got != filepath.Join(root, "Resources") {
		t.Errorf("raiz %s", got)
	}
}

// Outros motores também gravam em .dat, inclusive arquivos que não são saves.
func TestSlotsOfVisionaire(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Deponia", "Savegames")
	for _, n := range []string{"savegame10.dat", "SaveGame02.DAT", "savegame02.dat.bak", "savegame.dat", "savegame1x.dat", "mysavegame1.dat",
		"savegame03.png", "Game.dat", "DataBase.dat", "save1.dat", "file2.dat", "slot3.dat"} {
		touch(t, filepath.Join(dir, n), "x")
	}
	// A cópia feita aqui também precisa aparecer na lista.
	if _, _, err := Duplicate(filepath.Join(dir, "savegame10.dat")); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range Slots(GameDir(dir)) {
		got = append(got, s.Filename)
	}
	if want := "SaveGame02.DAT savegame10.1.dat savegame10.dat"; strings.Join(got, " ") != want {
		t.Errorf("%v, esperava %s", got, want)
	}
	// Os jogos do Visionaire em geral guardam os saves em Savegames, dentro da pasta com
	// o nome do jogo. Na Unreal, a pasta de fora é Saved, que também não diz qual é o jogo.
	for path, want := range map[string]string{"Deponia/Savegames": "Deponia", "Foo/savegames": "Foo", "Hogwarts/Saved/SaveGames": "SaveGames"} {
		if got := Title(GameDir(filepath.Join(t.TempDir(), filepath.FromSlash(path))), ""); got != want {
			t.Errorf("título de %s: %q, esperava %q", path, got, want)
		}
	}
}

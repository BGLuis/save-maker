package unpack

import (
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
)

func wolfArchive(t *testing.T, path string, files map[string]string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var list []dxa.File
	for name, body := range files {
		list = append(list, dxa.File{Path: name, Read: func() ([]byte, error) { return []byte(body), nil }})
	}
	if err := dxa.Write(f, list); err != nil {
		t.Fatal(err)
	}
}

func TestUnpackGameFolder(t *testing.T) {
	root := t.TempDir()
	wolfArchive(t, filepath.Join(root, "Data", "BasicData.wolf"), map[string]string{"Game.dat": strings.Repeat("abc", 500)})
	wolfArchive(t, filepath.Join(root, "Data", "MapData.wolf"), map[string]string{"Sub/Map001.mps": "mapa"})
	os.WriteFile(filepath.Join(root, "leia.txt"), []byte("x"), 0o644)

	res, err := Unpack(root, "", nil)
	if err != nil || len(res) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for rel, want := range map[string]string{
		"Data/BasicData_extraido/Game.dat":     strings.Repeat("abc", 500),
		"Data/MapData_extraido/Sub/Map001.mps": "mapa",
	} {
		if got, _ := os.ReadFile(filepath.Join(root, rel)); string(got) != want {
			t.Errorf("%s: conteúdo errado", rel)
		}
	}
	if _, err := Unpack(root, "", nil); err == nil {
		t.Error("extrair por cima de uma pasta já usada misturaria versões; esperava erro")
	}
}

func TestUnpackRefusesPathsOutsideTheOutput(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.wolf")
	wolfArchive(t, path, map[string]string{"../fora.txt": "x"})
	_, err := Unpack(path, filepath.Join(root, "out"), nil)
	if _, statErr := os.Stat(filepath.Join(root, "fora.txt")); err == nil || statErr == nil {
		t.Errorf("o pacote escreveu fora do destino (%v)", err)
	}
}

func TestUnpackRefusesLinkedDefaultOutput(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "Data.wolf")
	wolfArchive(t, path, map[string]string{"Game.dat": "x"})
	link := filepath.Join(root, "Data_extraido")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip(err) // o Windows só permite links com um privilégio
	}
	if _, err := Unpack(path, "", nil); err == nil {
		t.Error("o link trazido pelo jogo foi seguido")
	}
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Errorf("gravou fora do jogo: %v", entries)
	}
	if _, err := Unpack(path, link, nil); err != nil {
		t.Errorf("um destino escolhido pelo usuário pode ser um link: %v", err)
	}
}

func TestUnpackRefusesOutputItCannotList(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Data.wolf")
	wolfArchive(t, path, map[string]string{"Game.dat": "do pacote"})
	victim, out := filepath.Join(root, "alheio.txt"), filepath.Join(root, "Data_extraido")
	os.WriteFile(victim, []byte("intacto"), 0o644)
	os.Mkdir(out, 0o755)
	if err := os.Symlink(victim, filepath.Join(out, "Game.dat")); err != nil {
		t.Skip(err)
	}
	os.Chmod(out, 0o333)
	defer os.Chmod(out, 0o755)
	if _, err := os.ReadDir(out); err == nil {
		t.Skip("este usuário lê a pasta mesmo sem permissão")
	}
	if _, err := Unpack(path, "", nil); err == nil {
		t.Error("extraiu sem conferir o destino")
	}
	if got, _ := os.ReadFile(victim); string(got) != "intacto" {
		t.Errorf("gravou através do link: %q", got)
	}
}

func TestUnpackUnknown(t *testing.T) {
	if _, err := Unpack(t.TempDir(), "", nil); !errors.Is(err, ErrUnknown) {
		t.Errorf("got %v", err)
	}
}

func TestUnpackEnigmaGame(t *testing.T) {
	root := t.TempDir()
	src, err := os.Open("../enigma/testdata/tree_new.exe.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	z, err := gzip.NewReader(src)
	if err != nil {
		t.Fatal(err)
	}
	packed, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(root, "Game.exe")
	os.WriteFile(game, packed, 0o644)

	if _, err := Unpack(root, "", nil); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "Game_extraido")
	if ini, _ := os.ReadFile(filepath.Join(out, "Game.ini")); string(ini) != "[Game]\r\n" {
		t.Errorf("Game.ini: %q", ini)
	}
	if _, err := os.Stat(filepath.Join(out, "www/js/rpg_core.js")); err != nil {
		t.Error(err)
	}
	if exe := filepath.Join(out, "Game.exe"); Kind(exe) != "" {
		t.Error("o executável restaurado ainda está empacotado")
	} else if _, err := os.Stat(exe); err != nil {
		t.Error(err)
	}
	if now, _ := os.ReadFile(game); string(now) != string(packed) {
		t.Error("o executável empacotado foi alterado")
	}
}

// Package gameinfo identifica o motor de um jogo, como ele está empacotado e o
// que fazer para editá-lo ou traduzi-lo.
package gameinfo

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/unpack"
)

// Archive é um pacote encontrado no jogo.
type Archive struct {
	Path string
	Kind string
}

// Info descreve um jogo.
type Info struct {
	Root      string
	Title     string
	Engine    string // vazio se não reconhecido
	Archives  []Archive
	Encrypted int // imagens e áudios cifrados
	SaveDir   string
	Saves     int
	Steps     []string
}

// Marcas de cada motor, da mais específica para a mais genérica: arquivos com
// caminho exato ou, começando por *, por extensão.
var engines = []struct {
	name  string
	marks []string
}{
	{"RPG Maker MZ", []string{"js/rmmz_core.js", "*.rmmzsave"}},
	{"RPG Maker MV", []string{"js/rpg_core.js", "*.rpgsave"}},
	{"RPG Maker VX Ace", []string{"*.rgss3a", "*.rvdata2"}},
	{"RPG Maker VX", []string{"*.rgss2a", "*.rvdata"}},
	{"RPG Maker XP", []string{"*.rgssad", "*.rxdata"}},
	{"RPG Maker 2000/2003", []string{"rpg_rt.ldb", "*.lsd"}},
	{"Wolf RPG Editor", []string{"*.wolf", "data/basicdata/game.dat"}},
	{engineGodot, []string{"project.godot", godotPack}},
	{engineGameMaker, []string{
		"data.win", "game.unx", "assets/game.unx", "game.ios", "contents/resources/game.ios", "game.droid", "assets/game.droid",
	}},
	{engineUnreal, []string{"*.uproject", unrealTree}},
	{enginePGMMV, []string{pgmmvData}},
	{engineSGB, []string{"*.sgbpack"}},
	{engineVisionaire, []string{visionairePack}},
}

const (
	engineGodot     = "Godot"
	engineGameMaker = "GameMaker"
	engineUnreal    = "Unreal Engine"
	enginePGMMV     = "Pixel Game Maker MV"
	engineSGB       = "Smile Game Builder"
	godotPack       = "*.pck com a marca do Godot"
	unrealTree      = "pastas da Unreal"
	pgmmvData       = "dados do Pixel Game Maker MV"

	engineVisionaire = "Visionaire Studio"
	visionairePack   = "*.vis com a marca do Visionaire"
)

// notInSlime são os motores que o Slime não lê; o vazio é o não reconhecido.
var notInSlime = []string{"", engineGodot, engineGameMaker, engineUnreal, enginePGMMV, engineSGB, engineVisionaire}

// isGodotPack confere a marca do arquivo: o Wwise, usado em jogos de outros
// motores, também grava os sons em .pck.
func isGodotPack(path string) bool { return hasMagic(path, ".pck", "GDPC") }

// isVisionairePack também confere a marca: o Vis5D e outros programas usam .vis.
func isVisionairePack(path string) bool { return hasMagic(path, ".vis", "VIS3", "VIS5") }

func hasMagic(path, ext string, magics ...string) bool {
	if !strings.EqualFold(filepath.Ext(path), ext) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 4)
	_, err = io.ReadFull(f, magic)
	return err == nil && slices.Contains(magics, string(magic))
}

// isUnreal reconhece as pastas de um jogo da Unreal. A extensão .pak sozinha não
// basta, porque a Quake e outras engines também a usam.
func isUnreal(rel string) bool {
	return strings.HasPrefix(rel, "engine/binaries/") ||
		filepath.Ext(rel) == ".pak" && strings.Contains("/"+rel, "/content/paks/")
}

const maxScan = 200_000

// Inspect examina a pasta de um jogo ou um arquivo dentro dela.
func Inspect(path string) (Info, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Info{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return Info{}, err
	}
	root := abs
	if !st.IsDir() {
		root = filepath.Dir(abs)
	}
	root = library.GameDir(root)
	info := Info{Root: root, Title: library.Title(root, "")}

	seen, count := map[string]bool{}, 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if count++; count > maxScan {
			return fs.SkipAll
		}
		rel, _ := filepath.Rel(root, p)
		rel = strings.TrimPrefix(strings.ToLower(filepath.ToSlash(rel)), "www/")
		seen[rel] = true
		seen["*"+filepath.Ext(rel)] = true
		if isGodotPack(p) {
			seen[godotPack] = true
		}
		if isVisionairePack(p) {
			seen[visionairePack] = true
		}
		if isUnreal(rel) {
			seen[unrealTree] = true
		}
		if assets.PlainExt(p) != "" {
			info.Encrypted++
		}
		return nil
	})
	if err != nil {
		return info, err
	}
	// São nomes comuns, que só juntos identificam o motor.
	seen[pgmmvData] = seen["resources/data/info.json"] && seen["resources/data/project.json"]
	for _, e := range engines {
		if slices.ContainsFunc(e.marks, func(m string) bool { return seen[m] }) {
			info.Engine = e.name
			break
		}
	}
	for _, a := range unpack.Find(root) {
		info.Archives = append(info.Archives, Archive{a, unpack.Kind(a)})
	}
	if slots := library.Slots(root); len(slots) > 0 {
		info.SaveDir, info.Saves = filepath.Dir(slots[0].Path), len(slots)
	}
	info.Steps = steps(info)
	return info, nil
}

func steps(info Info) []string {
	var out []string
	for _, a := range info.Archives {
		out = append(out, fmt.Sprintf("Desempacotar: save-maker unpack %s", quote(a.Path, runtime.GOOS)))
	}
	if info.Encrypted > 0 {
		out = append(out, fmt.Sprintf("Decifrar imagens e áudios: save-maker decrypt %s", quote(info.Root, runtime.GOOS)))
	}
	if info.Saves > 0 {
		out = append(out, fmt.Sprintf("Editar um save de %s", info.SaveDir))
	}
	if !slices.Contains(notInSlime, info.Engine) && len(info.Archives) == 0 {
		out = append(out, fmt.Sprintf("Traduzir com o Slime: slime -i %s", quote(info.Root, runtime.GOOS)))
	}
	return out
}

// quote prepara um caminho para ser colado no shell: o nome da pasta vem de quem
// distribuiu o jogo e não pode virar comando.
func quote(path, goos string) string {
	// Entre aspas simples a barra invertida é literal no sh, mas escapa no fish.
	unsafe := `\`
	if goos == "windows" {
		// O cmd e o PowerShell expandem estes mesmo entre aspas duplas, e o
		// PowerShell aceita as aspas curvas como delimitador.
		unsafe = "$`%!\"“”„"
	}
	if strings.ContainsFunc(path, unicode.IsControl) || strings.ContainsAny(path, unsafe) {
		return "<caminho>"
	}
	if goos == "windows" {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

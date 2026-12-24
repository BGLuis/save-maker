// Package library guarda os jogos e saves abertos recentemente e lista os slots
// de save de um jogo. O arquivo é o mesmo da versão em Python.
package library

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/BGLuis/save-maker/pkg/fsutil"
)

const maxRecent = 20

// Recent é um save aberto recentemente.
type Recent struct {
	Path       string  `json:"path"`
	Filename   string  `json:"filename"`
	Engine     string  `json:"engine"`
	Title      string  `json:"title"`
	LastOpened float64 `json:"last_opened"`
}

// Game é um jogo registrado.
type Game struct {
	Path        string  `json:"path"`
	Title       string  `json:"title"`
	SaveDir     string  `json:"save_dir"`
	DataDir     string  `json:"data_dir"`
	Engine      string  `json:"engine"`
	LastOpened  float64 `json:"last_opened"`
	CustomTitle bool    `json:"custom_title,omitempty"`
}

// Library é o conteúdo do library.json.
type Library struct {
	Recent []Recent        `json:"recent_files"`
	Games  map[string]Game `json:"games"`

	path string
}

// DefaultPath é o local do library.json.
func DefaultPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "save-maker", "library.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "save-maker", "library.json"), nil
}

// Load lê a biblioteca. Um arquivo ilegível é um erro, e não uma biblioteca
// vazia, para que a próxima gravação não apague a lista do usuário.
func Load(path string) (*Library, error) {
	l := &Library{path: path, Games: map[string]Game{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err == nil {
		err = json.Unmarshal(data, l)
	}
	if err != nil {
		return nil, fmt.Errorf("biblioteca %s: %w", path, err)
	}
	if l.Games == nil {
		l.Games = map[string]Game{}
	}
	return l, nil
}

func (l *Library) save() error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteAtomic(l.path, data)
}

func isSaveDir(name string) bool {
	return slices.Contains([]string{"save", "saves", "savedata"}, strings.ToLower(name))
}

// GameDir sobe da pasta de saves até a raiz do jogo.
func GameDir(dir string) string {
	if isSaveDir(filepath.Base(dir)) {
		dir = filepath.Dir(dir)
		// O Pixel Game Maker MV põe os saves em Resources/save. No macOS,
		// Contents/Resources é a pasta de dados de qualquer jogo.
		if up := filepath.Dir(dir); strings.EqualFold(filepath.Base(dir), "Resources") && !strings.EqualFold(filepath.Base(up), "Contents") {
			return up
		}
	}
	if strings.EqualFold(filepath.Base(dir), "www") {
		dir = filepath.Dir(dir)
	}
	return dir
}

var (
	saveStem   = regexp.MustCompile(`(?i)^(save|savedata|file|slot|sample|global)\d*(\.\w+)?$`)
	shortcuts  = regexp.MustCompile(`(?i)\[[^\]]*(Pular|Shift|CTRL|F5|Enter|Espaço|Tecla|Key|PageUp|PageDown)[^\]]*\]`)
	credits    = regexp.MustCompile(`(?i)\[[^\]]*(TL:|Traduzido|Translation|Patch)[^\]]*\]`)
	translator = regexp.MustCompile(`(?i)\|?\s*\bTL:\s*[\w.\-]+`)
	onlyVer    = regexp.MustCompile(`(?i)^v?\d+(\.\d+)*\s*\|?\s*`)
	slotNumber = regexp.MustCompile(`(?i)(?:file|slot|savedata|save)(\d+)`)
	pgmmvSlot  = regexp.MustCompile(`(?i)^play_(\d+)(?:\.\d+)?\.json$`)
	sgbSlot    = regexp.MustCompile(`(?i)^save_(\d+)(?:\.\d+)?\.sgs$`)
	visSlot    = regexp.MustCompile(`(?i)^savegame(\d+)(?:\.\d+)?\.dat$`)
)

func generic(name string) bool {
	names := []string{"", ".", "data", "www", "fixtures", "tests", "default", "temp", "tmp", "jogo", "game", "savegames", "saved"}
	return saveStem.MatchString(name) || isSaveDir(name) || slices.Contains(names, strings.ToLower(name))
}

// Printable troca os caracteres de controle de um texto vindo do jogo, que no
// terminal poderiam formar sequências de escape.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, s)
}

// cleanTitle tira do título notas de tradutores e mapas de atalhos.
func cleanTitle(raw string) string {
	t := Printable(strings.Join(strings.Fields(raw), " "))
	t = credits.ReplaceAllString(shortcuts.ReplaceAllString(t, ""), "")
	if translator.MatchString(t) {
		t = onlyVer.ReplaceAllString(strings.TrimSpace(translator.ReplaceAllString(t, "")), "")
	}
	return strings.Trim(t, " |-")
}

// titleLimit é o maior Game.ini ou package.json lido atrás do título.
const titleLimit = 1 << 20

// Title escolhe o nome do jogo: o título do banco de dados, o Game.ini, o
// package.json ou, por fim, o nome da pasta.
func Title(gameDir, fromDatabase string) string {
	candidates := []string{fromDatabase}
	for _, name := range []string{"Game.ini", "game.ini"} {
		data, _ := fsutil.ReadFile(filepath.Join(gameDir, name), titleLimit)
		for line := range strings.Lines(string(data)) {
			if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "title") {
				candidates = append(candidates, strings.ToValidUTF8(v, ""))
			}
		}
	}
	for _, name := range []string{"package.json", "www/package.json"} {
		var pkg struct {
			Name   string
			Title  string
			Window struct{ Title string }
		}
		data, _ := fsutil.ReadFile(filepath.Join(gameDir, filepath.FromSlash(name)), titleLimit)
		if json.Unmarshal(data, &pkg) == nil {
			candidates = append(candidates, pkg.Window.Title, pkg.Title, pkg.Name)
		}
	}
	candidates = append(candidates, filepath.Base(gameDir), filepath.Base(filepath.Dir(gameDir)))
	for _, c := range candidates {
		if c = cleanTitle(c); !generic(c) {
			return c
		}
	}
	return filepath.Base(gameDir)
}

func now() float64 { return float64(time.Now().UnixMilli()) / 1000 }

// Opened registra a abertura de um save: põe-no no topo dos recentes e atualiza
// o jogo dele.
func (l *Library) Opened(savePath, engine, title, dataDir string) error {
	saveDir := filepath.Dir(savePath)
	key := GameDir(saveDir)
	g := l.Games[key]
	if !g.CustomTitle {
		g.Title = Title(key, title)
	}
	g.Path, g.SaveDir, g.Engine, g.LastOpened = key, saveDir, engine, now()
	if dataDir != "" {
		g.DataDir = dataDir
	}
	l.Games[key] = g

	l.Recent = slices.DeleteFunc(l.Recent, func(r Recent) bool { return r.Path == savePath })
	l.Recent = slices.Insert(l.Recent, 0, Recent{savePath, filepath.Base(savePath), engine, g.Title, g.LastOpened})
	l.Recent = l.Recent[:min(len(l.Recent), maxRecent)]
	return l.save()
}

// Add registra um jogo cuja pasta foi aberta, sem criar um recente. gameDir é a
// raiz do jogo e saveDir a pasta dos saves dele.
func (l *Library) Add(gameDir, saveDir, engine string) error {
	g, known := l.Games[gameDir]
	if !known {
		g.Title = Title(gameDir, "")
	}
	// O motor lido de um save vale mais que o deduzido da pasta.
	if g.Engine == "" {
		g.Engine = engine
	}
	g.Path, g.SaveDir, g.LastOpened = gameDir, saveDir, now()
	l.Games[gameDir] = g
	return l.save()
}

// Rename troca o título de um jogo; aberturas futuras não o alteram.
func (l *Library) Rename(gamePath, title string) error {
	g, ok := l.Games[gamePath]
	if title = strings.TrimSpace(title); !ok || title == "" {
		return errors.New("jogo não registrado ou título vazio")
	}
	g.Title, g.CustomTitle = title, true
	l.Games[gamePath] = g
	for i, r := range l.Recent {
		if GameDir(filepath.Dir(r.Path)) == gamePath {
			l.Recent[i].Title = title
		}
	}
	return l.save()
}

// Remove tira um jogo da biblioteca, junto com os recentes dele. Nenhum arquivo
// do jogo é apagado.
func (l *Library) Remove(gamePath string) error {
	delete(l.Games, gamePath)
	l.Recent = slices.DeleteFunc(l.Recent, func(r Recent) bool { return GameDir(filepath.Dir(r.Path)) == gamePath })
	return l.save()
}

// ClearRecent esvazia a lista de recentes.
func (l *Library) ClearRecent() error {
	l.Recent = nil
	return l.save()
}

// Sorted lista os jogos, do aberto mais recentemente ao mais antigo.
func (l *Library) Sorted() []Game {
	games := make([]Game, 0, len(l.Games))
	for _, g := range l.Games {
		games = append(games, g)
	}
	slices.SortFunc(games, func(a, b Game) int {
		return cmp.Or(cmp.Compare(b.LastOpened, a.LastOpened), strings.Compare(a.Path, b.Path))
	})
	return games
}

// Slot é um arquivo de save de um jogo.
type Slot struct {
	Path     string
	Filename string
	Number   int // 0 quando o nome não tem número
	Modified time.Time
	Backup   bool // já editado: existe um .bak
}

var slotExtensions = []string{".rpgsave", ".rmmzsave", ".rvdata2", ".rvdata", ".rxdata", ".lsd", ".sav", ".es3"}

// slotOf devolve o número do slot no nome do arquivo, ou false se não for um save.
func slotOf(name string) (int, bool) {
	m := pgmmvSlot.FindStringSubmatch(name)
	if m == nil {
		m = sgbSlot.FindStringSubmatch(name)
	}
	if m == nil {
		m = visSlot.FindStringSubmatch(name)
	}
	if slices.Contains(slotExtensions, strings.ToLower(filepath.Ext(name))) {
		// A pasta de saves também guarda global e config; a de dados do VX Ace tem os
		// mesmos .rvdata2 que os saves.
		m = slotNumber.FindStringSubmatch(name)
	}
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

// Slots lista os saves de um jogo pela ordem do número.
func Slots(gameDir string) []Slot {
	dirs := []string{gameDir, filepath.Join(gameDir, "www")}
	top, _ := os.ReadDir(gameDir)
	for _, e := range top {
		if strings.EqualFold(e.Name(), "Resources") {
			dirs = append(dirs, filepath.Join(gameDir, e.Name()))
		}
	}
	for _, base := range slices.Clone(dirs) {
		entries, _ := os.ReadDir(base)
		for _, e := range entries {
			if e.IsDir() && isSaveDir(e.Name()) {
				dirs = append(dirs, filepath.Join(base, e.Name()))
			}
		}
	}
	var out []Slot
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			n, ok := slotOf(e.Name())
			info, err := e.Info()
			if err != nil || e.IsDir() || !ok {
				continue
			}
			path := filepath.Join(dir, e.Name())
			_, err = os.Stat(path + ".bak")
			out = append(out, Slot{path, e.Name(), n, info.ModTime(), err == nil})
		}
	}
	slices.SortStableFunc(out, func(a, b Slot) int {
		return cmp.Or(cmp.Compare(a.Number, b.Number), strings.Compare(a.Filename, b.Filename))
	})
	return out
}

// Neighbors sugere jogos com saves nas pastas ao lado dos já registrados.
func (l *Library) Neighbors() []Game {
	var out []Game
	seen := map[string]bool{}
	for _, g := range l.Sorted() {
		parent := filepath.Dir(g.Path)
		if seen[parent] {
			continue
		}
		seen[parent] = true
		entries, _ := os.ReadDir(parent)
		for _, e := range entries {
			dir := filepath.Join(parent, e.Name())
			if _, known := l.Games[dir]; known || !e.IsDir() {
				continue
			}
			if slots := Slots(dir); len(slots) > 0 {
				out = append(out, Game{Path: dir, Title: Title(dir, ""), SaveDir: filepath.Dir(slots[0].Path)})
			}
		}
	}
	return out
}

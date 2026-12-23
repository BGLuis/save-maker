package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/BGLuis/save-maker/pkg/unpack"
	"github.com/egoist/mygo"
)

// Progress é o andamento de uma extração ou decifragem.
type Progress struct {
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Path  string `json:"path"`
}

var (
	toolProgress = mygo.NewEvent[Progress]("tool:progress")
	fileDropped  = mygo.NewEvent[string]("file:dropped")
)

// Service é o que a página pode chamar.
type Service struct {
	mu      sync.Mutex
	lib     *library.Library
	file    *save.File
	initial string
}

// NewService cria o serviço. initial é o caminho recebido na linha de comando.
func NewService(lib *library.Library, initial string) *Service {
	return &Service{lib: lib, initial: initial}
}

func (s *Service) dirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file != nil && s.file.Dirty()
}

// State é o resumo do save aberto; as listas longas têm métodos próprios.
type State struct {
	Path      string       `json:"path"`
	Filename  string       `json:"filename"`
	Title     string       `json:"title"`
	Engine    string       `json:"engine"`
	Container string       `json:"container"`
	Currency  string       `json:"currency"`
	Gold      int          `json:"gold"`
	HasGold   bool         `json:"hasGold"`
	Playtime  string       `json:"playtime"`
	Steps     int          `json:"steps"`
	Actors    []save.Actor `json:"actors"`
	Database  string       `json:"database"` // vazio se não encontrado
	HasTree   bool         `json:"hasTree"`
	Dirty     bool         `json:"dirty"`
	CanUndo   bool         `json:"canUndo"`
	CanRedo   bool         `json:"canRedo"`
	Warning   string       `json:"warning"`

	// Missing são as seções que o formato não oferece e a página esconde.
	Missing []save.Section `json:"missing"`
}

func (s *Service) state() *State {
	f := s.file
	if f == nil {
		return nil
	}
	st := &State{
		Path: f.Path, Filename: filepath.Base(f.Path),
		Title:  library.Title(library.GameDir(filepath.Dir(f.Path)), f.DB.Title),
		Engine: f.Doc.Engine(), Container: f.Doc.Container(), Currency: f.DB.Currency,
		Actors: f.Doc.Actors(), Database: f.DB.Dir, Missing: f.Doc.Missing(),
		Dirty: f.Dirty(), CanUndo: f.CanUndo(), CanRedo: f.CanRedo(),
	}
	st.Gold, st.HasGold = f.Doc.Gold()
	st.Playtime, st.Steps = f.Doc.Progress()
	_, st.HasTree = f.Doc.(save.Tree)
	return st
}

var errNoFile = errors.New("nenhum save aberto")

// with executa fn sobre o save aberto e devolve o estado resultante.
func (s *Service) with(fn func(f *save.File) error) (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil, errNoFile
	}
	if err := fn(s.file); err != nil {
		return nil, err
	}
	return s.state(), nil
}

func (s *Service) edit(fn func(d save.Document) error) (*State, error) {
	return s.with(func(f *save.File) error { return f.Edit(fn) })
}

// Initial devolve, uma única vez, o caminho recebido na linha de comando.
func (s *Service) Initial() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.initial
	s.initial = ""
	return path
}

// Current devolve o save aberto, ou nil. Uma página recarregada o usa para não
// perder as alterações em andamento.
func (s *Service) Current() *State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state()
}

// IsGame informa se o caminho deve abrir a tela de ferramentas, e não o editor.
func (s *Service) IsGame(path string) bool {
	info, err := os.Stat(path)
	return err == nil && (info.IsDir() || unpack.Kind(path) != "")
}

// Open abre um save. discard confirma o descarte de alterações do anterior.
func (s *Service) Open(path string, discard bool) (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != nil && s.file.Dirty() && !discard {
		return nil, errors.New("há alterações não gravadas no save aberto")
	}
	f, err := save.Open(path)
	if err != nil {
		return nil, err
	}
	s.file = f
	st := s.state()
	if err := s.lib.Opened(f.Path, f.Doc.Engine(), f.DB.Title, f.DB.Dir); err != nil {
		st.Warning = fmt.Sprintf("o save abriu, mas a biblioteca não foi gravada: %v", err)
	}
	return st, nil
}

// Inventory lista uma categoria; all inclui os itens que o save não tem.
func (s *Service) Inventory(kind gamedb.Kind, all bool) ([]save.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil, errNoFile
	}
	return s.file.Inventory(kind, all), nil
}

// Switches lista os switches.
func (s *Service) Switches() ([]save.Switch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil, errNoFile
	}
	return s.file.Doc.Switches(), nil
}

// Variables lista as variáveis.
func (s *Service) Variables() ([]save.Variable, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil, errNoFile
	}
	return s.file.Doc.Variables(), nil
}

func (s *Service) SetGold(value int) (*State, error) {
	return s.edit(func(d save.Document) error { return d.SetGold(value) })
}

func (s *Service) SetActor(id, key string, value int) (*State, error) {
	return s.edit(func(d save.Document) error { return d.SetActor(id, key, value) })
}

func (s *Service) SetItem(kind gamedb.Kind, id string, quantity int) (*State, error) {
	return s.edit(func(d save.Document) error { return d.SetItem(kind, id, quantity) })
}

func (s *Service) SetSwitch(id int, on bool) (*State, error) {
	return s.edit(func(d save.Document) error { return d.SetSwitch(id, on) })
}

func (s *Service) SetVariable(id int, value string) (*State, error) {
	return s.edit(func(d save.Document) error { return d.SetVariable(id, value) })
}

// Quick aplica uma ação rápida ao grupo.
func (s *Service) Quick(action save.Quick) (*State, error) {
	return s.with(func(f *save.File) error { return f.Quick(action) })
}

// UnlockAll dá quantity de cada item conhecido da categoria.
func (s *Service) UnlockAll(kind gamedb.Kind, quantity int) (*State, error) {
	return s.with(func(f *save.File) error { _, err := f.UnlockAll(kind, quantity); return err })
}

func (s *Service) Undo() (*State, error) {
	return s.with(func(f *save.File) error { _, err := f.Undo(); return err })
}

func (s *Service) Redo() (*State, error) {
	return s.with(func(f *save.File) error { _, err := f.Redo(); return err })
}

// Save grava no arquivo de origem.
func (s *Service) Save() (*State, error) {
	return s.with(func(f *save.File) error { return f.Save("") })
}

// SaveAs pergunta o destino. Devolve nil se o usuário cancelar.
func (s *Service) SaveAs() (*State, error) {
	path, err := s.askSave("")
	if err != nil || path == "" {
		return nil, err
	}
	return s.with(func(f *save.File) error { return f.Save(path) })
}

// Export grava o save em JSON e devolve o caminho, vazio se cancelado.
func (s *Service) Export() (string, error) {
	path, err := s.askSave(".json")
	if err != nil || path == "" {
		return "", err
	}
	_, err = s.with(func(f *save.File) error { return fsutil.WriteAtomic(path, f.Export()) })
	return path, err
}

func (s *Service) askSave(suffix string) (string, error) {
	s.mu.Lock()
	if s.file == nil {
		s.mu.Unlock()
		return "", errNoFile
	}
	current := s.file.Path + suffix
	s.mu.Unlock()
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "Salvar como", DefaultPath: current})
}

func (s *Service) tree() (save.Tree, error) {
	if s.file == nil {
		return nil, errNoFile
	}
	t, ok := s.file.Doc.(save.Tree)
	if !ok {
		return nil, save.ErrUnsupported
	}
	return t, nil
}

// Children lista os filhos de um nó da árvore de dados.
func (s *Service) Children(path []string) ([]save.Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.tree()
	if err != nil {
		return nil, err
	}
	return t.Children(path)
}

// SetNode troca um valor da árvore de dados.
func (s *Service) SetNode(path []string, value string) (*State, error) {
	return s.with(func(f *save.File) error {
		t, err := s.tree()
		if err != nil {
			return err
		}
		return f.Edit(func(save.Document) error { return t.SetNode(path, value) })
	})
}

// PickFile pergunta qual save ou pacote abrir; vazio se cancelado.
func (s *Service) PickFile() (string, error) {
	var ext []string
	for _, e := range append(save.Extensions, ".rgssad", ".rgss2a", ".rgss3a", ".wolf", ".exe") {
		ext = append(ext, strings.TrimPrefix(e, "."))
	}
	return first(mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Abrir save ou pacote", Filters: []mygo.FileFilter{
		{Name: "Saves e pacotes", Extensions: ext}, {Name: "Todos os arquivos", Extensions: []string{"*"}},
	}}))
}

// PickFolder pergunta a pasta do jogo; vazio se cancelado.
func (s *Service) PickFolder() (string, error) {
	return first(mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Abrir pasta do jogo", Directory: true}))
}

func first(paths []string, err error) (string, error) {
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// Library é o conteúdo da tela inicial.
type Library struct {
	Recent    []library.Recent `json:"recent"`
	Games     []library.Game   `json:"games"`
	Neighbors []library.Game   `json:"neighbors"`
}

func (s *Service) library() Library {
	return Library{s.lib.Recent, s.lib.Sorted(), s.lib.Neighbors()}
}

func (s *Service) Library() Library {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.library()
}

func (s *Service) RenameGame(path, title string) (Library, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.lib.Rename(path, title)
	return s.library(), err
}

func (s *Service) RemoveGame(path string) (Library, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.lib.Remove(path)
	return s.library(), err
}

func (s *Service) ClearRecent() (Library, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.lib.ClearRecent()
	return s.library(), err
}

// Game é o conteúdo da tela de um jogo.
type Game struct {
	gameinfo.Info
	Slots []library.Slot `json:"slots"`
}

// Inspect examina um jogo.
func (s *Service) Inspect(path string) (Game, error) {
	info, err := gameinfo.Inspect(path)
	return Game{info, library.Slots(info.Root)}, err
}

func report() func(done, total int, path string) {
	last := time.Time{}
	return func(done, total int, path string) {
		// Um jogo tem milhares de arquivos; a página só precisa de alguns quadros
		// por segundo.
		if done == total || time.Since(last) > 100*time.Millisecond {
			last = time.Now()
			_ = toolProgress.Broadcast(Progress{done, total, path})
		}
	}
}

// Unpack extrai um pacote ao lado dele.
func (s *Service) Unpack(path string) (string, error) {
	res, err := unpack.Unpack(path, "", report())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Arquivos extraídos: %d, em %s", res[0].Files, res[0].Out), nil
}

// Decrypt decifra as imagens e os áudios de um jogo, para uma pasta ao lado ou
// dentro dele.
func (s *Service) Decrypt(root string, inPlace bool) (string, error) {
	opt := assets.Options{Out: root + "_decifrado", Progress: report()}
	if inPlace {
		opt.Out = ""
	}
	res, err := assets.DecryptAll(root, opt)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Arquivos decifrados: %d, em %s", res.Files, res.Out), nil
}

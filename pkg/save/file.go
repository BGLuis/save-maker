package save

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/godot"
	"github.com/BGLuis/save-maker/pkg/gvas"
	"github.com/BGLuis/save-maker/pkg/nrbf"
	"github.com/BGLuis/save-maker/pkg/ojson"
	"github.com/BGLuis/save-maker/pkg/sgb"
	"github.com/BGLuis/save-maker/pkg/visionaire"
	"github.com/BGLuis/save-maker/pkg/wolf"
)

// Extensions são as extensões de save reconhecidas.
var Extensions = []string{".rpgsave", ".rmmzsave", ".rvdata2", ".rvdata", ".rxdata", ".lsd", ".sav", ".es3", ".sgs", ".json", ".dat", ".txt", ".zip", ".tar", ".tgz", ".gz", ".save", ".bin", ".cfg", ".ini"}

const (
	maxUndo = 30
	// maxUndoBytes limita o histórico dos saves muito grandes, porque cada edição guarda
	// uma cópia do save inteiro.
	maxUndoBytes = 1 << 30
)

// File é um save aberto, com histórico de edições.
type File struct {
	Path string
	Doc  Document
	DB   *gamedb.DB
	// Session guarda as cópias feitas desde a abertura. Quem reabre o save depois de
	// gravar nele por fora precisa passá-la adiante, ou a cópia do original se perde.
	Session *fsutil.Session
	// Backup é a cópia do que a última gravação trocou; vazio se nenhuma guarda.
	Backup string

	undo, redo [][]byte
	saved      []byte
	dirty      bool
	password   string // vazia num save que abre sem ela
}

// Open abre um save e procura o banco de dados do jogo ao lado dele.
func Open(path string) (*File, error) { return OpenWithPassword(path, "") }

// OpenWithPassword abre também o save que Open recusa com ErrPassword.
func OpenWithPassword(path, password string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db := gamedb.Discover(abs)
	doc, err := DecodeWithPassword(filepath.Base(path), data, password, db)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	f := &File{Path: abs, Doc: doc, DB: db, password: password, Session: new(fsutil.Session)}
	f.Session.Keep(abs)
	if f.saved, err = doc.snapshot(); err != nil {
		return nil, err
	}
	return f, nil
}

// Decode identifica o formato pelo conteúdo, abrindo as camadas de compressão e os
// pacotes ZIP e TAR, e, na falta de assinatura, pela extensão.
func Decode(name string, data []byte, db *gamedb.DB) (Document, error) {
	return DecodeWithPassword(name, data, "", db)
}

// DecodeWithPassword é Decode com a senha a usar se data parecer cifrado.
func DecodeWithPassword(name string, data []byte, password string, db *gamedb.DB) (Document, error) {
	encrypted := es3Encrypted(data)
	if encrypted && password != "" {
		return openLockedES3(data, password)
	}
	budget := maxInflated
	doc, err := decode(name, data, nil, &budget, db)
	// Os bytes cifrados às vezes parecem outro formato, danificado.
	if err != nil && encrypted && IsES3Name(name) {
		return nil, ErrPassword
	}
	return doc, err
}

// Reread decodifica outra versão do save aberto, com a senha dele.
func (f *File) Reread(name string, data []byte, db *gamedb.DB) (Document, error) {
	return DecodeWithPassword(name, data, f.password, db)
}

// decode abre o arquivo name, tirado do pacote in se in não for nil, e desconta
// de budget o que descomprimir.
func decode(name string, data []byte, in *pack, budget *int, db *gamedb.DB) (Document, error) {
	if len(data) == 0 {
		return nil, errors.New("o arquivo está vazio")
	}
	ext := strings.ToLower(filepath.Ext(name))
	bare := container{outer: "none", pack: in}
	if signed(data) {
		return openSigned(data, bare, ext, budget, db)
	}
	jsonEngine := jsonEngines[ext]
	needsSignature := ext == ".lsd" || rubyEngines[ext] != ""

	var doc Document
	var docErr error
	var damaged error
	notFinite := false
	err := unwrap(data, *budget, func(data []byte, box container) bool {
		if !box.bare() {
			*budget -= len(data)
		}
		box.pack = in
		if signed(data) && jsonEngine == "" {
			doc, docErr = openSigned(data, box, ext, budget, db)
			return true
		}
		if needsSignature {
			return false
		}
		if jsonEngine == "" {
			if doc, docErr = openWolf(data, box, db); !errors.Is(docErr, wolf.ErrNotSave) {
				return true
			}
			if doc, docErr = openES3(data, box, ext); !errors.Is(docErr, errNotES3) {
				return true
			}
		}
		v, jsonErr := parseJSON(data)
		if jsonErr == nil {
			doc, docErr = bindJSON(data, v, box, jsonEngine, db)
			return true
		}
		// Um INI também pode começar com [NaN], e um texto qualquer com Infinity.
		notFinite = notFinite || jsonErr == ojson.ErrNotFinite && bytes.HasPrefix(bytes.TrimLeft(data, "\uFEFF \t\r\n"), []byte("{"))
		if jsonEngine != "" {
			return false
		}
		if doc, docErr = openAC(data, box); docErr == nil {
			return true
		}
		// O começo é o do Adventure Creator, mas um dos formatos abaixo ainda pode abri-lo.
		if damaged == nil && docErr != errNotAC {
			damaged = docErr
		}
		if doc, docErr = openGodot(data, box); !errors.Is(docErr, godot.ErrNotGodot) {
			return true
		}
		if doc, docErr = openINI(data, box); docErr == nil {
			return true
		}
		ok := false
		if in == nil {
			doc, ok, docErr = openArchive(data, box, budget, db)
		}
		return ok
	})
	if err == errTooLarge {
		// A camada recusada foi aberta até o limite, mas não chegou à função acima.
		*budget -= maxLayer
	}
	switch {
	case err == nil:
		return doc, docErr
	case err == errNotJSON && needsSignature:
		return openSigned(data, bare, ext, budget, db)
	case err == errNotJSON && damaged != nil:
		return nil, damaged
	case err == errNotJSON && notFinite:
		return nil, errNotFinite
	case err == errNotJSON && ext == ".json" && bytes.HasPrefix(data, []byte("enc")):
		return nil, errPGMMVEncrypted
	case err == errNotJSON && hasPalworldMark(data):
		_, err := palworldHeader(data)
		return nil, err
	case err == errNotJSON && gvas.Wrapped(data):
		return nil, gvas.ErrWrapped
	case err == errNotJSON && ext == ".sgs":
		return openSGB(data, bare)
	case err == errNotJSON && ext == ".sav":
		return nil, wolf.ErrNotSave
	case err == errNotJSON && IsES3Name(name) && es3Encrypted(data):
		return nil, errES3Packed
	case err == errNotJSON && IsES3Name(name) && es3Start(data):
		return nil, errES3Broken
	case err == errNotJSON && IsES3Name(name):
		return nil, errES3Unreadable
	case err == errNotJSON && ext == ".ini":
		return nil, errNotINI
	}
	return nil, err
}

var jsonEngines = map[string]string{".rpgsave": "RPG Maker MV", ".rmmzsave": "RPG Maker MZ"}

var rubyEngines = map[string]string{".rvdata2": engineAce, ".rvdata": engineVX, ".rxdata": engineXP}

var rubyHeader = []byte{4, 8}

func signed(data []byte) bool {
	return bytes.HasPrefix(data, lsdHeader) || bytes.HasPrefix(data, rubyHeader) || nrbf.HasHeader(data) || gvas.HasHeader(data) || sgb.HasHeader(data) || visionaire.HasHeader(data) || isPalworld(data)
}

func openSigned(data []byte, box container, ext string, budget *int, db *gamedb.DB) (Document, error) {
	// O cabeçalho do Palworld começa com dois tamanhos, que podem coincidir com a
	// assinatura de outro formato.
	if isPalworld(data) {
		return openPalworld(data, box, budget)
	}
	if nrbf.HasHeader(data) {
		return openNRBF(data, box)
	}
	if gvas.HasHeader(data) {
		return openGVAS(data, box)
	}
	if sgb.HasHeader(data) {
		return openSGB(data, box)
	}
	if visionaire.HasHeader(data) {
		return openVisionaire(data, box)
	}
	if bytes.HasPrefix(data, lsdHeader) || ext == ".lsd" {
		return openLSD(data, box, db)
	}
	engine := rubyEngines[ext]
	if engine == "" {
		engine = "RPG Maker (Ruby Marshal)"
	}
	return openRuby(data, box, engine, db)
}

// Edit aplica uma alteração que pode ser desfeita. Se fn falhar, o save volta ao
// estado anterior.
func (f *File) Edit(fn func(Document) error) error {
	before, err := f.Doc.snapshot()
	if err != nil {
		return err
	}
	if err := fn(f.Doc); err != nil {
		return errors.Join(err, f.Doc.restore(before))
	}
	after, err := f.Doc.snapshot()
	if err != nil {
		return errors.Join(err, f.Doc.restore(before))
	}
	if bytes.Equal(before, after) {
		return nil
	}
	f.undo = trimUndo(append(f.undo, before), maxUndoBytes)
	f.redo = nil
	f.dirty = !bytes.Equal(after, f.saved)
	return nil
}

// trimUndo descarta os estados mais antigos, mas nunca o último.
func trimUndo(states [][]byte, most int) [][]byte {
	size := 0
	for _, state := range states {
		size += len(state)
	}
	for len(states) > maxUndo || len(states) > 1 && size > most {
		size -= len(states[0])
		states = slices.Delete(states, 0, 1)
	}
	return states
}

// Undo desfaz a última edição; devolve false se não houver.
func (f *File) Undo() (bool, error) { return f.travel(&f.undo, &f.redo) }

// Redo refaz a última edição desfeita; devolve false se não houver.
func (f *File) Redo() (bool, error) { return f.travel(&f.redo, &f.undo) }

func (f *File) travel(from, to *[][]byte) (bool, error) {
	if len(*from) == 0 {
		return false, nil
	}
	current, err := f.Doc.snapshot()
	if err != nil {
		return false, err
	}
	last := len(*from) - 1
	if err := f.Doc.restore((*from)[last]); err != nil {
		return false, err
	}
	f.dirty = !bytes.Equal((*from)[last], f.saved)
	*from = (*from)[:last]
	*to = append(*to, current)
	return true, nil
}

// CanUndo informa se há edições a desfazer.
func (f *File) CanUndo() bool { return len(f.undo) > 0 }

// CanRedo informa se há edições a refazer.
func (f *File) CanRedo() bool { return len(f.redo) > 0 }

// Dirty informa se há alterações não gravadas.
func (f *File) Dirty() bool { return f.dirty }

// Save grava em dst, ou no arquivo de origem se dst for vazio. O arquivo
// existente é copiado para .bak na primeira gravação da sessão, para que o
// backup continue sendo a versão anterior às edições. O que outro programa gravar lá
// depois também é copiado. Se o .bak for um arquivo desta sessão, a cópia ganha outro
// nome; Backup diz qual.
func (f *File) Save(dst string) error {
	if dst == "" {
		dst = f.Path
	}
	dst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	data, err := f.Doc.Bytes()
	if err != nil {
		return err
	}
	if _, err := f.Reread(filepath.Base(dst), data, f.DB); err != nil {
		return fmt.Errorf("o save gerado não pôde ser relido e não foi gravado: %w", err)
	}
	backup, err := f.Session.Write(dst, data)
	if err != nil {
		return err
	}
	f.Path, f.Backup, f.dirty = dst, backup, false
	f.saved, err = f.Doc.snapshot()
	return err
}

// Inventory lista os itens do save. Com all, inclui com quantidade zero os itens
// do banco do jogo que o save não tem.
func (f *File) Inventory(kind gamedb.Kind, all bool) []Item {
	items := f.Doc.Items(kind)
	if !all {
		return items
	}
	have := map[string]bool{}
	for _, it := range items {
		have[it.ID] = true
	}
	for _, e := range f.DB.Catalog(kind) {
		if id := strconv.Itoa(e.ID); !have[id] {
			items = append(items, Item{ID: id, Name: e.Name})
		}
	}
	return sortItems(items)
}

// UnlockAll dá quantity de cada item conhecido da categoria e devolve quantos
// mudaram.
func (f *File) UnlockAll(kind gamedb.Kind, quantity int) (int, error) {
	items := f.Inventory(kind, true)
	if len(items) == 0 {
		return 0, errors.New("nenhum item conhecido: o save está vazio nesta categoria e o banco de dados do jogo não foi encontrado")
	}
	err := f.Edit(func(d Document) error {
		for _, it := range items {
			if err := d.SetItem(kind, it.ID, quantity); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

func jsonOf(d Document) *jsonDoc {
	switch t := d.(type) {
	case *mvDoc:
		return t.jsonDoc
	case *genericDoc:
		return t.jsonDoc
	case *pgmmvDoc:
		return t.jsonDoc
	case *pixelCrushersDoc:
		return t.jsonDoc
	}
	return nil
}

// ExportTo grava em path o JSON de Export. Recusa o próprio save, que seria
// trocado por um JSON que o jogo não lê, sem backup.
func (f *File) ExportTo(path string) error {
	if fsutil.SameFile(path, f.Path) {
		return errors.New("escolha outro nome para o JSON: este é o próprio save")
	}
	return fsutil.WriteAtomic(path, f.Export())
}

// Export devolve o save em JSON legível. Só o de MV, MZ, JSON genérico e Easy
// Save 3 sem senha pode ser importado de volta; os outros formatos geram, para
// consulta, a árvore de dados inteira ou, se não a oferecem, um resumo.
func (f *File) Export() []byte {
	out := ojson.NewObject()
	if d := jsonOf(f.Doc); d != nil {
		out.Set("format", "json")
		out.Set("engine", d.engine)
		out.Set("compression", d.box.String())
		if d.box.pack != nil {
			out.Set("archive", d.box.pack.String())
		}
		out.Set("data", d.root)
		return ojson.MarshalIndent(out)
	}
	if d, ok := f.Doc.(*es3Doc); ok {
		out.Set("format", "json")
		out.Set("engine", d.Engine())
		out.Set("compression", d.box.String())
		if d.box.pack != nil {
			out.Set("archive", d.box.pack.String())
		}
		if d.lock != nil {
			out.Set("encrypted", true)
		}
		out.Set("data", d.export())
		return ojson.MarshalIndent(out)
	}
	if d, ok := f.Doc.(*tldDoc); ok {
		out.Set("format", "tree")
		out.Set("engine", d.engine)
		out.Set("data", d.export())
		return ojson.MarshalIndent(out)
	}
	if t, ok := f.Doc.(Tree); ok {
		if d, ok := t.(*acDoc); ok {
			t = d.withoutLists()
		}
		out.Set("format", "tree")
		out.Set("engine", f.Doc.Engine())
		out.Set("data", treeJSON(t, nil, Node{Kind: "object"}))
		return ojson.MarshalIndent(out)
	}
	out.Set("format", "summary")
	out.Set("engine", f.Doc.Engine())
	if gold, ok := f.Doc.Gold(); ok {
		out.Set("gold", gold)
	}
	list := func(key string, n int, fill func(i int, o *ojson.Object)) {
		a := &ojson.Array{}
		for i := range n {
			o := ojson.NewObject()
			fill(i, o)
			a.Items = append(a.Items, o)
		}
		out.Set(key, a)
	}
	actors := f.Doc.Actors()
	list("actors", len(actors), func(i int, o *ojson.Object) {
		o.Set("id", actors[i].ID)
		o.Set("name", actors[i].Name)
		for _, s := range actors[i].Stats {
			o.Set(s.Key, s.Value)
		}
	})
	for _, kind := range gamedb.Kinds {
		items := f.Doc.Items(kind)
		list(string(kind), len(items), func(i int, o *ojson.Object) {
			o.Set("id", items[i].ID)
			o.Set("name", items[i].Name)
			o.Set("quantity", items[i].Quantity)
		})
	}
	switches := f.Doc.Switches()
	list("switches", len(switches), func(i int, o *ojson.Object) {
		o.Set("id", switches[i].ID)
		o.Set("name", switches[i].Name)
		o.Set("value", switches[i].Value)
	})
	variables := f.Doc.Variables()
	list("variables", len(variables), func(i int, o *ojson.Object) {
		o.Set("id", variables[i].ID)
		o.Set("name", variables[i].Name)
		o.Set("value", variables[i].Value)
	})
	return ojson.MarshalIndent(out)
}

// Import converte um JSON exportado (por esta versão ou pela versão Python) nos
// bytes do save. compression, se não vazio, troca a do arquivo.
func Import(data []byte, compression string) ([]byte, error) {
	v, err := ojson.Parse(data)
	if err != nil {
		return nil, err
	}
	root, ok := v.(*ojson.Object)
	if !ok {
		return nil, errors.New("o JSON não tem um objeto na raiz")
	}
	box := container{outer: "none"}
	payload := v
	format, _ := field(root, "format").(string)
	if format != "" && format != "json" {
		return nil, fmt.Errorf("este JSON (%q) é só para consulta e não pode virar um save", format)
	}
	stored, hasBox := field(root, "compression").(string)
	if archive, ok := field(root, "archive").(string); ok && hasBox && compression == "" {
		return nil, fmt.Errorf("este JSON saiu de um pacote (%s), que o import não refaz; para gerar só o arquivo do save e colocá-lo no pacote, use --compression %s", archive, stored)
	}
	if encrypted, _ := field(root, "encrypted").(bool); encrypted && hasBox {
		return nil, errES3Import
	}
	if !hasBox && compression == "" {
		return nil, errors.New("o JSON não informa a compressão de origem; indique uma com --compression")
	}
	if hasBox {
		if inner, ok := root.Get("data"); ok {
			payload = inner
			if box, err = parseContainer(stored); err != nil {
				return nil, err
			}
			if enc, _ := field(root, "encoding").(string); enc == "lzstring" {
				box.inner = []string{"lzstring"}
			}
		}
	}
	if compression != "" {
		if box, err = parseContainer(compression); err != nil {
			return nil, err
		}
	}
	if text, ok := payload.(string); ok {
		return importES3(text, box)
	}
	out := box.encode(payload)
	// O lzstring só guarda texto: "lzstring+gzip", por exemplo, perderia dados.
	if _, _, err := decodeJSON(out); err != nil {
		return nil, fmt.Errorf("o save gerado com a compressão %q não pôde ser relido: %w", box, err)
	}
	return out, nil
}

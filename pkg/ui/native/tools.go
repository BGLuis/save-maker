package native

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/ojson"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// toolScan é o que os cartões precisam saber do disco, lido fora da thread da
// janela: ao abrir o jogo e ao fim de cada trabalho.
type toolScan struct {
	again string // pacote a extrair de novo, com a fila já vazia

	from  string // pasta que "Cifrar de volta" lê
	plain int    // arquivos dela que seriam cifrados
	why   string // por que não dá para cifrar
}

func scanTools(info *gameinfo.Info) toolScan {
	var s toolScan
	for _, a := range info.Archives {
		if _, err := os.Stat(a.Path); err != nil {
			continue
		}
		// A extração recusa um destino já usado: prefere o pacote que ainda não o tem.
		_, err := os.Stat(strings.TrimSuffix(a.Path, filepath.Ext(a.Path)) + "_extraido")
		if s.again == "" || err != nil {
			s.again = a.Path
		}
		if err != nil {
			break
		}
	}
	mz := info.Engine == "RPG Maker MZ"
	if !mz && info.Engine != "RPG Maker MV" {
		s.why = "Só para jogos RPG Maker MV e MZ"
		return s
	}
	if _, err := assets.FindKey(info.Root); err != nil {
		s.why = "Sem a chave: este jogo não informa nenhuma"
		return s
	}
	// Quem decifrou para outra pasta editou lá, não no jogo.
	for _, dir := range []string{info.Root + "_decifrado", info.Root} {
		if n := assets.Encryptable(dir, mz); n > 0 {
			s.from, s.plain = dir, n
			return s
		}
	}
	s.why = "Nada decifrado para cifrar: decifre e edite antes"
	return s
}

// encrypt cifra as imagens e os áudios de from numa pasta à parte, ao lado do
// jogo. A chave é a do jogo: a pasta decifrada não tem System.json.
func encrypt(info *gameinfo.Info, from string, progress func(done, total int, path string)) (assets.Result, error) {
	out := info.Root + "_cifrado"
	// Um link com esse nome poderia levar a gravação por cima dos originais.
	if st, err := os.Lstat(out); err == nil && !st.IsDir() {
		return assets.Result{}, fmt.Errorf("o destino %s já existe e não é uma pasta", out)
	}
	key, err := assets.FindKey(info.Root)
	if err != nil {
		return assets.Result{}, err
	}
	return assets.EncryptAll(from, info.Engine == "RPG Maker MZ", assets.Options{Key: key, Out: out, Progress: progress})
}

type toolCard struct {
	title, text string
	icon        *ui.SVG
	off, next   bool // indisponível; é o próximo passo
	run         func()
}

// openHere informa se o save aberto é deste jogo.
func (a *app) openHere() bool {
	if a.doc == nil {
		return false
	}
	rel, err := filepath.Rel(a.info.Root, a.doc.f.Path)
	return err == nil && filepath.IsLocal(rel)
}

func (a *app) toolCards() []toolCard {
	j, info := &a.job, a.info
	base := func(path string) string { return library.Printable(filepath.Base(path)) }
	// start leva a janela até o cartão grande, onde o trabalho aparece.
	start := func(step string) func() {
		return func() {
			a.run(step, false)
			a.job.reveal = true
		}
	}
	next := func(step string) bool { return len(j.queue) > 0 && j.queue[0] == step }

	unpacking := toolCard{title: "Desempacotar", icon: iconPackage}
	switch n := j.packages(); {
	case n > 0:
		unpacking.text = number(n) + plural(n, " pacote: ", " pacotes; o próximo é ") + base(j.queue[0])
		unpacking.next, unpacking.run = next(j.queue[0]), start(j.queue[0])
	case j.found.again != "":
		unpacking.text = "Extrair " + base(j.found.again) + " de novo"
		unpacking.run = start(j.found.again)
	case len(info.Archives) > 0:
		unpacking.text, unpacking.off = "O pacote não está mais na pasta", true
	default:
		unpacking.text, unpacking.off = "Nada empacotado neste jogo", true
	}

	decrypting := toolCard{title: "Decifrar imagens e áudios", icon: iconEye, next: next(decryptStep), run: start(decryptStep)}
	if n := info.Encrypted; n > 0 {
		decrypting.text = number(n) + plural(n, " arquivo", " arquivos") + ", para outra pasta"
	} else {
		decrypting.text, decrypting.off = "Nada cifrado neste jogo", true
	}

	encrypting := toolCard{title: "Cifrar de volta", icon: iconShield, text: j.found.why, off: j.found.why != "", run: start(encryptStep)}
	if n := j.found.plain; !encrypting.off {
		from := " do próprio jogo"
		if j.found.from != info.Root {
			from = " da pasta _decifrado"
		}
		encrypting.text = number(n) + plural(n, " arquivo", " arquivos") + from + ", para a pasta _cifrado"
	}

	importing := toolCard{title: "Importar JSON", icon: iconImport, text: "Um JSON exportado volta a ser save", run: a.importJSON}
	switch info.Engine {
	case "RPG Maker XP", "RPG Maker VX", "RPG Maker VX Ace", "RPG Maker 2000/2003", "Wolf RPG Editor":
		importing.text, importing.off = "O JSON dos saves deste motor não volta a ser save", true
	}

	cards := []toolCard{unpacking, decrypting, encrypting}
	if a.openHere() {
		cards = append(cards, toolCard{title: "Exportar JSON", icon: iconBraces, text: a.doc.name + " em texto legível", run: a.export})
	}
	return append(cards, importing)
}

// tools são os cartões das ferramentas, na tela do jogo aberto.
func (a *app) tools(c *ui.Context, p palette, width float32) {
	cards := a.toolCards()
	cols := 2
	if width-sidebarWidth-2*28 >= 760 {
		cols = 3
	}
	ui.Row(c).Shrink(0).Gap(12).Children(func() {
		heading(c, "Ferramentas", 15).Grow(1)
		ui.Text(c, "Nenhuma ferramenta apaga os arquivos originais").FontSize(12).TextColor(p.muted).SingleLine().Shrink(1)
	})
	busy := a.job.state == working
	grid(c, len(cards), cols, func(i int) {
		t := cards[i]
		bg, fg, border := p.raised, p.secondary, p.border
		switch {
		case t.off || busy:
			fg = p.muted
		case t.next:
			bg, fg, border = over(p.raised, p.goldSubtle), p.goldText, p.borderStrong
		}
		b := actionCard(c, p, t.title, t.text, t.icon, bg, fg, t.off || busy).Border(1, border).Disabled(t.off || busy)
		if t.off || busy {
			b.Cursor(ui.CursorDefault)
		}
		if b.Clicked() {
			t.run()
		}
	})
}

func pickJSON() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Importar JSON", Filters: []mygo.FileFilter{
		{Name: "JSON", Extensions: []string{"json"}}, {Name: "Todos os arquivos", Extensions: []string{"*"}},
	}})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// readExport converte o JSON exportado em path nos bytes do save e devolve o
// motor que o gravou.
func readExport(path string) (raw []byte, engine string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	v, err := ojson.Parse(data)
	if err != nil {
		return nil, "", fmt.Errorf("não é um JSON válido: %w", err)
	}
	root, ok := v.(*ojson.Object)
	if !ok {
		return nil, "", errors.New("não é um JSON exportado por este programa")
	}
	text := func(key string) string {
		v, _ := root.Get(key)
		s, _ := v.(string)
		return s
	}
	// Os erros de save.Import para estes dois casos mandam usar opções do terminal.
	// Os de outro formato, só para consulta, ele explica bem.
	if format := text("format"); format == "" || format == "json" {
		if text("compression") == "" {
			return nil, "", errors.New("não é um JSON exportado por este programa")
		}
		if text("archive") != "" {
			return nil, "", errors.New("o save dele fica dentro de um pacote ZIP ou TAR, que o Mimic não remonta")
		}
	}
	raw, err = save.Import(data, "")
	return raw, text("engine"), err
}

// importTarget sugere onde gravar: o save do jogo com o nome do JSON ou, sem
// ele, um arquivo ao lado do JSON.
func importTarget(path, engine string, slots []library.Slot) string {
	name := filepath.Base(path)
	if strings.EqualFold(filepath.Ext(name), ".json") {
		name = name[:len(name)-len(".json")]
	}
	if filepath.Ext(name) == "" {
		switch {
		case strings.HasSuffix(engine, "MZ") && !strings.HasSuffix(engine, "MV/MZ"):
			name += ".rmmzsave"
		case strings.HasPrefix(engine, "RPG Maker"):
			name += ".rpgsave"
		case strings.HasPrefix(engine, "Easy Save"):
			name += ".es3"
		default:
			name += "_importado.json"
		}
	}
	if i := slices.IndexFunc(slots, func(s library.Slot) bool { return s.Filename == name }); i >= 0 {
		return slots[i].Path
	}
	return filepath.Join(filepath.Dir(path), name)
}

// importJSON pergunta o JSON e o destino e grava o save convertido.
func (a *app) importJSON() {
	if a.picking {
		return
	}
	a.picking = true
	info, slots := a.info, slices.Clone(a.slots)
	go func() {
		var raw []byte
		var dst, engine string
		path, err := a.jsonDialog()
		if err == nil && path != "" {
			if raw, engine, err = readExport(path); err == nil {
				dst, err = a.saveDialog("Gravar o save importado", importTarget(path, engine, slots))
			}
		}
		if err == nil && dst != "" {
			// Um destino que o jogo não conseguiria ler não é gravado.
			switch _, bad := save.Decode(filepath.Base(dst), raw, nil); {
			case sameFile(dst, path):
				err = errors.New("escolha outro nome: este é o próprio JSON")
			case bad != nil:
				err = fmt.Errorf("o save gerado não serve para %s: %w", filepath.Base(dst), bad)
			}
		}
		a.post(func() {
			a.picking = false
			switch {
			case err != nil:
				a.notice = "Não consegui importar: " + library.Printable(err.Error())
			case dst == "":
			case a.doc != nil && sameFile(dst, a.doc.f.Path):
				// O editor não pode ficar com o conteúdo de antes.
				a.whenSafe(func() { a.writeImport(info, dst, raw) }, func() {})
			default:
				a.writeImport(info, dst, raw)
			}
		})
	}()
}

// writeImport grava o save importado, com cópia do que havia, e o anuncia no
// cartão grande. Se era o save aberto, relê.
func (a *app) writeImport(info *gameinfo.Info, dst string, raw []byte) {
	_, missing := os.Stat(dst)
	open := a.doc != nil && sameFile(dst, a.doc.f.Path)
	err := fsutil.Backup(dst)
	if err == nil {
		err = fsutil.WriteAtomic(dst, raw)
	}
	if err != nil {
		a.notice = "Não consegui importar: " + library.Printable(err.Error())
		return
	}
	if open {
		f, err := save.Open(dst)
		if err != nil {
			a.notice = "Importei, mas não consegui reler o save: " + library.Printable(err.Error())
			return
		}
		a.doc = newOpenSave(f, modTime(f.Path))
	}
	a.scanSlots()
	if a.info != info || a.screen != gameView || a.job.state == working {
		a.notice = "Save importado em " + library.Printable(filepath.Base(dst))
		return
	}
	a.job = job{
		queue: a.job.queue, found: a.job.found, id: a.job.id + 1,
		state: finished, step: importStep, out: dst, kept: missing == nil, reveal: true,
	}
	a.chew(chomping)
}

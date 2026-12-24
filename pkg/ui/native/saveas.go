package native

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
)

// saveAs grava o save aberto noutro arquivo, que passa a ser o save aberto.
func (a *app) saveAs() {
	d := a.doc
	if a.picking || d == nil || d.leaving || d.typed() && !a.applyTyped() {
		return
	}
	a.picking = true
	current := d.f.Path
	go func() {
		path, err := a.saveDialog("Salvar como", current)
		a.post(func() {
			a.picking = false
			switch {
			case err != nil:
				a.notice = "Não consegui abrir o diálogo: " + library.Printable(err.Error())
			case path == "":
			case a.doc != d || d.leaving:
				a.notice = "Outro save foi aberto enquanto isso. Nada foi gravado com o nome novo."
			case sameFile(path, d.f.Path):
				a.saveDoc()
			default:
				a.saveCopy(path)
			}
		})
	}()
}

// copyName confere o nome escolhido. O formato é o mesmo do original, e a
// extensão diz ao jogo, e à releitura, que formato é.
func copyName(path, original string) (string, error) {
	want := filepath.Ext(original)
	// Só pela extensão se sabe que um .es3 tem senha: um "Copia.bak" não abriria mais.
	if strings.EqualFold(want, ".bak") && save.IsES3Name(original) {
		if save.IsES3Name(path) {
			return path, nil
		}
		want = ".es3"
	}
	switch ext := filepath.Ext(path); {
	case want == "" || strings.EqualFold(ext, want):
		return path, nil
	case ext != "":
		return "", errors.New("use a extensão " + want + ", a do save aberto")
	}
	path += want
	// O diálogo não perguntou sobre este nome, só sobre o que foi escrito.
	if _, err := os.Lstat(path); err == nil {
		return "", errors.New(filepath.Base(path) + " já existe: escolha-o no diálogo para trocá-lo")
	}
	return path, nil
}

func (a *app) saveCopy(path string) {
	d := a.doc
	path, err := copyName(path, d.f.Path)
	if err != nil {
		a.notice = "Não consegui salvar: " + library.Printable(err.Error())
		return
	}
	if !a.saveTo(path) {
		return
	}
	d.name = library.Printable(filepath.Base(d.f.Path))
	a.notice = "Salvo como " + d.name
	if kept := strings.TrimPrefix(d.f.Backup, d.f.Path); kept != "" && kept != ".bak" {
		a.notice += " (o anterior ficou na cópia " + kept + ")"
	}
	if err := a.lib.Opened(d.f.Path, d.f.Doc.Engine(), d.f.DB.Title, d.f.DB.Dir); err != nil {
		a.notice += ", mas a biblioteca não foi gravada: " + library.Printable(err.Error())
	}
}

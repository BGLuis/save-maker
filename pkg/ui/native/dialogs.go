package native

import (
	"os"
	"strings"

	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/BGLuis/save-maker/pkg/unpack"
	"github.com/egoist/mygo"
)

// openDialog devolve o caminho escolhido; vazio se cancelado.
func openDialog(o mygo.OpenDialogOptions) (string, error) {
	paths, err := mygo.Dialog.Open(o)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func pickFile() (string, error) {
	var ext []string
	for _, e := range append(save.Extensions, ".rgssad", ".rgss2a", ".rgss3a", ".wolf", ".exe") {
		ext = append(ext, strings.TrimPrefix(e, "."))
	}
	return openDialog(mygo.OpenDialogOptions{Title: "Abrir save ou pacote", Filters: []mygo.FileFilter{
		{Name: "Saves e pacotes", Extensions: ext}, {Name: "Todos os arquivos", Extensions: []string{"*"}},
	}})
}

func pickFolder() (string, error) {
	return openDialog(mygo.OpenDialogOptions{Title: "Abrir pasta do jogo", Directory: true})
}

func pickJSON() (string, error) {
	return openDialog(mygo.OpenDialogOptions{Title: "Importar JSON", Filters: []mygo.FileFilter{
		{Name: "JSON", Extensions: []string{"json"}}, {Name: "Todos os arquivos", Extensions: []string{"*"}},
	}})
}

// isGame informa se o caminho deve abrir a tela do jogo, e não o editor.
func isGame(path string) bool {
	info, err := os.Stat(path)
	return err == nil && (info.IsDir() || unpack.Kind(path) != "")
}

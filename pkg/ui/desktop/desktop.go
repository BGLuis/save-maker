// Package desktop é a interface gráfica do Save Maker.
package desktop

import (
	"embed"
	"fmt"
	"io/fs"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo"
)

//go:embed dist
var distFS embed.FS

// Run abre a janela. path pode ser um save, uma pasta de jogo ou vazio.
func Run(lib *library.Library, path string) error {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return fmt.Errorf("falha ao carregar a interface: %w", err)
	}
	mygo.SetFrontend(sub)
	svc := NewService(lib, path)
	mygo.BindAs("Maker", svc)

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Save Maker", Width: 1120, Height: 740, MinWidth: 860, MinHeight: 560, URL: "/",
		})
		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) > 0 {
				_ = fileDropped.Broadcast(e.Paths[0])
			}
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			if !svc.dirty() {
				return
			}
			e.PreventDefault()
			// O diálogo bloqueia até a resposta, e este ouvinte roda na thread da
			// janela.
			go func() {
				r, err := mygo.Dialog.Message(mygo.MessageOptions{
					Parent: win, Type: mygo.MessageWarning, Title: "Save Maker",
					Message: "Há alterações não gravadas. Sair e descartá-las?",
					Buttons: []string{"Continuar editando", "Descartar e sair"}, DestructiveButtons: []int{1},
				})
				if err == nil && r.Button == 1 {
					win.Destroy()
				}
			}()
		})
	})
	return mygo.App.Run()
}

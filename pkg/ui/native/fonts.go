package native

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	sans    = "Geist"
	display = "Dela Gothic One"
	mono    = "JetBrains Mono"
)

var (
	//go:embed assets/fonts/Geist-400.ttf
	geist400 []byte
	//go:embed assets/fonts/Geist-500.ttf
	geist500 []byte
	//go:embed assets/fonts/Geist-600.ttf
	geist600 []byte
	//go:embed assets/fonts/DelaGothicOne-Latin.ttf
	delaGothic []byte
	//go:embed assets/fonts/JetBrainsMono-400.ttf
	jetbrains []byte
)

// Só a janela nativa registra as fontes, para não pesar nos outros comandos.
var registerFonts = sync.OnceFunc(func() {
	for _, f := range []struct {
		family string
		data   []byte
	}{{sans, geist400}, {sans, geist500}, {sans, geist600}, {display, delaGothic}, {mono, jetbrains}} {
		// As fontes vêm dentro do binário: um erro aqui é defeito da compilação.
		if err := ui.RegisterFont(f.data, f.family); err != nil {
			panic(err)
		}
	}
})

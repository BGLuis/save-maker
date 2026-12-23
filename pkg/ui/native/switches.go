package native

import (
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

type switchState struct{}

func (*switchState) typed() bool               { return false }
func (*switchState) check(*app) bool           { return true }
func (*switchState) store(save.Document) error { return nil }
func (*switchState) settle()                   {}
func (*switchState) sync(*openSave)            {}

func (d *openSave) hasSwitches() bool {
	return d.has(save.SectionSwitches) || d.has(save.SectionVariables)
}

// showSwitch leva a janela até a linha do switch id.
func (a *app) showSwitch(id int) { a.screen = switchesView }

// showVariable leva a janela até a linha da variável id.
func (a *app) showVariable(id int) { a.screen = switchesView }

func (a *app) switches(c *ui.Context, p palette) {}

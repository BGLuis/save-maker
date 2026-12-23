package native

import (
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

type treeState struct{}

func (*treeState) typed() bool               { return false }
func (*treeState) check(*app) bool           { return true }
func (*treeState) store(save.Document) error { return nil }
func (*treeState) settle()                   {}
func (*treeState) sync(*openSave)            {}

func (d *openSave) hasTree() bool {
	_, ok := d.f.Doc.(save.Tree)
	return ok
}

// showNode abre os pais de path e leva a janela até o nó.
func (a *app) showNode(path []string) { a.screen = treeView }

func (a *app) tree(c *ui.Context, p palette) {}

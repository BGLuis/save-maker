package save

import (
	"slices"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// TreeOnly é a base dos formatos sem os dados do RPG Maker, editados só pela
// árvore. O formato a incorpora e implementa Tree e o restante de Document:
// Engine, Container, Bytes, snapshot e restore.
type TreeOnly struct{}

func (TreeOnly) Missing() []Section {
	return []Section{SectionItems, SectionWeapons, SectionArmors, SectionParty, SectionSwitches, SectionVariables}
}

func (TreeOnly) Gold() (int, bool)                      { return 0, false }
func (TreeOnly) SetGold(int) error                      { return ErrUnsupported }
func (TreeOnly) Progress() (string, int)                { return "", 0 }
func (TreeOnly) Actors() []Actor                        { return nil }
func (TreeOnly) SetActor(string, string, int) error     { return ErrUnsupported }
func (TreeOnly) Items(gamedb.Kind) []Item               { return nil }
func (TreeOnly) SetItem(gamedb.Kind, string, int) error { return ErrUnsupported }
func (TreeOnly) Switches() []Switch                     { return nil }
func (TreeOnly) SetSwitch(int, bool) error              { return ErrUnsupported }
func (TreeOnly) Variables() []Variable                  { return nil }
func (TreeOnly) SetVariable(int, string) error          { return ErrUnsupported }

// treeJSON converte em JSON o nó em path e tudo abaixo dele.
func treeJSON(t Tree, path []string, n Node) any {
	switch n.Kind {
	case "object", "array":
		children, err := t.Children(path)
		if err != nil {
			// Aparece no arquivo para que a falta dos valores não passe despercebida.
			return "erro: " + err.Error()
		}
		obj, arr := ojson.NewObject(), &ojson.Array{}
		for _, c := range children {
			v := treeJSON(t, append(slices.Clone(path), c.Key), c)
			if n.Kind == "array" {
				arr.Items = append(arr.Items, v)
			} else {
				obj.Set(c.Key, v)
			}
		}
		if n.Kind == "array" {
			return arr
		}
		return obj
	case "string":
		return n.Value
	}
	// NaN e infinito não existem em JSON e saem como texto.
	if v, err := ojson.Parse([]byte(n.Value)); err == nil {
		return v
	}
	return n.Value
}

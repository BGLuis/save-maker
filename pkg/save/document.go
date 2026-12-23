// Package save abre, edita e grava saves de RPG Maker (2000 a MZ), Wolf RPG e
// saves em JSON por uma interface única.
package save

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Stat é um atributo de personagem.
type Stat struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Value    int    `json:"value"`
	ReadOnly bool   `json:"readOnly"`
	// Base é o valor que a classe dá no nível, ao qual um bônus se soma. Só o
	// MV, o MZ e o VX Ace o informam, e só com o banco do jogo.
	Base *int `json:"base,omitempty"`
}

// Actor é um personagem do save.
type Actor struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	InParty bool   `json:"inParty"`
	Stats   []Stat `json:"stats"`
}

// Stat devolve o valor de um atributo.
func (a Actor) Stat(key string) (int, bool) {
	for _, s := range a.Stats {
		if s.Key == key {
			return s.Value, true
		}
	}
	return 0, false
}

// Item é uma entrada do inventário.
type Item struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

// Switch é um switch global.
type Switch struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Value bool   `json:"value"`
}

// Variable é uma variável global. Fixed marca valores compostos, que só podem
// ser vistos.
type Variable struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Value string `json:"value"`
	Fixed bool   `json:"fixed"`
}

// ErrUnsupported indica que o formato não guarda ou não localiza o dado pedido.
var ErrUnsupported = errors.New("este formato de save não oferece esse dado para edição")

// Section é uma parte do save que as interfaces mostram em separado.
type Section string

// Os valores são os mesmos ids das seções da página (dist/app.js).
const (
	SectionItems     = Section(gamedb.Items)
	SectionWeapons   = Section(gamedb.Weapons)
	SectionArmors    = Section(gamedb.Armors)
	SectionParty     = Section("party")
	SectionSwitches  = Section("switches")
	SectionVariables = Section("variables")
)

// Document é um save decodificado.
type Document interface {
	Engine() string
	// Container descreve a compressão ou codificação do arquivo.
	Container() string
	Bytes() ([]byte, error)
	// Missing lista as seções que o formato não guarda ou não localiza. Uma seção
	// vazia que aceita edição não entra na lista: um save sem armas ainda pode
	// ganhar uma.
	Missing() []Section

	Gold() (int, bool)
	SetGold(value int) error
	Progress() (playtime string, steps int)
	Actors() []Actor
	SetActor(id, key string, value int) error
	Items(kind gamedb.Kind) []Item
	SetItem(kind gamedb.Kind, id string, quantity int) error
	Switches() []Switch
	SetSwitch(id int, on bool) error
	Variables() []Variable
	SetVariable(id int, value string) error

	snapshot() ([]byte, error)
	restore(snapshot []byte) error
}

func checkID(id int) error {
	if id < 1 || id > 1<<20 {
		return fmt.Errorf("id %d inválido", id)
	}
	return nil
}

func clock(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func itemName(db *gamedb.DB, kind gamedb.Kind, id string) string {
	if n, err := strconv.Atoi(id); err == nil {
		if name := db.ItemName(kind, n); name != "" {
			return name
		}
	}
	return fmt.Sprintf("%s #%s", kind.Label(), id)
}

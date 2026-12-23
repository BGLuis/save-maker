package save

import (
	"errors"
	"slices"
)

// Quick é uma ação rápida sobre o grupo.
type Quick string

const (
	Heal     Quick = "heal"
	LevelUp  Quick = "level"
	MaxStats Quick = "stats"
)

const (
	levelStep = 5
	maxLevel  = 99
	maxBonus  = 999
)

// QuickLabels descreve as ações na ordem de exibição.
var QuickLabels = []struct {
	Action Quick
	Label  string
}{
	{Heal, "Curar o grupo"},
	{LevelUp, "Subir 5 níveis"},
	{MaxStats, "Atributos no máximo (999)"},
}

// Pares de atributo atual e máximo, conforme o que cada motor grava.
var pools = []struct{ current, max []string }{
	{[]string{"hp"}, []string{"mhp", "maxhp", "max_hp"}},
	{[]string{"mp", "sp"}, []string{"mmp", "maxmp", "max_mp"}},
}

// Quick aplica uma ação aos personagens do grupo, ou a todos se o save não diz
// quem está no grupo. É desfeita como uma única edição.
func (f *File) Quick(action Quick) error {
	actors := f.Doc.Actors()
	if party := slices.DeleteFunc(slices.Clone(actors), func(a Actor) bool { return !a.InParty }); len(party) > 0 {
		actors = party
	}
	return f.apply(action, actors)
}

// QuickFor aplica a ação só aos personagens de ids, como uma única edição.
func (f *File) QuickFor(action Quick, ids ...string) error {
	actors := slices.DeleteFunc(f.Doc.Actors(), func(a Actor) bool { return !slices.Contains(ids, a.ID) })
	return f.apply(action, actors)
}

// Applies informa se a ação tem o que fazer neste personagem.
func Applies(a Actor, action Quick) bool { return len(targets(a, action)) > 0 }

func (f *File) apply(action Quick, actors []Actor) error {
	changed := false
	err := f.Edit(func(d Document) error {
		for _, a := range actors {
			for key, value := range targets(a, action) {
				if err := d.SetActor(a.ID, key, value); err != nil {
					return err
				}
				changed = true
			}
		}
		return nil
	})
	if err != nil || changed {
		return err
	}
	if action == Heal {
		return errors.New("o HP máximo não é conhecido: este save não o guarda e o banco de dados do jogo não foi encontrado")
	}
	return ErrUnsupported
}

func targets(a Actor, action Quick) map[string]int {
	out := map[string]int{}
	switch action {
	case Heal:
		for _, p := range pools {
			for _, c := range p.current {
				for _, m := range p.max {
					if full, ok := a.Stat(m); ok && full > 0 {
						if now, ok := a.Stat(c); ok {
							// O máximo calculado não conta o equipamento: o herói pode
							// estar acima dele, e curar não tira HP.
							out[c] = max(now, full)
						}
					}
				}
			}
		}
	case LevelUp:
		if level, ok := a.Stat("level"); ok && level < maxLevel {
			out["level"] = min(level+levelStep, maxLevel)
		}
	case MaxStats:
		combat := []string{"atk", "def", "mat", "mdf", "agi", "luk", "spi", "str", "dex", "int"}
		for _, s := range a.Stats {
			if !s.ReadOnly && (slices.Contains(combat, s.Key) || len(s.Key) == 8 && slices.Contains(combat, s.Key[:3])) {
				out[s.Key] = max(s.Value, maxBonus)
			}
		}
	}
	return out
}

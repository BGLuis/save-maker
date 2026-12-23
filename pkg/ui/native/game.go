package native

import (
	"cmp"
	"slices"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

// nextSteps são os passos de info que esta janela mostra: os de pacotes, cifrados
// e saves. Os demais ficam de fora.
func nextSteps(info *gameinfo.Info) []string {
	n := len(info.Archives)
	if info.Encrypted > 0 {
		n++
	}
	if info.Saves > 0 {
		n++
	}
	return info.Steps[:min(n, len(info.Steps))]
}

type advice struct {
	icon                 *ui.SVG
	title                string
	count                int
	unit, command, after string
}

// nextStep escolhe o que fazer primeiro: pacotes, depois cifrados, depois saves.
func nextStep(info *gameinfo.Info) advice {
	// command tira o comando do texto de um passo, "Ação: comando".
	command := func() string {
		if steps := nextSteps(info); len(steps) > 0 {
			_, cmd, _ := strings.Cut(steps[0], ": ")
			return library.Printable(cmd)
		}
		return ""
	}
	plural := func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	}
	switch {
	case len(info.Archives) > 0:
		n := len(info.Archives)
		return advice{iconPackage, "Próximo passo: desempacotar", n, plural(n, "pacote no jogo", "pacotes no jogo"), command(),
			plural(n, "Rode o comando no terminal. O pacote original continua no lugar.",
				"Rode o comando no terminal e repita para os outros pacotes.")}
	case info.Encrypted > 0:
		return advice{iconEye, "Próximo passo: decifrar", info.Encrypted,
			plural(info.Encrypted, "imagem ou áudio cifrado", "imagens e áudios cifrados"), command(),
			"Depois disso, os arquivos abrem em qualquer programa."}
	case info.Saves > 0:
		return advice{iconSave, "Próximo passo: editar um save", info.Saves,
			plural(info.Saves, "save encontrado", "saves encontrados"), "", editorMissing}
	}
	return advice{icon: iconCheck, title: "Nada a fazer por aqui",
		after: "Não há pacotes, arquivos cifrados nem saves neste jogo."}
}

// sideBySide é a largura da janela a partir da qual o diagnóstico cabe ao lado.
const sideBySide = 1100

func (a *app) gameScreen(c *ui.Context, p palette, over bool) {
	info := a.info
	width, _ := c.Size()
	body := ui.Column(c).Padding(24, 28).Gap(20).AlignItems(ui.Stretch)
	if width >= sideBySide {
		body.Row().AlignItems(ui.Start)
	}
	body.Children(func() {
		step := nextStep(info)
		card := a.jawCard(c.Key(info.Root), p, gameJaw, over, func() {
			content := ui.Column(c).MinHeight(240-gameJaw.teeth).Margin(0, 0, gameJaw.teeth, 0).Padding(20).Gap(12)
			// O cartão vem do da tela inicial; o texto espera ele chegar perto.
			content.Opacity(content.Keyframes("in", []ui.Keyframe{{}, {At: 60e6}, {At: 320e6, Value: 1}}))
			content.Children(func() {
				ui.Row(c).Gap(10).Children(func() {
					ui.Row(c).Size(32, 32).Radius(8).Center().Background(p.raised).Children(func() {
						ui.Row(c).Size(32, 32).Radius(8).Center().Background(p.goldSubtle).Children(func() {
							ui.Icon(c, step.icon).FontSize(16).TextColor(p.goldText)
						})
					})
					heading(c, step.title, 15).Shrink(1)
				})
				if step.count > 0 {
					ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(10).Children(func() {
						heading(c, number(step.count), 34)
						ui.Text(c, step.unit)
					})
				}
				if step.command != "" {
					ui.Box(c).Padding(8, 12).Radius(8).Background(p.raised).Border(1, p.borderStrong).Children(func() {
						ui.Text(c, step.command).Font(mono).FontSize(13).TextColor(p.text).Selectable().SelectionColor(p.gold.Alpha(0.35))
					})
				}
				ui.Text(c, step.after).FontSize(13)
			})
		})
		if width >= sideBySide {
			card.Grow(1).Basis(0)
		}
		panel := ui.Column(c).Shrink(0).Padding(20, 20, 8, 20).Radius(12).Background(p.surface).Border(1, p.border)
		if width >= sideBySide {
			panel.Width(400).MinHeight(240)
		}
		// Espera o cartão, que ainda passa por aqui ao vir da tela inicial.
		panel.Opacity(panel.Keyframes("in", []ui.Keyframe{{}, {At: 220e6}, {At: 400e6, Value: 1}}))
		panel.Children(func() {
			heading(c, "Diagnóstico", 15).Margin(0, 0, 10, 0)
			packages := "Nenhum"
			if n := len(info.Archives); n > 0 {
				var kinds []string
				for _, ar := range info.Archives {
					kinds = append(kinds, ar.Kind)
				}
				slices.Sort(kinds)
				packages = number(n) + " (" + strings.Join(slices.Compact(kinds), ", ") + ")"
			}
			for _, row := range []struct {
				icon         *ui.SVG
				label, value string
			}{
				{iconGamepad, "Motor", cmp.Or(info.Engine, "não reconhecido")},
				{iconPackage, "Pacotes", packages},
				{iconEye, "Arquivos cifrados", number(info.Encrypted)},
				{iconSave, "Saves", number(info.Saves)},
			} {
				ui.Row(c).Height(41).Gap(10).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
					ui.Icon(c, row.icon).FontSize(16).TextColor(p.muted)
					ui.Text(c, row.label).TextColor(p.secondary).Grow(1)
					ui.Text(c, row.value).Font(mono).FontSize(13).SingleLine().Shrink(1)
				})
			}
		})
	})
}

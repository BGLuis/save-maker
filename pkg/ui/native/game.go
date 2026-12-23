package native

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/egoist/mygo/ui"
)

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// stepsLeft conta o que ainda há para fazer no jogo aberto.
func (a *app) stepsLeft() int {
	n := len(a.job.queue)
	if a.info.Saves > 0 {
		n++
	}
	return n
}

// cardTitle é a primeira linha do cartão: o ícone e o que ele anuncia.
func cardTitle(c *ui.Context, p palette, icon *ui.SVG, title string) {
	ui.Row(c).Gap(10).Children(func() {
		ui.Row(c).Size(32, 32).Shrink(0).Radius(8).Center().Background(over(p.raised, p.goldSubtle)).Children(func() {
			ui.Icon(c, icon).FontSize(16).TextColor(p.goldText)
		})
		heading(c, title, 15).Shrink(1).MaxLines(2)
	})
}

// cardCount é o número grande do cartão; extra vem na mesma linha.
func cardCount(c *ui.Context, n int, unit string, extra func()) {
	ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(10).Children(func() {
		heading(c, number(n), 34)
		ui.Text(c, unit)
		if extra != nil {
			extra()
		}
	})
}

func cardButtons(c *ui.Context, buttons func()) {
	ui.Row(c).Wrap().Gap(8).Children(buttons)
}

func cardNote(c *ui.Context, s string) { ui.Text(c, s).FontSize(13) }

// stepCard monta o conteúdo do cartão: o próximo passo ou o trabalho.
func (a *app) stepCard(c *ui.Context, p palette) {
	j := &a.job
	icon := iconPackage
	switch j.step {
	case decryptStep:
		icon = iconEye
	case encryptStep:
		icon = iconShield
	}
	switch j.state {
	case working:
		a.workingCard(c, p, icon)
	case finished:
		title, after, folder := "Tudo para fora", "Os originais continuam no lugar.", j.out
		switch j.step {
		case decryptStep:
			title = "Tudo decifrado"
		case encryptStep:
			title, after = "Tudo cifrado", "Só os cifrados estão lá: copie-os sobre o jogo para usar. O jogo não mudou."
		case importStep:
			title, after, folder = "Save importado", "", filepath.Dir(j.out)
			if j.kept {
				after = "O anterior ficou na cópia .bak."
			}
		}
		cardTitle(c, p, iconCheck, title)
		if j.step != importStep {
			cardCount(c, j.done, plural(j.done, "arquivo pronto", "arquivos prontos"), nil)
		}
		home, _ := os.UserHomeDir()
		ui.Text(c, strings.TrimSpace("Em "+library.Printable(tilde(j.out, home))+". "+after)).FontSize(13).MaxLines(5)
		cardButtons(c, func() {
			if j.step == importStep && outlineButton(c, p, "Abrir", iconFile).Clicked() {
				a.open(j.out)
			}
			if outlineButton(c, p, "Abrir pasta", iconFolder).Clicked() {
				a.openFolder(folder)
			}
			if a.stepsLeft() > 0 && outlineButton(c, p, "Próximo passo", nil).Clicked() {
				j.state = ready
			}
		})
	case failed:
		cardTitle(c, p, icon, "Não deu para mastigar")
		ui.Text(c, j.err).FontSize(13).MaxLines(5).Selectable()
		cardButtons(c, func() {
			if outlineButton(c, p, "Tentar de novo", nil).Clicked() {
				a.run(j.step, j.inPlace)
			}
			// Pular deixa o passo para quando o jogo for aberto de novo.
			others := a.stepsLeft() > 1 || a.stepsLeft() == 1 && !slices.Contains(j.queue, j.step)
			if others && outlineButton(c, p, "Próximo passo", nil).Clicked() {
				j.drop(j.step)
				j.state = ready
			}
		})
	default:
		a.readyCard(c, p)
	}
}

func (a *app) readyCard(c *ui.Context, p palette) {
	info := a.info
	switch {
	case a.job.packages() > 0:
		pkg, n := a.job.queue[0], a.job.packages()
		cardTitle(c, p, iconPackage, "Próximo passo: desempacotar")
		cardCount(c, n, plural(n, "pacote no jogo", "pacotes no jogo"), nil)
		cardButtons(c, func() {
			if outlineButton(c, p, "Desempacotar "+library.Printable(filepath.Base(pkg)), nil).MaxWidthPercent(100).Clicked() {
				a.run(pkg, false)
			}
		})
		cardNote(c, "O pacote original continua no lugar.")
	case len(a.job.queue) > 0:
		cardTitle(c, p, iconEye, "Próximo passo: decifrar")
		cardCount(c, info.Encrypted, plural(info.Encrypted, "imagem ou áudio cifrado", "imagens e áudios cifrados"), nil)
		cardButtons(c, func() {
			if outlineButton(c, p, "Decifrar para outra pasta", nil).Clicked() {
				a.run(decryptStep, false)
			}
			if outlineButton(c, p, "Decifrar dentro do jogo", nil).Clicked() {
				a.run(decryptStep, true)
			}
		})
		cardNote(c, "Dentro do jogo, os cifrados são mantidos e o System.json é ajustado, com cópia .bak.")
	case info.Saves > 0:
		cardTitle(c, p, iconSave, "Próximo passo: editar um save")
		cardCount(c, info.Saves, plural(info.Saves, "save encontrado", "saves encontrados"), nil)
		if len(a.slots) > 0 {
			cardNote(c, "Escolha um save abaixo.")
		} else {
			cardNote(c, "Solte o arquivo de um save na janela para editar.")
		}
	default:
		cardTitle(c, p, iconCheck, "Nada a fazer por aqui")
		cardNote(c, "Não há pacotes, arquivos cifrados nem saves neste jogo.")
	}
}

func (a *app) workingCard(c *ui.Context, p palette, icon *ui.SVG) {
	j := &a.job
	title := "Mastigando " + library.Printable(filepath.Base(j.step))
	if j.step == decryptStep || j.step == encryptStep {
		title = "Mastigando imagens e áudios"
	}
	cardTitle(c, p, icon, title)
	// O total de um pacote só se sabe no primeiro aviso de progresso.
	unit, part := "arquivos", float32(0)
	if j.total > 0 {
		unit = "de " + number(j.total) + plural(j.total, " arquivo", " arquivos")
		part = float32(j.done) / float32(j.total)
	}
	cardCount(c, j.done, unit, func() {
		ui.Row(c).Padding(1, 8).Radius(11).Background(over(p.raised, p.successSubtle)).Children(func() {
			ui.Text(c, number(int(part*100))+"%").FontSize(13).FontWeight(500).TextColor(p.success)
		})
	})
	// A chave faz a barra de um trabalho novo começar vazia.
	ui.Box(c.Key(j.id)).Height(20).Shrink(0).Padding(4).Radius(6).Background(p.onGold).
		Role(ui.RoleProgress).Label(j.status()).Range(0, 1, float64(part)).Children(func() {
		fill := ui.Box(c).Height(12).Radius(3).Background(p.gold)
		shown := fill.AnimateTo("bar", part, ui.Animation{Spring: ui.SpringOptions{Duration: snap.Spring.Duration}})
		fill.WidthPercent(100 * min(max(shown, 0), 1))
	})
	ui.Text(c, library.Printable(j.file)).Font(mono).FontSize(13).SingleLine()
}

// sideBySide é a largura da janela a partir da qual o diagnóstico cabe ao lado.
const sideBySide = 1100

func (a *app) gameScreen(c *ui.Context, p palette, fileOver bool) {
	info := a.info
	width, _ := c.Size()
	ui.Column(c).Padding(24, 28).Gap(20).AlignItems(ui.Stretch).Children(func() {
		a.gameCards(c, p, info, width, fileOver)
		a.tools(c, p, width)
		a.slotList(c, p)
	})
}

func (a *app) gameCards(c *ui.Context, p palette, info *gameinfo.Info, width float32, fileOver bool) {
	body := ui.Column(c).Shrink(0).Gap(20).AlignItems(ui.Stretch)
	if width >= sideBySide {
		body.Row().AlignItems(ui.Start)
	}
	body.Children(func() {
		card := a.jawCard(c.Key(info.Root), p, gameJaw, fileOver, func() {
			content := ui.Column(c).MinHeight(240-gameJaw.teeth).Margin(0, 0, gameJaw.teeth, 0).Padding(20).Gap(12)
			// O cartão vem do da tela inicial; o texto espera ele chegar perto.
			content.Opacity(content.Keyframes("in", []ui.Keyframe{{}, {At: 60e6}, {At: 320e6, Value: 1}}))
			content.Children(func() { a.stepCard(c, p) })
		})
		if a.job.reveal {
			a.job.reveal = false
			card.ScrollIntoView()
		}
		if width >= sideBySide {
			card.Grow(1).Basis(0)
		} else {
			// Espaço para a arcada de baixo, que cobriria o diagnóstico.
			card.Margin(0, 0, 16+lowerJawSize-gameJaw.teeth-8, 0)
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

// slotList lista os saves do jogo; clicar abre.
func (a *app) slotList(c *ui.Context, p palette) {
	if len(a.slots) == 0 {
		return
	}
	ui.Column(c).Shrink(0).Radius(12).Background(p.surface).Border(1, p.border).Children(func() {
		heading(c, "Saves deste jogo", 15).Margin(16, 20, 12, 20)
		for i, s := range a.slots {
			name := library.Printable(s.Filename)
			row := button(c.Key(s.Path), name, p.surface, p.hover).Height(57).Padding(0, 20).Gap(12).Justify(ui.Start).
				BorderWidth(1, 0, 0, 0).BorderColor(p.border)
			if i == len(a.slots)-1 {
				row.Radius(0, 0, 11, 11)
			}
			row.Children(func() {
				ui.Icon(c, iconFile).FontSize(16).TextColor(p.secondary)
				ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
					ui.Text(c, name).Font(mono).FontSize(13).SingleLine()
					ui.Text(c, "Modificado em "+dateTime(s.Modified)).FontSize(12).TextColor(p.muted).SingleLine()
				})
				if s.Backup {
					pill(c, "Editado", p.goldSubtle, p.goldText)
				}
				if a.doc != nil && a.doc.f.Path == s.Path {
					pill(c, "Aberto agora", p.successSubtle, p.success)
				}
			})
			if row.Clicked() {
				a.open(s.Path)
			}
		}
	})
}

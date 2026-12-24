package native

import (
	"github.com/egoist/mygo/ui"
)

// lockedSave é o save que espera a senha.
type lockedSave struct {
	open              bool
	path, name        string
	password, problem string
}

// unlock tenta abrir o save com a senha digitada. A janelinha fica até a resposta.
func (a *app) unlock() {
	l := &a.locked
	if a.mouth == tasting {
		return
	}
	if l.password == "" {
		l.problem = "Digite a senha."
		return
	}
	l.problem = ""
	a.chew(tasting)
	go a.load(l.path, l.password, a.request)
}

// passwordDialog pede a senha por cima da janela. Desistir deixa tudo como estava.
func (a *app) passwordDialog(c *ui.Context, p palette) {
	l := &a.locked
	if !l.open {
		return
	}
	request := a.request
	width, _ := c.Size()
	ui.DialogBase(c, &l.open, func(back, panel ui.Element) {
		back.Padding(24).Background(p.app.Alpha(0.72))
		if files := back.DroppedFiles(); len(files) > 0 {
			a.open(files[0])
			return
		}
		panelStyle(panel, p)
		panel.Label("Senha do save").Width(min(width-48, 420)).AlignItems(ui.Stretch)
		heading(c, "Este save tem senha", 20)
		ui.Text(c, l.name+" está criptografado. Digite a senha que o jogo usa: ela não é gravada em lugar nenhum.").
			FontSize(13).TextColor(p.secondary)
		submit := false
		ui.Row(c).Height(36).Shrink(0).Padding(0, 10).Radius(6).Background(p.app).Border(1, p.borderStrong).Children(func() {
			submit = ui.TextInputBase(c, &l.password).Password().Label("Senha").Grow(1).Shrink(1).Font(mono).FontSize(13).
				AutoFocus().Submitted()
		})
		panelError(c, p, l.problem)
		ui.Row(c).Shrink(0).Gap(8).Justify(ui.End).Children(func() {
			if outlineButton(c, p, "Cancelar", nil).Clicked() {
				l.open = false
			}
			if outlineButton(c, p, "Abrir save", nil).Clicked() {
				submit = true
			}
		})
		if submit {
			a.unlock()
		}
	})
	// Um arquivo solto aqui já é outro pedido.
	if !l.open && a.request == request {
		a.giveUp()
		a.chew(resting)
	}
}

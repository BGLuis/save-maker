package native

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/egoist/mygo/ui"
)

const (
	treeRowHeight = 30
	treeIndent    = 16
)

func (a *app) tree(c *ui.Context, p palette) {
	d := a.doc
	if !d.hasTree() {
		return
	}
	t := &d.nodes
	t.build(d)
	t.fetchOriginal(d)
	if !t.originalWatched {
		t.originalWatched = true
		ready, post := t.original.ready, a.post
		// Quando a leitura termina, o "Valor original" aparece.
		go func() {
			<-ready
			post(func() {})
		}()
	}
	width, _ := c.Size()
	pad, side, gap, inspector := float32(24), float32(28), float32(16), float32(380)
	switch {
	case width < compactBelow:
		pad, side, gap, inspector = 16, 16, 12, 260
	case width < 1360:
		inspector = 320
	}
	left := width - sidebarWidth - 2*side - gap - inspector
	ui.Row(c).Grow(1).Basis(0).Padding(pad, side).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch).Children(func() {
			a.breadcrumb(c, p, left)
			a.treeList(c, p, left)
		})
		ui.Column(c).Width(inspector).Shrink(0).Radius(12).Background(p.surface).Border(1, p.border).AlignItems(ui.Stretch).Children(func() {
			a.inspector(c, p)
		})
	})
}

// clip corta s em n caracteres; um save pode ter textos de megabytes.
func clip(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i] + "…"
		}
		n--
	}
	return s
}

func shownText(s string, n int) string {
	if s == "" {
		return `""`
	}
	return library.Printable(clip(s, n))
}

// sentence põe maiúscula e ponto numa mensagem de erro.
func sentence(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[size:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return library.Printable(s)
}

// label é o nome do nó da linha i.
func (t *treeState) label(i int) string {
	r := t.rows[i]
	switch {
	case r.parent < 0:
		return "raiz"
	case r.item:
		return "[" + library.Printable(clip(r.node.Key, 40)) + "]"
	}
	return shownText(r.node.Key, 60)
}

// chain são as linhas da raiz até o nó selecionado.
func (t *treeState) chain() []int {
	i := t.cursor
	if t.onMore {
		i = t.rows[i].parent
	}
	var out []int
	for ; i >= 0; i = t.rows[i].parent {
		out = append(out, i)
	}
	slices.Reverse(out)
	return out
}

func (t *treeState) dotted(chain []int) string {
	var s strings.Builder
	for _, i := range chain[1:] {
		if s.Len() > 0 && !t.rows[i].item {
			s.WriteByte('.')
		}
		s.WriteString(t.label(i))
	}
	if s.Len() == 0 {
		return "raiz"
	}
	return s.String()
}

func (a *app) breadcrumb(c *ui.Context, p palette, width float32) {
	t := &a.doc.nodes
	chain := t.chain()
	// A largura de cada parte é estimada pela da fonte de largura fixa.
	size := func(i int) float32 { return float32(utf8.RuneCountInString(clip(t.label(i), 24)))*8 + 30 }
	total := float32(0)
	for _, i := range chain {
		total += size(i)
	}
	first := 1 // a primeira parte mostrada depois da raiz
	if room := width - 32; total > room {
		used := size(0) + 30 + size(chain[len(chain)-1])
		for first = len(chain) - 1; first > 1 && used+size(chain[first-1]) <= room; first-- {
			used += size(chain[first-1])
		}
	}
	ui.Row(c).Height(44).Shrink(0).Padding(0, 10).Gap(2).Radius(11, 11, 0, 0).Background(p.raised).
		BorderWidth(0, 0, 1, 0).BorderColor(p.border).Clip().Children(func() {
		part := func(k, row int, text string) {
			if k > 0 {
				ui.Icon(c, iconRight).FontSize(12).TextColor(p.muted)
			}
			color := p.secondary
			if row == chain[len(chain)-1] {
				color = p.text
			}
			b := button(c.Key(row), "Ir para "+t.label(row), p.raised, p.hover).Height(28).Padding(0, 6).Radius(6).MinWidth(0)
			if row == chain[len(chain)-1] {
				b.Shrink(1)
			} else {
				b.Shrink(0)
			}
			b.Children(func() { ui.Text(c, text).Font(mono).FontSize(13).TextColor(color).SingleLine().Shrink(1) })
			if b.Clicked() {
				t.choose(row)
				t.reveal, t.focusTree = true, true
			}
		}
		part(0, 0, "raiz")
		k := 1
		if first > 1 {
			part(k, chain[first-1], "…")
			k++
		}
		for _, row := range chain[min(first, len(chain)):] {
			part(k, row, clip(t.label(row), 24))
			k++
		}
	})
}

func (a *app) treeList(c *ui.Context, p palette, width float32) {
	d := a.doc
	t := &d.nodes
	if err := t.childrenOf(d, "", nil).err; err != nil {
		ui.Column(c).Grow(1).Basis(0).Center().Padding(16).Children(func() {
			ui.Text(c, "Não consegui ler os dados. "+sentence(err.Error())).TextColor(p.danger).TextAlign(ui.Center)
		})
		return
	}
	if t.reveal {
		t.list.ScrollTo(t.cursor, ui.Center)
		t.reveal = false
	}
	var active ui.Element
	built := false
	list := ui.List(c, &t.list, len(t.rows), func(i int) {
		if row := a.treeLine(c, p, i, width); i == t.cursor {
			active, built = row, true
		}
	}).Grow(1).Basis(0).Padding(4, 0).Role(ui.RoleTree).Label("Árvore de dados").Focusable()
	// O quadro em que o campo pediu o foco pode montar a árvore de novo, que o
	// tomaria de volta.
	if !c.Now().Equal(t.valueFocused) {
		list.AutoFocus()
	}
	// O foco fica na árvore; assim o leitor de tela anuncia a linha do cursor.
	if built {
		list.ActiveDescendant(active)
	}
	if t.focusTree {
		list.Focus()
		t.focusTree = false
	}
	a.treeKeys(list)
}

func (a *app) treeKeys(list ui.Element) {
	d := a.doc
	t := &d.nodes
	move := func(i int) {
		t.choose(max(0, min(i, len(t.rows)-1)))
		t.list.ScrollIntoView(t.cursor)
	}
	i := t.cursor
	r := t.rows[i]
	switch {
	case list.Shortcut(0, ui.KeyDown):
		move(i + 1)
	case list.Shortcut(0, ui.KeyUp):
		move(i - 1)
	case list.Shortcut(0, ui.KeyHome):
		move(0)
	case list.Shortcut(0, ui.KeyEnd):
		move(len(t.rows) - 1)
	case list.Shortcut(0, ui.KeyPageDown):
		_, last := t.list.Visible()
		move(max(last, i+1))
	case list.Shortcut(0, ui.KeyPageUp):
		first, _ := t.list.Visible()
		move(min(first, i-1))
	case list.Shortcut(0, ui.KeyRight):
		if r.open {
			move(i + 1)
		} else {
			t.setOpen(d, i, true)
		}
	case list.Shortcut(0, ui.KeyLeft):
		if r.open {
			t.setOpen(d, i, false)
		} else if r.parent >= 0 {
			move(r.parent)
		}
	case list.Shortcut(0, ui.KeyEnter):
		switch {
		case r.more > 0:
			t.loadMore(d, i)
		case container(r.node):
			t.setOpen(d, i, !r.open)
		case editable(r.node):
			t.focusValue = true
		}
	}
}

// kindTag é o selo do tipo: o que o formato gravou, se couber, ou o do valor.
func kindTag(p palette, n save.Node) (string, ui.Color, ui.Color) {
	text, bg, fg := "null", p.raised, p.muted
	switch n.Kind {
	case "object":
		text, fg = "obj", p.secondary
	case "array":
		text, fg = "arr", p.mp
	case "number":
		text, bg, fg = "num", p.goldSubtle, p.goldText
	case "string":
		text, bg, fg = "txt", p.successSubtle, p.success
	case "bool":
		text, bg, fg = "bool", p.dangerSubtle, p.danger
	}
	short, _, _ := strings.Cut(n.Type, "<")
	short, _, _ = strings.Cut(short, ",")
	short = strings.TrimSuffix(short[strings.LastIndexByte(short, '.')+1:], "Property")
	if short != "" && utf8.RuneCountInString(short) <= 10 {
		text = library.Printable(short)
	}
	return text, bg, fg
}

func childCount(n save.Node) string {
	if n.Kind == "array" {
		return number(n.Children) + plural(n.Children, " item", " itens")
	}
	return number(n.Children) + plural(n.Children, " chave", " chaves")
}

func (a *app) treeLine(c *ui.Context, p palette, i int, width float32) (row ui.Element) {
	d := a.doc
	t := &d.nodes
	// Uma tecla pode ter fechado nós depois de a lista contar as linhas.
	if i >= len(t.rows) {
		return row
	}
	r := t.rows[i]
	on := i == t.cursor
	// Fundo demais, o recuo para de crescer para o nome continuar à vista.
	indent := float32(min(r.depth, max(4, int(width)/48))) * treeIndent
	row = ui.Row(c.Key(i)).Height(treeRowHeight).Padding(0, 12, 0, 12+indent).Gap(8).Cursor(ui.CursorPointer).
		Role(ui.RoleTreeItem).Level(r.depth + 1).Selected(on)
	switch {
	case on:
		row.Background(over(p.surface, p.goldSubtle)).Draw(func(pt *ui.Painter, box ui.Rect) {
			pt.Fill(ui.Rect{X: box.X, Y: box.Y, W: 3, H: box.H}, p.gold, 0)
		})
	case row.Hovered():
		row.Background(p.raised)
	}
	clicked := row.Clicked()
	if r.more > 0 {
		text := "Carregar mais " + number(min(treePage, r.more)) + " de " + number(r.more)
		row.Label(text).Children(func() {
			ui.Box(c).Width(16).Shrink(0)
			ui.Text(c, text).FontSize(13).FontWeight(500).TextColor(p.goldText).SingleLine().Shrink(1)
		})
		if clicked {
			t.choose(i)
			t.focusTree = true
			t.loadMore(d, i)
		}
		return row
	}
	name := t.label(i)
	full := name
	if r.parent >= 0 {
		var chain []int
		for at := i; at >= 0; at = t.rows[at].parent {
			chain = append(chain, at)
		}
		slices.Reverse(chain)
		full = t.dotted(chain)
	}
	value, color := "", p.muted
	switch {
	case container(r.node):
		value = childCount(r.node)
	case r.node.Kind == "string":
		value, color = shownText(r.node.Value, 160), p.secondary
	case r.node.Kind == "number":
		value, color = shownText(r.node.Value, 160), p.goldText
	case r.node.Kind == "bool":
		value, color = library.Printable(r.node.Value), p.danger
	default:
		value = shownText(r.node.Value, 160)
	}
	row.Label("Nó " + full).Value(value)
	if container(r.node) {
		row.Expanded(r.open)
	}
	toggled := false
	row.Children(func() {
		if container(r.node) && r.node.Children > 0 {
			icon, verb := iconRight, "Abrir "
			if r.open {
				icon, verb = iconChevron, "Fechar "
			}
			arrow := ui.Row(c).Size(16, treeRowHeight).Shrink(0).Center().Label(verb + full)
			toggled = arrow.Clicked()
			arrow.Children(func() { ui.Icon(c, icon).FontSize(14).TextColor(p.secondary) })
		} else {
			ui.Box(c).Width(16).Shrink(0)
		}
		ui.Text(c, name).Font(mono).FontSize(13).TextColor(p.text).SingleLine().Shrink(1).MaxWidth(width / 2)
		text, bg, fg := kindTag(p, r.node)
		ui.Row(c).Height(18).Shrink(0).Padding(0, 6).Radius(5).Center().Background(bg).Children(func() {
			ui.Text(c, text).Font(mono).FontSize(10).TextColor(fg).SingleLine()
		})
		ui.Text(c, value).Font(mono).FontSize(13).TextColor(color).SingleLine().Grow(1).Shrink(1).Basis(0)
		if len(t.drafts) == 0 || container(r.node) {
			return
		}
		if e := t.drafts[pathID(t.path(i))]; e != nil && e.text != e.base {
			mark, dot := "Valor por aplicar em ", p.gold
			if e.validate(d) != "" {
				mark, dot = "Valor inválido em ", p.danger
			}
			ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(dot).Role(ui.RoleImage).Label(mark + full).Tooltip(mark + full)
		}
	})
	switch {
	case toggled:
		t.focusTree = true
		t.setOpen(d, i, !r.open)
	case clicked:
		t.choose(i)
		t.focusTree = true
	}
	return row
}

func typeName(n save.Node) string {
	name := map[string]string{
		"object": "Objeto", "array": "Lista", "string": "Texto", "number": "Número (inteiro)", "bool": "Lógico", "null": "Nulo",
	}[n.Kind]
	if n.Kind == "number" && strings.ContainsAny(n.Value, ".eEnN") {
		name = "Número (decimal)"
	}
	if n.Type != "" {
		name += " · " + library.Printable(clip(n.Type, 80))
	}
	return name
}

// hasControls informa se s tem caracteres que o campo não mostra.
func hasControls(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
}

func (a *app) inspector(c *ui.Context, p palette) {
	d := a.doc
	t := &d.nodes
	chain := t.chain()
	at := chain[len(chain)-1]
	n, path := t.rows[at].node, t.path(at)
	var draft *nodeDraft
	if len(path) > 0 && editable(n) {
		draft = t.draftOf(d, path, n)
	}
	_, height := c.Size()
	ui.Column(c).Shrink(0).Padding(16, 16, 8, 16).Gap(4).Children(func() {
		heading(c, "Inspetor", 15)
		ui.Text(c, clip(t.dotted(chain), 200)).Font(mono).FontSize(12).TextColor(p.secondary).MaxLines(2)
	})
	ui.Scroll(c.Key("inspect/" + pathID(path))).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Shrink(0).Padding(4, 16, 12, 16).Gap(10).AlignItems(ui.Stretch).Children(func() {
			// Na janela baixa o valor original longo cede a altura ao campo.
			most := 4
			if height < 700 {
				most = 2
			}
			line := func(label, value string, color ui.Color) {
				ui.Row(c).Wrap().Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, label).FontSize(12).TextColor(p.muted)
					ui.Text(c, value).Font(mono).FontSize(12).TextColor(color).MaxLines(most).Shrink(1)
				})
			}
			line("Tipo", typeName(n), p.goldText)
			if len(path) > 0 && !container(n) {
				shape := ""
				if draft != nil {
					shape = draft.shape
				}
				if was, ok := t.originalOf(path, shape); ok {
					line("Valor original", shownText(was, 200), p.text)
				}
			}
			switch {
			case container(n):
				line("Conteúdo", childCount(n), p.text)
				a.explain(c, p, "Objetos e listas não são editados aqui: abra e edite os valores de dentro.")
			case draft == nil:
				ui.Box(c).Padding(10, 12).Radius(8).Background(p.app).Border(1, p.border).Children(func() {
					ui.Text(c, shownText(n.Value, 2000)).Font(mono).FontSize(13).TextColor(p.secondary)
				})
				if n.Kind == "null" {
					a.explain(c, p, "Um valor nulo não diz que tipo o jogo espera, por isso fica só para leitura.")
				} else {
					a.explain(c, p, "Somente leitura: o programa mantém este valor como está no arquivo.")
				}
			default:
				a.valueField(c, p, n, draft, height)
			}
		})
	})
	if height >= 700 || draft != nil {
		ui.Row(c).Shrink(0).Margin(0, 16).Padding(8, 10).Gap(8).Radius(8).Background(p.raised).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, iconBolt).FontSize(16).TextColor(p.goldText)
			ui.Text(c, "Edição direta ignora as validações das outras telas. Ctrl Z desfaz.").FontSize(12).TextColor(p.secondary).Shrink(1).Grow(1)
		})
	}
	a.inspectorButtons(c, p, draft)
}

func (a *app) explain(c *ui.Context, p palette, message string) {
	ui.Text(c, message).FontSize(12).TextColor(p.muted)
}

func (a *app) valueField(c *ui.Context, p palette, n save.Node, draft *nodeDraft, height float32) {
	d := a.doc
	t := &d.nodes
	ui.Text(c, "VALOR").FontSize(11).FontWeight(600).LetterSpacing(0.5).TextColor(p.muted)
	var field ui.Element
	if n.Kind == "bool" {
		on := draft.text == "true"
		field = ui.SwitchBase(c, &on).Label("Valor").Height(36).Padding(0, 4).Gap(10).Radius(8).Cursor(ui.CursorPointer)
		field.Children(func() {
			track, knob, x := p.borderStrong, p.text, float32(0)
			if on {
				track, knob, x = p.gold, p.onGold, 16
			}
			ui.Box(c).Size(36, 20).Shrink(0).Radius(10).Background(track).Children(func() {
				ui.Box(c).Absolute().Left(3).Top(3).Size(14, 14).Radius(7).Background(knob).AnimatePose(ui.Pose{X: x}, snap)
			})
			ui.Text(c, draft.text).Font(mono).FontSize(13)
		})
		if field.Changed() && !d.leaving {
			draft.text = strconv.FormatBool(on)
		}
	} else {
		lines := float32(128)
		if height < 700 {
			lines = 76
		}
		box := ui.Column(c).Height(lines).Shrink(0).Radius(8).Background(p.app).Border(1, p.borderStrong).AlignItems(ui.Stretch)
		box.Children(func() {
			field = ui.TextAreaBase(c, &draft.text).Label("Valor").Grow(1).Basis(0).Padding(8, 10).Font(mono).FontSize(13).
				ReadOnly(d.leaving)
		})
		if field.FocusVisible() || field.Focused() {
			box.Border(1, p.goldText)
		}
	}
	if t.focusValue {
		field.Focus()
		t.focusValue, t.valueFocused = false, c.Now()
	}
	if field.Shortcut(0, ui.KeyEscape) {
		t.focusTree = true
	}
	problem := draft.validate(d)
	icon, color, message := iconCheck, p.success, "Mesmo tipo do original"
	if problem != "" {
		icon, color, message = iconClose, p.danger, problem
	}
	ui.Row(c).Gap(6).AlignItems(ui.Start).Role(ui.RoleStatus).Children(func() {
		ui.Icon(c, icon).FontSize(14).TextColor(color)
		ui.Text(c, message).FontSize(12).TextColor(color).Shrink(1)
	})
	if hasControls(draft.text) {
		a.explain(c, p, "O texto tem caracteres de controle, que o campo não mostra. Eles são mantidos.")
	}
}

func (a *app) inspectorButtons(c *ui.Context, p palette, draft *nodeDraft) {
	d := a.doc
	typed := draft != nil && draft.text != draft.base
	ready := typed && draft.validate(d) == "" && !d.leaving
	// Na janela estreita os dois botões só cabem com menos folga.
	side, inner := float32(16), float32(14)
	if width, _ := c.Size(); width < compactBelow {
		side, inner = 12, 8
	}
	ui.Row(c).Shrink(0).Padding(12, side, 16, side).Gap(8).Justify(ui.End).Children(func() {
		revert := button(c, "Reverter", p.surface, p.hover).Height(36).Padding(0, inner).Gap(8).Radius(8).Disabled(!typed)
		fg, mark := p.text, p.success
		if !typed {
			fg = p.muted
		}
		revert.Children(func() {
			ui.Icon(c, iconUndo).FontSize(16).TextColor(fg)
			ui.Text(c, "Reverter").FontWeight(500).TextColor(fg).SingleLine()
		})
		if revert.Clicked() {
			draft.text = draft.base
		}
		apply := button(c, "Aplicar valor", p.raised, p.hover).Height(36).Padding(0, inner).Gap(8).Radius(8).
			Border(1, p.borderStrong).Disabled(!ready)
		fg = p.text
		if !ready {
			fg, mark = p.muted, p.muted
		}
		apply.Children(func() {
			ui.Icon(c, iconCheck).FontSize(16).TextColor(mark)
			ui.Text(c, "Aplicar valor").FontWeight(500).TextColor(fg).SingleLine()
		})
		if apply.Clicked() {
			a.applyNode(draft)
		}
	})
	if c.Shortcut(ui.Cmd, ui.KeyEnter) && draft != nil {
		a.applyNode(draft)
	}
}

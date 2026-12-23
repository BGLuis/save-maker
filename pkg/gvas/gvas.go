// Package gvas lê e altera os saves da Unreal Engine 4 e 5 (GVAS), gravados por
// SaveGameToSlot.
//
// O arquivo original é a única cópia dos dados. A leitura anota em que posição
// está cada valor, e uma edição troca só os bytes dele e os tamanhos das
// propriedades em volta. O que o leitor não conhece fica como está, delimitado
// pelo tamanho que a própria propriedade declara.
//
// A referência do formato é o uesave 0.7.1: https://github.com/trumank/uesave
package gvas

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	magic = "GVAS"
	// maxDepth limita as estruturas dentro de estruturas.
	maxDepth = 100
	// maxValues limita a memória: um valor ocupa poucos bytes no arquivo e dezenas
	// deles depois de lido, e um arquivo comprimido pode ter milhões.
	maxValues = 4 << 20
	// maxListed é o maior vetor de números mostrado posição por posição, e maxShown,
	// o total delas. Um save guarda imagens e mapas em vetores de bytes.
	maxListed = 1 << 16
	maxShown  = 1 << 20
	// maxTypeNodes limita os nomes que descrevem o tipo de uma propriedade; um mapa
	// de duas estruturas usa 9.
	maxTypeNodes = 32
)

var (
	errTruncated = errors.New("GVAS: arquivo truncado ou com tamanho inválido")
	errTooMany   = fmt.Errorf("GVAS: o save tem mais de %d valores", maxValues)
	errDepth     = errors.New("GVAS: estruturas aninhadas demais")
	errLayout    = errors.New("GVAS: conteúdo diferente do que o tipo da propriedade indica")
	// ErrWrapped indica um GVAS que o jogo comprimiu ou pôs depois de um cabeçalho.
	ErrWrapped = errors.New("parece um save da Unreal Engine com uma compressão ou um cabeçalho próprio do jogo, que não é suportado")
)

// HasHeader informa se data começa como um GVAS. A versão do save é um número
// pequeno, o que descarta um texto que comece com as mesmas letras.
func HasHeader(data []byte) bool {
	return len(data) > 8 && string(data[:4]) == magic && data[6] == 0 && data[7] == 0
}

// Wrapped reconhece um GVAS embrulhado pelo jogo: a assinatura logo depois de um
// cabeçalho, ou a compressão do Palworld.
func Wrapped(data []byte) bool {
	if bytes.Contains(data[:min(len(data), 64)], []byte(magic)) {
		return true
	}
	if len(data) < 12 {
		return false
	}
	mark := string(data[8:11])
	return mark == "PlZ" || mark == "PlM"
}

// node é um valor do arquivo. Só guarda onde ele está: o conteúdo é lido dos
// dados quando pedido.
type node struct {
	key      string // vazio nas listas, em que a chave é a posição
	typ      string
	shape    *shape
	children []node
	off, end int32
	// Onde estão os tamanhos que incluem este valor: o da propriedade e, nos
	// vetores de estruturas, o que se repete antes do primeiro elemento.
	size, inner int32
	packed      bool // vetor de elementos com o formato shape, lidos quando pedidos
	locked      bool
}

// File é um save aberto.
type File struct {
	data         []byte
	major, minor uint16
	root         node
	index        map[*node]map[string]int
}

// Bytes devolve o arquivo. Quem chama não deve alterar o resultado.
func (f *File) Bytes() []byte { return f.data }

// Version é a versão da engine que gravou o save.
func (f *File) Version() string { return fmt.Sprintf("%d.%d", f.major, f.minor) }

// Parse lê o arquivo inteiro. data não é copiado e não pode mudar depois.
func Parse(data []byte) (*File, error) {
	if !HasHeader(data) {
		return nil, errors.New("GVAS: o arquivo não tem o cabeçalho de um save da Unreal Engine")
	}
	if len(data) > math.MaxInt32 {
		return nil, errors.New("GVAS: o arquivo é grande demais")
	}
	f := &File{data: data, index: map[*node]map[string]int{}}
	p := &parser{data: data, end: len(data), names: map[string]string{}}
	if err := p.header(f); err != nil {
		return nil, err
	}
	children, err := p.properties()
	if err != nil {
		return nil, err
	}
	// A Unreal grava aqui se o objeto tem um GUID, quase sempre zero. O que passar
	// disso foi escrito pelo jogo.
	if rest := data[p.pos:]; len(rest) < 4 {
		return nil, errTruncated
	} else if !bytes.Equal(rest, make([]byte, 4)) {
		children = append(children, node{key: "(dados no fim do arquivo)", shape: opaqueShape, off: int32(p.pos), end: int32(len(data))})
		uniqueKeys(children)
	}
	f.root = node{shape: objectShape, children: children}
	return f, nil
}

type parser struct {
	data     []byte
	pos, end int

	newTags    bool // 5.4: o tipo completo vem antes do tamanho
	extended   bool // 4.12: GUID nas propriedades e tipo nos vetores de estruturas
	assetPaths bool // 5.1: SoftObjectPath separa o pacote do objeto
	natives    map[string]*shape

	locked bool
	depth  int
	seen   int // valores lidos
	shown  int // posições de vetores de números que a árvore mostra
	names  map[string]string
}

// charge conta um valor antes que ele ocupe memória.
func (p *parser) charge() error {
	if p.seen++; p.seen > maxValues {
		return errTooMany
	}
	return nil
}

func (p *parser) take(n int) ([]byte, error) {
	if n < 0 || n > p.end-p.pos {
		return nil, errTruncated
	}
	p.pos += n
	return p.data[p.pos-n : p.pos], nil
}

func (p *parser) byte() (byte, error) {
	b, err := p.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (p *parser) u16() (uint16, error) {
	b, err := p.take(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(b), nil
}

func (p *parser) u32() (uint32, error) {
	b, err := p.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

// textEnd devolve onde termina o FString em pos: um tamanho, negativo em UTF-16,
// e o texto com um zero no fim.
func (p *parser) textEnd(pos int) (int, error) {
	if p.end-pos < 4 {
		return 0, errTruncated
	}
	units, width := int64(int32(binary.LittleEndian.Uint32(p.data[pos:]))), int64(1)
	if units < 0 {
		units, width = -units, 2
	}
	if pos += 4; units == 0 {
		return pos, nil
	}
	if units*width > int64(p.end-pos) {
		return 0, errTruncated
	}
	pos += int(units * width)
	if p.data[pos-1] != 0 || p.data[pos-int(width)] != 0 {
		return 0, errLayout
	}
	return pos, nil
}

// text lê um FString. O que vem depois de um zero no meio dele se perderia em uma
// edição, e por isso ele é recusado.
func (p *parser) text() ([]byte, error) {
	end, err := p.textEnd(p.pos)
	if err != nil {
		return nil, err
	}
	raw := p.data[p.pos:end]
	if len(raw) > 4 {
		if wide(raw) {
			for i := 4; i < len(raw)-2; i += 2 {
				if raw[i] == 0 && raw[i+1] == 0 {
					return nil, errLayout
				}
			}
		} else if bytes.IndexByte(raw[4:], 0) != len(raw)-5 {
			return nil, errLayout
		}
	}
	p.pos = end
	return raw, nil
}

// name lê um FString que se repete no arquivo, como o nome de uma propriedade, e
// guarda uma cópia só dele.
func (p *parser) name() (string, error) {
	raw, err := p.text()
	if err != nil {
		return "", err
	}
	if len(raw) == 4 || wide(raw) {
		return p.share(decodeText(raw)), nil
	}
	if s, ok := p.names[string(raw[4:len(raw)-1])]; ok {
		return s, nil
	}
	return p.share(decodeText(raw)), nil
}

func (p *parser) share(s string) string {
	if known, ok := p.names[s]; ok {
		return known
	}
	p.names[s] = s
	return s
}

func (p *parser) header(f *File) error {
	p.pos = len(magic)
	version, err := p.u32()
	if err != nil {
		return err
	}
	if _, err := p.u32(); err != nil {
		return err
	}
	// A 34 é de um jogo, segundo o uesave, e não tem a versão da UE5.
	var ue5 uint32
	if version >= 3 && version != 34 {
		if ue5, err = p.u32(); err != nil {
			return err
		}
	}
	if f.major, err = p.u16(); err != nil {
		return err
	}
	if f.minor, err = p.u16(); err != nil {
		return err
	}
	if _, err := p.take(2 + 4); err != nil { // correção e número da compilação
		return err
	}
	if _, err := p.text(); err != nil { // ramo do código, como ++UE4+Release-4.27
		return err
	}
	since := func(major, minor uint16) bool { return f.major > major || f.major == major && f.minor >= minor }
	p.extended, p.newTags, p.assetPaths = since(4, 12), since(5, 4), ue5 >= 1007
	p.natives = floatNatives
	if since(5, 0) {
		p.natives = doubleNatives
	}
	if p.extended {
		if _, err := p.u32(); err != nil {
			return err
		}
		n, err := p.u32()
		if err != nil {
			return err
		}
		if int64(n)*20 > int64(p.end-p.pos) {
			return errTruncated
		}
		p.pos += int(n) * 20 // GUID e versão de cada módulo
	}
	if _, err := p.text(); err != nil { // classe do save
		return err
	}
	if p.newTags {
		if b, err := p.byte(); err != nil {
			return err
		} else if b != 0 {
			return errors.New("GVAS: o save usa a serialização com substituições da UE5, que não é suportada")
		}
	}
	return nil
}

// typ é o tipo de uma propriedade. Até a 5.3 os contêineres não dizem de que
// estrutura ou enumeração são os elementos, e inner fica vazio.
type typ struct {
	name  string
	inner []typ
}

func (t typ) elem(i int) typ {
	if i < len(t.inner) {
		return t.inner[i]
	}
	return typ{}
}

// label escreve o tipo como ArrayProperty<IntProperty> ou StructProperty<Vector>.
func (t typ) label() string {
	if len(t.inner) == 0 {
		return t.name
	}
	switch t.name {
	case "StructProperty", "ByteProperty", "EnumProperty":
		return t.name + "<" + t.inner[0].name + ">"
	}
	inner := make([]string, len(t.inner))
	for i := range t.inner {
		inner[i] = t.inner[i].label()
	}
	return t.name + "<" + strings.Join(inner, ", ") + ">"
}

type tag struct {
	typ    typ
	size   int
	sizeAt int
	index  uint32
	boolAt int // o valor de um BoolProperty fica fora do conteúdo
}

func (p *parser) tag() (t tag, err error) {
	if p.newTags {
		err = p.newTag(&t)
	} else {
		err = p.oldTag(&t)
	}
	return t, err
}

func (p *parser) tagSize(t *tag) error {
	t.sizeAt = p.pos
	n, err := p.u32()
	if err != nil {
		return err
	}
	if n > math.MaxInt32 {
		return errTruncated
	}
	t.size = int(n)
	return nil
}

func (p *parser) oldTag(t *tag) (err error) {
	if t.typ.name, err = p.name(); err != nil {
		return err
	}
	if err = p.tagSize(t); err != nil {
		return err
	}
	if t.index, err = p.u32(); err != nil {
		return err
	}
	inner := 0
	switch t.typ.name {
	case "StructProperty", "ByteProperty", "EnumProperty", "ArrayProperty", "SetProperty":
		inner = 1
	case "MapProperty":
		inner = 2
	case "BoolProperty":
		t.boolAt = p.pos
		if _, err = p.byte(); err != nil {
			return err
		}
	}
	for range inner {
		name, err := p.name()
		if err != nil {
			return err
		}
		if t.typ.name != "ByteProperty" || name != "None" {
			t.typ.inner = append(t.typ.inner, typ{name: name})
		}
	}
	if t.typ.name == "StructProperty" {
		if _, err = p.take(16); err != nil {
			return err
		}
	}
	if !p.extended {
		return nil
	}
	return p.guid(p.byte())
}

func (p *parser) guid(present byte, err error) error {
	if err == nil && present > 1 {
		err = errLayout
	}
	if err == nil && present == 1 {
		_, err = p.take(16)
	}
	return err
}

// EPropertyTagFlags, a partir da 5.4.
const (
	flagIndex    = 0x01
	flagGUID     = 0x02
	flagNative   = 0x08
	flagBoolTrue = 0x10
)

func (p *parser) newTag(t *tag) (err error) {
	left := maxTypeNodes
	if t.typ, err = p.typeTree(&left); err != nil {
		return err
	}
	if err = p.tagSize(t); err != nil {
		return err
	}
	t.boolAt = p.pos
	flags, err := p.byte()
	if err != nil {
		return err
	}
	if flags&^(flagIndex|flagGUID|flagNative|flagBoolTrue) != 0 {
		return errors.New("GVAS: propriedade com uma extensão desconhecida")
	}
	if flags&flagIndex != 0 {
		if t.index, err = p.u32(); err != nil {
			return err
		}
	}
	return p.guid(flags&flagGUID/flagGUID, nil)
}

func (p *parser) typeTree(left *int) (t typ, err error) {
	if *left--; *left < 0 {
		return t, errLayout
	}
	if t.name, err = p.name(); err != nil {
		return t, err
	}
	n, err := p.u32()
	if err != nil {
		return t, err
	}
	if n > uint32(*left) {
		return t, errLayout
	}
	for range n {
		inner, err := p.typeTree(left)
		if err != nil {
			return t, err
		}
		t.inner = append(t.inner, inner)
	}
	return t, nil
}

// properties lê propriedades até a de nome None.
func (p *parser) properties() ([]node, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, errDepth
	}
	var out []node
	for {
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		if name == "None" {
			uniqueKeys(out)
			return out, nil
		}
		n, err := p.property(name)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
}

// property lê uma propriedade. Se o conteúdo não é o que o tipo dela promete, ou
// não termina onde deveria, ela fica inteira como bytes.
func (p *parser) property(name string) (node, error) {
	if err := p.charge(); err != nil {
		return node{}, err
	}
	t, err := p.tag()
	if err != nil {
		return node{}, err
	}
	start, end, outer := p.pos, p.pos+t.size, p.end
	if end > outer {
		return node{}, errTruncated
	}
	label := p.share(t.typ.label())
	p.end = end
	n, err := p.content(t, label)
	p.end = outer
	if errors.Is(err, errTooMany) {
		return node{}, err
	}
	if err != nil || p.pos != end {
		n = node{typ: label, shape: opaqueShape, off: int32(start), end: int32(end), locked: p.locked}
	}
	p.pos = end
	n.key, n.size = name, int32(t.sizeAt)
	if t.index > 0 {
		n.key = fmt.Sprintf("%s[%d]", name, t.index)
	}
	return n, nil
}

func (p *parser) content(t tag, label string) (node, error) {
	n := node{typ: label, shape: listShape, off: int32(p.pos), end: int32(p.end), locked: p.locked}
	switch t.typ.name {
	case "BoolProperty":
		n.shape, n.off, n.end = boolShape, int32(t.boolAt), int32(t.boolAt)+1
		if p.newTags {
			n.shape = flagShape
		}
		return n, nil
	case "ArrayProperty":
		return n, p.array(&n, t.typ.elem(0))
	case "SetProperty", "MapProperty":
		// Um save que só guarda a diferença para o valor padrão lista aqui o que
		// remover dele.
		if removed, err := p.u32(); err != nil || removed != 0 {
			return n, errLayout
		}
		if t.typ.name == "MapProperty" {
			return n, p.entries(&n, t.typ.elem(0), t.typ.elem(1))
		}
		count, err := p.u32()
		if err != nil {
			return n, err
		}
		return n, p.items(&n, t.typ.elem(0), count)
	}
	sh := p.resolve(t.typ, t.size)
	if sh == nil {
		return n, errLayout
	}
	return p.read(sh, label)
}

func (p *parser) array(n *node, elem typ) error {
	count, err := p.u32()
	if err != nil {
		return err
	}
	if elem.name == "StructProperty" && p.extended && !p.newTags && p.pos < p.end {
		if _, err := p.name(); err != nil {
			return err
		}
		t, err := p.tag()
		if err != nil {
			return err
		}
		if t.typ.name != elem.name || t.size != p.end-p.pos {
			return errLayout
		}
		elem, n.inner = t.typ, int32(t.sizeAt)
		n.typ = p.share("ArrayProperty<" + elem.label() + ">")
	}
	return p.items(n, elem, count)
}

// items lê os elementos de um vetor ou conjunto, que ocupam o resto da
// propriedade.
func (p *parser) items(n *node, elem typ, count uint32) error {
	if count == 0 {
		return nil
	}
	room, each := p.end-p.pos, -1
	if room%int(count) == 0 {
		each = room / int(count)
	}
	sh := p.resolve(elem, each)
	if sh == nil {
		return errLayout
	}
	if sh.size > 0 {
		if sh.size != each {
			return errLayout
		}
		n.off, p.pos = int32(p.pos), p.end
		shown := int64(count) * int64(1+len(sh.parts))
		if count > maxListed || shown > int64(maxShown-p.shown) {
			n.shape = opaqueShape
			return nil
		}
		p.shown += int(shown)
		n.shape, n.packed = sh, true
		return nil
	}
	label := p.share(elem.label())
	for range count {
		item, err := p.read(sh, label)
		if err != nil {
			return err
		}
		n.children = append(n.children, item)
	}
	return nil
}

// entries lê os pares de um mapa. Quando a chave não cabe em um nome, o mapa
// aparece como uma lista de Key e Value.
func (p *parser) entries(n *node, key, value typ) error {
	count, err := p.u32()
	if err != nil || count == 0 {
		return err
	}
	keyShape := p.resolve(key, -1)
	if keyShape == nil {
		return errLayout
	}
	keyLabel, valueLabel := p.share(key.label()), p.share(value.label())
	named := keyShape.size > 0 || keyShape.form == text || keyShape.form == name
	if named {
		n.shape = objectShape
	}
	var valueShape *shape
	for i := range count {
		// Trocar uma chave poderia repetir outra.
		was := p.locked
		p.locked = true
		k, err := p.read(keyShape, keyLabel)
		p.locked = was
		if err != nil {
			return err
		}
		if i == 0 {
			if valueShape = p.resolve(value, -1); valueShape == nil {
				return errLayout
			}
		}
		v, err := p.read(valueShape, valueLabel)
		if err != nil {
			return err
		}
		if named {
			v.key = keyShape.name(p.data[k.off:k.end])
		} else {
			if err := p.charge(); err != nil {
				return err
			}
			k.key, v.key = "Key", "Value"
			v = node{shape: objectShape, children: []node{k, v}}
		}
		n.children = append(n.children, v)
	}
	if named {
		uniqueKeys(n.children)
	}
	return nil
}

// resolve escolhe como ler os valores de um tipo a partir da posição atual. each
// é o tamanho de cada um, ou -1 se não dá para saber. Devolve nil se o tipo não é
// conhecido.
func (p *parser) resolve(t typ, each int) *shape {
	switch t.name {
	case "StructProperty":
		s := t.elem(0)
		// A partir da 5.4 vem também o pacote, e um jogo pode ter a própria Vector.
		if len(s.inner) == 0 || strings.HasPrefix(s.inner[0].name, "/Script/") {
			if sh := p.natives[s.name]; sh != nil && (sh.size == 0 || each < 0 || sh.size == each) {
				return sh
			}
		}
		if p.tagged() {
			return structShape
		}
		if s.name == "" && (each < 0 || each == 16) {
			return unknown16
		}
		return nil
	case "ByteProperty":
		if each == 1 {
			return scalars["UInt8Property"]
		}
		if len(t.inner) > 0 {
			return nameShape
		}
		// Até a 5.3, o contêiner não diz se os elementos são de uma enumeração, que
		// é gravada pelo nome.
		if _, _, ok := p.peek(p.pos); ok && !p.newTags {
			return nameShape
		}
		return scalars["UInt8Property"]
	}
	return scalars[t.name]
}

// peek lê sem avançar um nome curto. O tamanho e o zero no fim tornam quase
// impossível confundir um número com ele.
func (p *parser) peek(pos int) (raw []byte, end int, ok bool) {
	end, err := p.textEnd(pos)
	if size := end - pos - 4; err != nil || size < 2 || size > 2*(maxName+1) {
		return nil, 0, false
	}
	return p.data[pos+4 : end], end, true
}

// tagged diz se aqui começa uma lista de propriedades. É o que distingue uma
// estrutura comum das que a Unreal grava em um formato próprio.
func (p *parser) tagged() bool {
	first, end, ok := p.peek(p.pos)
	if !ok || string(first) == "None\x00" {
		return ok
	}
	second, _, ok := p.peek(end)
	return ok && bytes.HasSuffix(second, []byte("Property\x00"))
}

// read lê um valor.
func (p *parser) read(sh *shape, label string) (n node, err error) {
	if err := p.charge(); err != nil {
		return node{}, err
	}
	n = node{typ: label, shape: sh, off: int32(p.pos), locked: p.locked}
	switch {
	case sh.size > 0:
		_, err = p.take(sh.size)
	case sh.form == structure:
		n.shape = objectShape
		n.children, err = p.properties()
	case sh.form == richText:
		err = p.richText(&n)
	case sh.form == assetPath:
		n.shape = objectShape
		err = p.assetPath(&n)
	case sh.form == nameList:
		n.shape = listShape
		var count uint32
		count, err = p.u32()
		for i := uint32(0); err == nil && i < count; i++ {
			var item node
			item, err = p.read(nameShape, "NameProperty")
			n.children = append(n.children, item)
		}
	default:
		_, err = p.text()
	}
	n.end = int32(p.pos)
	return n, err
}

// richText lê um FText. Só os dois tipos sem parâmetros são entendidos, e o valor
// é o texto de origem.
func (p *parser) richText(n *node) error {
	if _, err := p.take(4); err != nil { // opções
		return err
	}
	history, err := p.byte()
	if err != nil {
		return err
	}
	switch int8(history) {
	case -1:
		has, err := p.u32()
		if err != nil {
			return err
		}
		if has == 0 {
			n.shape = nullShape
			return nil
		}
	case 0:
		for range 2 { // espaço de nomes e chave da tradução
			if _, err := p.text(); err != nil {
				return err
			}
		}
	default:
		return errLayout
	}
	n.shape, n.off = scalars["StrProperty"], int32(p.pos)
	_, err = p.text()
	return err
}

func (p *parser) assetPath(n *node) error {
	parts := []string{"AssetPathName", "SubPathString"}
	if p.assetPaths {
		parts = []string{"PackageName", "AssetName", "SubPathString"}
	}
	for i, key := range parts {
		c, err := p.read(scalars["StrProperty"], "")
		if err != nil {
			return err
		}
		// Nas versões recentes o último é UTF-8, e uma edição gravaria UTF-16.
		c.key, c.locked = key, c.locked || i == 2
		n.children = append(n.children, c)
	}
	return nil
}

// uniqueKeys numera as chaves que se repetem em um nível.
func uniqueKeys(nodes []node) {
	if len(nodes) < 2 {
		return
	}
	used, repeats := make(map[string]bool, len(nodes)), map[string]int{}
	for i := range nodes {
		n, key := &nodes[i], nodes[i].key
		for used[n.key] {
			repeats[key]++
			n.key = fmt.Sprintf("%s#%d", key, repeats[key]+1)
		}
		used[n.key] = true
	}
}

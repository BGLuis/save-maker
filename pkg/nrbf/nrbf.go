// Package nrbf lê e edita o .NET Binary Format (MS-NRBF), gravado pelo
// BinaryFormatter do .NET e da Unity. As classes citadas no arquivo são só
// nomes: nada é instanciado nem executado.
//
// O arquivo original é a única cópia dos dados. A leitura anota em que posição
// está cada valor, e uma edição troca só os bytes dele; o resto nunca é
// regravado, nem o que tem uma codificação incomum.
//
// Especificação: https://learn.microsoft.com/openspecs/windows_protocols/ms-nrbf
package nrbf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"
)

// Tipos de registro (2.1.2.1).
const (
	recHeader           = 0
	recClassWithID      = 1
	recSystemClassBare  = 2
	recClassBare        = 3
	recSystemClass      = 4
	recClass            = 5
	recString           = 6
	recBinaryArray      = 7
	recPrimitive        = 8
	recReference        = 9
	recNull             = 10
	recEnd              = 11
	recLibrary          = 12
	recNulls256         = 13
	recNulls            = 14
	recArrayOfPrimitive = 15
	recArrayOfObject    = 16
	recArrayOfString    = 17
	recMethodCall       = 21
	recMethodReturn     = 22
)

// Tipos de membro (2.1.2.2) que trazem informação adicional.
const (
	binPrimitive      = 0
	binSystemClass    = 3
	binClass          = 4
	binPrimitiveArray = 7
)

const (
	headerSize = 17
	maxNesting = 256
	// maxRank é o limite do próprio .NET.
	maxRank = 32
	// maxNulls limita os nulos vindos dos registros que valem por vários: 5 bytes
	// podem declarar dois bilhões deles.
	maxNulls = 1 << 20
	// maxValues limita a memória: um objeto ocupa 10 bytes no arquivo e centenas
	// deles depois de lido, e um arquivo comprimido pode ter milhões.
	maxValues = 4 << 20
)

type valueKind uint8

const (
	isNull valueKind = iota
	isPrimitive
	isInline    // o objeto está nesta posição
	isReference // o objeto está em outra posição
)

// value é um membro de classe ou posição de vetor. off é onde começam os bytes
// que uma edição troca.
type value struct {
	obj  *object
	off  int
	kind valueKind
	prim primitive
}

type objectKind uint8

const (
	isClass objectKind = iota
	isArray
	isText
	isChars // char[], mostrado como texto
)

type object struct {
	kind objectKind
	id   int32
	off  int
	end  int // só nos textos e em char[]

	class *class
	items []value

	// Vetor de primitivos de tamanho fixo: os valores são lidos de data na hora,
	// porque um value por byte multiplicaria a memória.
	packed primitive
	count  int
	data   int

	lengths, bounds []int // só com mais de uma dimensão ou início diferente de 0

	place
}

type class struct {
	name    string
	members []member
	names   *names
}

type member struct {
	bin  byte
	prim primitive
}

// message é uma chamada de Serialize. Os ids só valem dentro dela.
type message struct {
	start, end int
	ids        map[int32]*object
	objects    []*object
	maxID      int32
	root       *object
}

// HasHeader informa se data começa como um arquivo do BinaryFormatter.
func HasHeader(data []byte) bool {
	if len(data) <= headerSize || data[0] != recHeader ||
		binary.LittleEndian.Uint32(data[9:]) != 1 || binary.LittleEndian.Uint32(data[13:]) != 0 {
		return false
	}
	switch first := data[headerSize]; first {
	case recClassWithID, recPrimitive, recReference, recNull, recEnd, recNulls256, recNulls:
		return false
	default:
		return first <= recArrayOfString || first == recMethodCall || first == recMethodReturn
	}
}

var (
	errTruncated = errors.New("NRBF: arquivo truncado ou com tamanho inválido")
	errTooMany   = fmt.Errorf("NRBF: o save tem mais de %d valores", maxValues)
)

type reader struct {
	data  []byte
	pos   int
	msg   *message
	nulls int
	seen  int // valores, objetos e campos de classes lidos
	depth int
}

// charge conta n valores antes que eles ocupem memória.
func (r *reader) charge(n int) error {
	if r.seen += n; r.seen > maxValues {
		return errTooMany
	}
	return nil
}

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || n > len(r.data)-r.pos {
		return nil, errTruncated
	}
	r.pos += n
	return r.data[r.pos-n : r.pos], nil
}

func (r *reader) byte() (byte, error) {
	b, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (r *reader) int32() (int32, error) {
	b, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.LittleEndian.Uint32(b)), nil
}

// count lê uma quantidade de coisas que ocupam ao menos size bytes cada.
func (r *reader) count(size int) (int, error) {
	n, err := r.int32()
	if err != nil {
		return 0, err
	}
	if n < 0 || int(n) > (len(r.data)-r.pos)/size {
		return 0, errTruncated
	}
	return int(n), nil
}

// text lê um LengthPrefixedString (2.1.1.6).
func (r *reader) text() (string, error) {
	n := 0
	for shift := 0; ; shift += 7 {
		b, err := r.byte()
		if err != nil {
			return "", err
		}
		if shift == 28 && b > 7 {
			return "", errTruncated
		}
		n |= int(b&0x7F) << shift
		if b < 0x80 {
			break
		}
	}
	b, err := r.take(n)
	return string(b), err
}

func appendText(out []byte, s string) []byte {
	return append(binary.AppendUvarint(out, uint64(len(s))), s...)
}

func (r *reader) message() (*message, error) {
	m := &message{start: r.pos, ids: map[int32]*object{}}
	r.msg = m
	if !HasHeader(r.data[r.pos:]) {
		return nil, errors.New("NRBF: o arquivo não tem o cabeçalho do BinaryFormatter")
	}
	rootID := int32(binary.LittleEndian.Uint32(r.data[r.pos+1:]))
	r.pos += headerSize
	for r.pos < len(r.data) && r.data[r.pos] != recEnd {
		v, _, err := r.record()
		if err != nil {
			return nil, err
		}
		if v.kind != isInline {
			return nil, fmt.Errorf("NRBF: registro solto na posição %d", v.off)
		}
	}
	if _, err := r.take(1); err != nil {
		return nil, err
	}
	m.end = r.pos
	for _, o := range m.objects {
		for i := range o.items {
			if v := &o.items[i]; v.kind == isReference {
				id := int32(binary.LittleEndian.Uint32(r.data[v.off+1:]))
				if v.obj = m.ids[id]; v.obj == nil {
					return nil, fmt.Errorf("NRBF: referência ao objeto %d, que não existe", id)
				}
			}
		}
	}
	if m.root = m.ids[rootID]; m.root == nil {
		return nil, fmt.Errorf("NRBF: o objeto raiz %d não existe", rootID)
	}
	return m, nil
}

// newObject lê o id e registra o objeto.
func (r *reader) newObject(kind objectKind, off int) (*object, error) {
	if err := r.charge(1); err != nil {
		return nil, err
	}
	id, err := r.int32()
	if err != nil {
		return nil, err
	}
	o := &object{kind: kind, id: id, off: off}
	// O .NET dá ids negativos, às vezes repetidos, ao que nunca é referenciado.
	if r.msg.ids[id] != nil && id >= 0 {
		return nil, fmt.Errorf("NRBF: o id %d se repete", id)
	}
	r.msg.ids[id] = o
	r.msg.objects = append(r.msg.objects, o)
	r.msg.maxID = max(r.msg.maxID, id)
	return o, nil
}

// record lê um registro e tudo que vem dentro dele. nulls é quantas posições um
// registro de nulos ocupa.
func (r *reader) record() (v value, nulls int, err error) {
	if r.depth++; r.depth > maxNesting {
		return value{}, 0, errors.New("NRBF: objetos aninhados demais")
	}
	defer func() { r.depth-- }()

	off := r.pos
	kind, err := r.byte()
	for err == nil && kind == recLibrary {
		var id int32
		if id, err = r.int32(); err != nil {
			break
		}
		r.msg.maxID = max(r.msg.maxID, id)
		if _, err = r.text(); err != nil {
			break
		}
		off = r.pos
		kind, err = r.byte()
	}
	if err != nil {
		return value{}, 0, err
	}

	var o *object
	switch kind {
	case recNull:
		return value{off: off}, 1, nil
	case recNulls256, recNulls:
		n := 0
		if kind == recNulls256 {
			b, e := r.byte()
			n, err = int(b), e
		} else {
			i, e := r.int32()
			n, err = int(i), e
		}
		if err != nil {
			return value{}, 0, err
		}
		if n < 0 || n > maxNulls-r.nulls {
			return value{}, 0, errors.New("NRBF: há posições vazias demais")
		}
		r.nulls += n
		return value{off: off}, n, nil
	case recReference:
		_, err = r.int32()
		return value{off: off, kind: isReference}, 0, err
	case recPrimitive:
		p, err := r.primitiveType()
		if err != nil {
			return value{}, 0, err
		}
		v, err = r.primitive(p)
		return v, 0, err
	case recString:
		if o, err = r.newObject(isText, off); err == nil {
			_, err = r.text()
			o.end = r.pos
		}
	case recClass, recSystemClass, recClassWithID:
		if o, err = r.newObject(isClass, off); err == nil {
			err = r.classBody(o, kind)
		}
	case recArrayOfObject, recArrayOfString, recArrayOfPrimitive, recBinaryArray:
		if o, err = r.newObject(isArray, off); err == nil {
			err = r.arrayBody(o, kind)
		}
	case recMethodCall, recMethodReturn:
		err = errors.New("NRBF: o arquivo guarda uma chamada remota, não um save")
	case recClassBare, recSystemClassBare:
		err = errors.New("NRBF: o arquivo não informa os tipos dos campos, e só o jogo sabe quais são")
	default:
		err = fmt.Errorf("NRBF: registro %d desconhecido na posição %d", kind, off)
	}
	return value{obj: o, off: off, kind: isInline}, 0, err
}

func (r *reader) classBody(o *object, kind byte) error {
	if kind == recClassWithID {
		id, err := r.int32()
		if err != nil {
			return err
		}
		known := r.msg.ids[id]
		if known == nil || known.class == nil {
			return fmt.Errorf("NRBF: a classe do objeto %d não foi descrita antes dele", o.id)
		}
		o.class = known.class
	} else {
		c, err := r.classInfo()
		if err != nil {
			return err
		}
		if kind == recClass {
			if _, err := r.int32(); err != nil {
				return err
			}
		}
		o.class = c
	}
	return r.fill(o, len(o.class.members), func(i int) member { return o.class.members[i] })
}

func (r *reader) classInfo() (*class, error) {
	name, err := r.text()
	if err != nil {
		return nil, err
	}
	// Cada membro ocupa ao menos o tamanho do nome e o tipo.
	n, err := r.count(2)
	if err != nil {
		return nil, err
	}
	if err := r.charge(n); err != nil {
		return nil, err
	}
	fields := make([]string, n)
	for i := range fields {
		if fields[i], err = r.text(); err != nil {
			return nil, err
		}
	}
	c := &class{name: name, members: make([]member, n), names: memberNames(fields)}
	bins, err := r.take(n)
	if err != nil {
		return nil, err
	}
	for i, bin := range bins {
		if c.members[i], err = r.member(bin); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// member lê a informação adicional de um tipo (2.3.1.2).
func (r *reader) member(bin byte) (member, error) {
	m := member{bin: bin}
	var err error
	switch bin {
	case binPrimitive, binPrimitiveArray:
		m.prim, err = r.primitiveType()
	case binSystemClass:
		_, err = r.text()
	case binClass:
		if _, err = r.text(); err == nil {
			_, err = r.int32()
		}
	default:
		if bin > binPrimitiveArray {
			err = fmt.Errorf("NRBF: tipo de membro %d desconhecido", bin)
		}
	}
	return m, err
}

// fill lê os n valores de o.
func (r *reader) fill(o *object, n int, typeOf func(i int) member) error {
	for len(o.items) < n {
		if err := r.charge(1); err != nil {
			return err
		}
		if m := typeOf(len(o.items)); m.bin == binPrimitive {
			v, err := r.primitive(m.prim)
			if err != nil {
				return err
			}
			o.items = append(o.items, v)
			continue
		}
		v, nulls, err := r.record()
		if err != nil {
			return err
		}
		if v.kind != isNull {
			nulls = 1
		}
		if nulls > n-len(o.items) {
			return errors.New("NRBF: há mais nulos que posições")
		}
		for range nulls {
			o.items = append(o.items, v)
		}
	}
	return nil
}

func (r *reader) arrayBody(o *object, kind byte) error {
	m := member{bin: 2}
	total := 1
	if kind == recBinaryArray {
		shape, err := r.byte()
		if err != nil {
			return err
		}
		rank, err := r.int32()
		if err != nil {
			return err
		}
		if shape > 5 || rank < 1 || rank > maxRank {
			return fmt.Errorf("NRBF: vetor de forma %d com %d dimensões", shape, rank)
		}
		o.lengths, o.bounds = make([]int, rank), make([]int, rank)
		for i := range o.lengths {
			n, err := r.int32()
			if err != nil {
				return err
			}
			if n < 0 || n > 0 && total > math.MaxInt32/int(n) {
				return errTruncated
			}
			o.lengths[i] = int(n)
			total *= int(n)
		}
		if shape >= 3 {
			for i := range o.bounds {
				n, err := r.int32()
				if err != nil {
					return err
				}
				o.bounds[i] = int(n)
			}
		} else if rank == 1 {
			o.lengths, o.bounds = nil, nil
		}
		bin, err := r.byte()
		if err != nil {
			return err
		}
		if m, err = r.member(bin); err != nil {
			return err
		}
	} else {
		n, err := r.int32()
		if err != nil {
			return err
		}
		if n < 0 {
			return errTruncated
		}
		total = int(n)
		if kind == recArrayOfPrimitive {
			m.bin = binPrimitive
			if m.prim, err = r.primitiveType(); err != nil {
				return err
			}
			if m.prim == primChar {
				o.kind = isChars
				return r.chars(o, total)
			}
		}
	}
	if size := m.prim.size(); m.bin == binPrimitive && size > 0 {
		if total > (len(r.data)-r.pos)/size {
			return errTruncated
		}
		o.packed, o.count, o.data = m.prim, total, r.pos
		r.pos += total * size
		return nil
	}
	if total > len(r.data)-r.pos+maxNulls {
		return errTruncated
	}
	return r.fill(o, total, func(int) member { return m })
}

// chars lê os n caracteres de um char[]. O .NET conta unidades UTF-16, e um
// caractere fora do plano básico ocupa duas.
func (r *reader) chars(o *object, n int) error {
	o.data = r.pos
	for n > 0 {
		c, size := utf8.DecodeRune(r.data[r.pos:])
		if c == utf8.RuneError && size <= 1 {
			return errTruncated
		}
		r.pos += size
		if n--; c > 0xFFFF {
			n--
		}
	}
	if o.end = r.pos; n < 0 {
		return errTruncated
	}
	return nil
}

// File é um arquivo do BinaryFormatter.
type File struct {
	data []byte
	// Alguns jogos chamam Serialize várias vezes no mesmo arquivo. O que vem
	// depois da última mensagem legível é preservado, mas não aparece: costuma ser
	// a sobra de um save maior gravado por cima.
	messages []*message
	top      *object
}

// Parse lê o arquivo inteiro. data não é copiado e não pode mudar depois.
func Parse(data []byte) (*File, error) {
	f := &File{data: data}
	r := &reader{data: data}
	for len(f.messages) == 0 || HasHeader(data[r.pos:]) {
		m, err := r.message()
		if err != nil {
			if len(f.messages) > 0 && err != errTooMany {
				break
			}
			return nil, err
		}
		f.messages = append(f.messages, m)
	}
	if err := f.layout(); err != nil {
		return nil, err
	}
	return f, nil
}

// Bytes devolve o arquivo com as edições feitas.
func (f *File) Bytes() []byte { return f.data }

func (f *File) textOf(o *object) string {
	r := reader{data: f.data, pos: o.off + 5}
	s, _ := r.text()
	return s
}

type patch struct {
	from, to int
	data     []byte
}

// apply troca os trechos e relê o resultado, para que uma edição nunca deixe um
// arquivo ilegível.
func (f *File) apply(patches ...patch) error {
	slices.SortFunc(patches, func(a, b patch) int { return a.from - b.from })
	var out []byte
	pos := 0
	for _, p := range patches {
		out = append(append(out, f.data[pos:p.from]...), p.data...)
		pos = p.to
	}
	next, err := Parse(append(out, f.data[pos:]...))
	if err != nil {
		return err
	}
	*f = *next
	return nil
}

func stringRecord(id int32, s string) []byte {
	return appendText(binary.LittleEndian.AppendUint32([]byte{recString}, uint32(id)), s)
}

// setText troca o texto só na posição de v. O .NET grava uma vez o texto que
// aparece em vários campos, muitas vezes por coincidência (dois itens com a mesma
// constante), e editar um deles não pode mudar os outros. Por isso a posição
// editada ganha um registro próprio; se era ela que guardava o texto, ele passa
// para a primeira das que ainda o usam.
func (f *File) setText(v value, s string) error {
	if len(s) > math.MaxInt32 {
		return errors.New("o texto é grande demais")
	}
	i := slices.IndexFunc(f.messages, func(m *message) bool { return v.off < m.end })
	m, o := f.messages[i], v.obj
	heir := -1
	if v.kind == isInline {
		for _, other := range m.objects {
			for _, w := range other.items {
				if w.kind == isReference && w.obj == o && (heir < 0 || w.off < heir) {
					heir = w.off
				}
			}
		}
		if heir < 0 {
			return f.apply(patch{o.off, o.end, stringRecord(o.id, s)})
		}
	}
	if m.maxID == math.MaxInt32 {
		return errors.New("NRBF: não há mais ids livres para separar este texto dos iguais a ele")
	}
	record := stringRecord(m.maxID+1, s)
	if v.kind == isReference {
		return f.apply(patch{v.off, v.off + 5, record})
	}
	return f.apply(patch{o.off, o.end, record}, patch{heir, heir + 5, f.data[o.off:o.end]})
}

// Package godot lê e altera os dois formatos de save do Godot 4: o ConfigFile,
// em texto, e os valores gravados por FileAccess.store_var, em binário.
//
// A referência é o código do Godot 4.8-stable: core/io/marshalls.cpp,
// core/io/file_access.cpp, core/io/config_file.cpp e
// core/variant/variant_parser.cpp.
package godot

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	// ErrNotGodot indica que os dados não estão em nenhum dos dois formatos.
	ErrNotGodot = errors.New("não é um ConfigFile nem uma sequência de valores de store_var do Godot 4")
	// ErrEncrypted indica um arquivo de FileAccessEncrypted.
	ErrEncrypted = errors.New("o arquivo usa a criptografia do Godot (save_encrypted ou open_encrypted) e não pode ser aberto sem a chave do jogo")
	// ErrReadOnly indica um valor que só pode ser visto.
	ErrReadOnly = errors.New("este valor do Godot é somente leitura")
)

// kind é o Variant::Type do Godot 4.
type kind uint8

const (
	kNil kind = iota
	kBool
	kInt
	kFloat
	kString
	kVector2
	kVector2i
	kRect2
	kRect2i
	kVector3
	kVector3i
	kTransform2D
	kVector4
	kVector4i
	kPlane
	kQuaternion
	kAABB
	kBasis
	kTransform3D
	kProjection
	kColor
	kStringName
	kNodePath
	kRID
	kObject
	kCallable
	kSignal
	kDictionary
	kArray
	kPackedByte
	kPackedInt32
	kPackedInt64
	kPackedFloat32
	kPackedFloat64
	kPackedString
	kPackedVector2
	kPackedVector3
	kPackedColor
	kPackedVector4
	kindCount
)

var kindNames = [kindCount]string{
	"Nil", "bool", "int", "float", "String", "Vector2", "Vector2i", "Rect2", "Rect2i", "Vector3", "Vector3i",
	"Transform2D", "Vector4", "Vector4i", "Plane", "Quaternion", "AABB", "Basis", "Transform3D", "Projection",
	"Color", "StringName", "NodePath", "RID", "Object", "Callable", "Signal", "Dictionary", "Array",
	"PackedByteArray", "PackedInt32Array", "PackedInt64Array", "PackedFloat32Array", "PackedFloat64Array",
	"PackedStringArray", "PackedVector2Array", "PackedVector3Array", "PackedColorArray", "PackedVector4Array",
}

// parts dá nome aos números dos tipos compostos, na ordem em que os dois
// formatos os gravam. O Basis é gravado por linha, mas basis.x é uma coluna.
var parts = map[kind][]string{
	kVector2:     {"x", "y"},
	kVector2i:    {"x", "y"},
	kRect2:       {"position.x", "position.y", "size.x", "size.y"},
	kRect2i:      {"position.x", "position.y", "size.x", "size.y"},
	kVector3:     {"x", "y", "z"},
	kVector3i:    {"x", "y", "z"},
	kTransform2D: {"x.x", "x.y", "y.x", "y.y", "origin.x", "origin.y"},
	kVector4:     {"x", "y", "z", "w"},
	kVector4i:    {"x", "y", "z", "w"},
	kPlane:       {"x", "y", "z", "d"},
	kQuaternion:  {"x", "y", "z", "w"},
	kAABB:        {"position.x", "position.y", "position.z", "size.x", "size.y", "size.z"},
	kBasis:       {"x.x", "y.x", "z.x", "x.y", "y.y", "z.y", "x.z", "y.z", "z.z"},
	kTransform3D: {
		"basis.x.x", "basis.y.x", "basis.z.x", "basis.x.y", "basis.y.y", "basis.z.y",
		"basis.x.z", "basis.y.z", "basis.z.z", "origin.x", "origin.y", "origin.z",
	},
	kProjection: {
		"x.x", "x.y", "x.z", "x.w", "y.x", "y.y", "y.z", "y.w",
		"z.x", "z.y", "z.z", "z.w", "w.x", "w.y", "w.z", "w.w",
	},
	kColor: {"r", "g", "b", "a"},
}

func intParts(k kind) bool {
	return k == kVector2i || k == kRect2i || k == kVector3i || k == kVector4i
}

// packed diz o que há em cada vetor de tipo fixo. PackedByteArray fica de fora
// porque é mostrado como um valor só.
var packed = map[kind]kind{
	kPackedInt32: kInt, kPackedInt64: kInt, kPackedFloat32: kFloat, kPackedFloat64: kFloat, kPackedString: kString,
	kPackedVector2: kVector2, kPackedVector3: kVector3, kPackedColor: kColor, kPackedVector4: kVector4,
}

// form é como um valor simples está gravado, para que a edição não mude o tipo
// nem o tamanho dele.
type form uint8

const (
	opaque     form = iota // só pode ser visto
	textBool               // true
	textInt                // 1
	textInt32              // número dentro de um Vector2i, por exemplo
	textFloat              // 1.0
	textPart               // número dentro de um Vector2, que dispensa o ".0"
	textString             // "a"
	binBool
	binInt32
	binInt64
	binFloat32
	binFloat64
	binString
	binStringZ // os textos de PackedStringArray terminam em zero
)

// node é um valor do arquivo. Só guarda onde ele está: o conteúdo é lido dos
// dados quando pedido.
type node struct {
	key        string // vazio nos vetores, em que a chave é a posição
	kind       kind
	form       form
	locked     bool // faz parte de um objeto
	start, end int
	children   []node
}

// classKey é a chave do nome da classe entre as propriedades de um objeto.
const classKey = "(classe)"

const maxDepth = 1024 // o limite do próprio Godot

// maxValues limita a memória: cada valor ocupa 4 bytes ou menos no arquivo e muito
// mais do que isso na árvore, e um arquivo comprimido pode declarar milhões deles.
const maxValues = 4 << 20

var (
	errDepth   = errors.New("aninhamento excessivo")
	errTooMany = fmt.Errorf("o save do Godot tem mais de %d valores", maxValues)
)

// Node é um valor mostrado na árvore.
type Node struct {
	Key      string
	Kind     string // object, array, string, number, bool, null
	Value    string
	Children int
	ReadOnly bool
}

// File é um arquivo aberto. Uma edição só troca os bytes do valor alterado.
type File struct {
	Binary bool
	data   []byte
	root   []node
	vars   []int // no binário, a posição de cada valor de store_var
	count  int
}

// Parse reconhece o formato pelo conteúdo.
func Parse(data []byte) (*File, error) {
	if encrypted(data) {
		return nil, ErrEncrypted
	}
	for _, binary := range []bool{true, false} {
		if f, err := open(data, binary); err == nil || errors.Is(err, errTooMany) {
			return f, err
		}
	}
	return nil, ErrNotGodot
}

// add conta n valores antes que eles ocupem memória.
func (f *File) add(n int) error {
	if f.count += n; f.count > maxValues {
		return errTooMany
	}
	return nil
}

func open(data []byte, binary bool) (*File, error) {
	f := &File{Binary: binary, data: data}
	if binary {
		return f, f.parseVars()
	}
	return f, f.parseConfig()
}

// encrypted confere o cabeçalho inteiro, porque "GDEC" sozinho também pode ser o
// começo de um texto em base64: marca, MD5, tamanho, IV e blocos de 16 bytes.
func encrypted(data []byte) bool {
	const header = 4 + 16 + 8 + 16
	if len(data) < header || !bytes.HasPrefix(data, []byte("GDEC")) {
		return false
	}
	size, body := binary.LittleEndian.Uint64(data[20:]), uint64(len(data)-header)
	return size <= body && body-size < 16 && body%16 == 0
}

// Bytes devolve o arquivo. Quem chama não deve alterar o resultado.
func (f *File) Bytes() []byte { return f.data }

func (f *File) lookup(path []string) (*node, error) {
	cur := &node{kind: kDictionary, children: f.root}
	for _, key := range path {
		i := -1
		if isList(cur.kind) {
			if n, err := strconv.Atoi(key); err == nil && n >= 0 && n < len(cur.children) && strconv.Itoa(n) == key {
				i = n
			}
		} else {
			i = slices.IndexFunc(cur.children, func(n node) bool { return n.key == key })
		}
		if i < 0 {
			return nil, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
		}
		cur = &cur.children[i]
	}
	return cur, nil
}

func isList(k kind) bool { return k == kArray || packed[k] != 0 }

// Children lista os filhos do valor em path.
func (f *File) Children(path []string) ([]Node, error) {
	parent, err := f.lookup(path)
	if err != nil {
		return nil, err
	}
	out := make([]Node, len(parent.children))
	for i := range parent.children {
		c := &parent.children[i]
		n := Node{Key: c.key, Children: len(c.children)}
		if isList(parent.kind) {
			n.Key = strconv.Itoa(i)
		}
		switch {
		case isList(c.kind):
			n.Kind = "array"
		case c.kind == kDictionary || c.children != nil:
			n.Kind = "object"
		default:
			n.Value, n.ReadOnly = f.value(c), c.form == opaque || c.locked
			switch c.kind {
			case kNil:
				n.Kind = "null"
			case kBool:
				n.Kind = "bool"
			case kInt, kFloat:
				n.Kind = "number"
			default:
				n.Kind = "string"
			}
		}
		out[i] = n
	}
	return out, nil
}

// Set troca um valor simples, mantendo o tipo e o tamanho dele.
func (f *File) Set(path []string, value string) error { return f.set(path, value, true) }

// Check devolve o erro que Set daria, sem mudar o arquivo.
func (f *File) Check(path []string, value string) error { return f.set(path, value, false) }

func (f *File) set(path []string, value string, write bool) error {
	n, err := f.lookup(path)
	if err != nil {
		return err
	}
	if n.form == opaque || n.locked {
		return ErrReadOnly
	}
	raw, err := encode(n.form, value)
	if err != nil || !write {
		return err
	}
	data := slices.Concat(f.data[:n.start], raw, f.data[n.end:])
	if f.Binary {
		i, _ := slices.BinarySearch(f.vars, n.start)
		at := data[f.vars[i-1]:]
		binary.LittleEndian.PutUint32(at, binary.LittleEndian.Uint32(at)+uint32(len(raw)-(n.end-n.start)))
	}
	next, err := open(data, f.Binary)
	if err != nil {
		return fmt.Errorf("a alteração deixaria o arquivo ilegível: %w", err)
	}
	*f = *next
	return nil
}

func (f *File) value(n *node) string {
	raw := f.data[n.start:n.end]
	u32 := func() uint32 { return binary.LittleEndian.Uint32(raw) }
	switch n.form {
	case textString:
		s, _ := unquote(raw)
		return s
	case binBool:
		return strconv.FormatBool(u32() != 0)
	case binInt32:
		return strconv.Itoa(int(int32(u32())))
	case binInt64:
		return strconv.FormatInt(int64(binary.LittleEndian.Uint64(raw)), 10)
	case binFloat32:
		return withPoint(formatFloat(float64(math.Float32frombits(u32())), 32))
	case binFloat64:
		return withPoint(formatFloat(math.Float64frombits(binary.LittleEndian.Uint64(raw)), 64))
	case binString:
		return string(raw[4 : 4+u32()])
	case binStringZ:
		return string(raw[4 : 4+u32()-1])
	case opaque:
		if f.Binary {
			return describe(n.kind, raw)
		}
	}
	return string(raw)
}

func encode(f form, value string) ([]byte, error) {
	number := strings.TrimSpace(value)
	parseInt := func(bits int) (int64, error) {
		v, err := strconv.ParseInt(number, 10, bits)
		if err != nil {
			return 0, fmt.Errorf("%q não é um número inteiro de %d bits, o tipo do valor atual", value, bits)
		}
		return v, nil
	}
	parseFloat := func(bits int) (float64, error) {
		if number == "inf_neg" {
			return math.Inf(-1), nil
		}
		v, err := strconv.ParseFloat(number, bits)
		if err != nil {
			return 0, fmt.Errorf("%q não é um número que caiba em %d bits, o tamanho do valor atual", value, bits)
		}
		if math.IsNaN(v) {
			// O NaN do Go tem outros bits.
			v = math.Float64frombits(0x7FF8 << 48)
		}
		return v, nil
	}
	switch f {
	case textBool, binBool:
		v, err := strconv.ParseBool(number)
		if err != nil {
			return nil, errors.New("o valor atual é lógico: use true ou false")
		}
		if f == textBool {
			return strconv.AppendBool(nil, v), nil
		}
		if v {
			return []byte{1, 0, 0, 0}, nil
		}
		return []byte{0, 0, 0, 0}, nil
	case textInt, textInt32, binInt32, binInt64:
		bits := 64
		if f == textInt32 || f == binInt32 {
			bits = 32
		}
		v, err := parseInt(bits)
		switch {
		case err != nil:
			return nil, err
		case f == binInt32:
			return binary.LittleEndian.AppendUint32(nil, uint32(v)), nil
		case f == binInt64:
			return binary.LittleEndian.AppendUint64(nil, uint64(v)), nil
		}
		return strconv.AppendInt(nil, v, 10), nil
	case textFloat, textPart, binFloat64:
		v, err := parseFloat(64)
		switch {
		case err != nil:
			return nil, err
		case f == binFloat64:
			return binary.LittleEndian.AppendUint64(nil, math.Float64bits(v)), nil
		case math.IsInf(v, -1):
			// O parser atual também aceita "-inf", mas só este nome vale em todo o Godot 4.
			return []byte("inf_neg"), nil
		case f == textFloat:
			return []byte(withPoint(formatFloat(v, 64))), nil
		}
		return []byte(formatFloat(v, 64)), nil
	case binFloat32:
		v, err := parseFloat(32)
		if err != nil {
			return nil, err
		}
		return binary.LittleEndian.AppendUint32(nil, math.Float32bits(float32(v))), nil
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return nil, errors.New("o texto não é UTF-8 válido ou tem um caractere nulo")
	}
	if f == textString {
		return quote(value), nil
	}
	if f == binStringZ {
		value += "\x00"
	}
	raw := binary.LittleEndian.AppendUint32(nil, uint32(len(value)))
	raw = append(raw, value...)
	return append(raw, make([]byte, padding(len(value)))...), nil
}

// formatFloat escreve um número como o Godot, com o menor texto que o reproduz.
func formatFloat(v float64, bits int) string {
	switch {
	case math.IsNaN(v):
		return "nan"
	case math.IsInf(v, 1):
		return "inf"
	case math.IsInf(v, -1):
		return "-inf"
	case v == 0 || math.Abs(v) >= 1e-4 && math.Abs(v) < 1e15:
		return strconv.FormatFloat(v, 'f', -1, bits)
	}
	return strconv.FormatFloat(v, 'e', -1, bits)
}

// withPoint marca um número como float: no Godot, 1 e 1.0 têm tipos diferentes.
func withPoint(s string) string {
	if strings.ContainsAny(s, ".en") { // expoente, inf e nan já são float
		return s
	}
	return s + ".0"
}

// uniqueKeys torna únicas as chaves de um nível. Um Dictionary pode ter 1 e "1",
// que na árvore teriam o mesmo nome.
func uniqueKeys(nodes []node) {
	used, repeats := make(map[string]bool, len(nodes)), map[string]int{}
	for i := range nodes {
		n, key := &nodes[i], nodes[i].key
		for used[n.key] {
			repeats[key]++
			n.key = fmt.Sprintf("%s (%d)", key, repeats[key]+1)
		}
		used[n.key] = true
	}
}

// label é o nome de um valor usado como chave de Dictionary. Os vetores e
// dicionários ficam só com o nome do tipo, porque aninhados repetiriam o conteúdo
// a cada nível.
func (f *File) label(n *node) string {
	switch {
	case n.kind == kString || n.kind == kStringName:
		return f.value(n)
	case n.kind == kObject || n.kind == kDictionary || isList(n.kind):
		return kindNames[n.kind]
	case f.Binary && n.children != nil:
		values := make([]string, len(n.children))
		for i := range n.children {
			values[i] = f.value(&n.children[i])
		}
		return kindNames[n.kind] + "(" + strings.Join(values, ", ") + ")"
	case f.Binary:
		return f.value(n)
	}
	return string(f.data[n.start:n.end])
}

// group reparte os números de um vetor de Vector2, por exemplo, em um objeto
// para cada elemento.
func group(k kind, numbers []node) []node {
	names := parts[k]
	out := make([]node, 0, len(numbers)/len(names))
	for part := range slices.Chunk(numbers, len(names)) {
		out = append(out, named(k, part))
	}
	return out
}

func named(k kind, numbers []node) node {
	for i, name := range parts[k] {
		numbers[i].key = name
	}
	return node{kind: k, start: numbers[0].start, end: numbers[len(numbers)-1].end, children: numbers}
}

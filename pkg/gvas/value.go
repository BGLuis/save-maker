package gvas

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ticks"
)

type form uint8

const (
	opaque form = iota // só pode ser visto
	null
	object
	list

	// Formas que read troca pela do que encontrou.
	structure
	richText
	assetPath
	nameList

	boolean
	boolFlag // um bit das opções da propriedade
	integer
	unsigned
	float
	text
	name // FName: um texto de até maxName caracteres
	guid
	date
	span
	raw16
)

// maxName é o maior FName; a Unreal encerra o jogo ao ler um mais longo.
const maxName = 1023

// shape é como um valor está gravado. Os que têm parts são estruturas de tamanho
// fixo, gravadas sem os nomes dos campos.
type shape struct {
	form  form
	size  int // 0 se varia
	typ   string
	parts []part
}

type part struct {
	key   string
	shape *shape
}

var (
	opaqueShape = &shape{form: opaque}
	nullShape   = &shape{form: null}
	objectShape = &shape{form: object}
	listShape   = &shape{form: list}
	structShape = &shape{form: structure}
	boolShape   = &shape{form: boolean, size: 1, typ: "BoolProperty"}
	flagShape   = &shape{form: boolFlag, size: 1}
	nameShape   = &shape{form: name}
	// unknown16 é uma estrutura de tipo não informado. O uesave supõe que seja um
	// GUID; aqui os bytes aparecem do mesmo jeito, mas só para leitura.
	unknown16 = &shape{form: raw16, size: 16}

	scalars = map[string]*shape{
		"BoolProperty":       boolShape,
		"Int8Property":       {form: integer, size: 1, typ: "Int8Property"},
		"Int16Property":      {form: integer, size: 2, typ: "Int16Property"},
		"IntProperty":        {form: integer, size: 4, typ: "IntProperty"},
		"Int64Property":      {form: integer, size: 8, typ: "Int64Property"},
		"UInt8Property":      {form: unsigned, size: 1, typ: "ByteProperty"},
		"UInt16Property":     {form: unsigned, size: 2, typ: "UInt16Property"},
		"UInt32Property":     {form: unsigned, size: 4, typ: "UInt32Property"},
		"UInt64Property":     {form: unsigned, size: 8, typ: "UInt64Property"},
		"FloatProperty":      {form: float, size: 4, typ: "FloatProperty"},
		"DoubleProperty":     {form: float, size: 8, typ: "DoubleProperty"},
		"StrProperty":        {form: text},
		"NameProperty":       nameShape,
		"EnumProperty":       nameShape,
		"ObjectProperty":     {form: text},
		"InterfaceProperty":  {form: text},
		"SoftObjectProperty": {form: assetPath},
		"TextProperty":       {form: richText},
	}

	floatNatives  = natives(scalars["FloatProperty"])
	doubleNatives = natives(scalars["DoubleProperty"])
)

// natives são as estruturas que a Unreal grava em um formato próprio. A UE5
// passou os números de várias delas de float para double.
func natives(real *shape) map[string]*shape {
	of := func(s *shape, keys ...string) *shape {
		out := &shape{form: object, size: s.size * len(keys)}
		for _, k := range keys {
			out.parts = append(out.parts, part{k, s})
		}
		return out
	}
	box := func(keys ...string) *shape {
		out := of(real, keys...)
		out.size++
		out.parts = append(out.parts, part{"IsValid", boolShape})
		return out
	}
	i32, path := scalars["IntProperty"], scalars["SoftObjectProperty"]
	return map[string]*shape{
		"Guid":        {form: guid, size: 16},
		"DateTime":    {form: date, size: 8},
		"Timespan":    {form: span, size: 8},
		"Vector":      of(real, "X", "Y", "Z"),
		"Vector2D":    of(real, "X", "Y"),
		"Vector4":     of(real, "X", "Y", "Z", "W"),
		"Quat":        of(real, "X", "Y", "Z", "W"),
		"Rotator":     of(real, "Pitch", "Yaw", "Roll"),
		"Box":         box("Min.X", "Min.Y", "Min.Z", "Max.X", "Max.Y", "Max.Z"),
		"Box2D":       box("Min.X", "Min.Y", "Max.X", "Max.Y"),
		"IntVector":   of(i32, "X", "Y", "Z"),
		"IntPoint":    of(i32, "X", "Y"),
		"LinearColor": of(scalars["FloatProperty"], "R", "G", "B", "A"),
		// O FColor é um inteiro ARGB, que em little-endian começa pelo azul.
		"Color":                of(scalars["UInt8Property"], "B", "G", "R", "A"),
		"SoftObjectPath":       path,
		"SoftClassPath":        path,
		"GameplayTagContainer": {form: nameList},
	}
}

// wide diz se o FString está em UTF-16.
func wide(raw []byte) bool { return raw[3]&0x80 != 0 }

// decodeText lê um FString com o tamanho na frente e o zero no fim.
func decodeText(raw []byte) string {
	if len(raw) == 4 {
		return ""
	}
	if !wide(raw) {
		return strings.ToValidUTF8(string(raw[4:len(raw)-1]), "\uFFFD")
	}
	units := make([]uint16, (len(raw)-6)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[4+2*i:])
	}
	return string(utf16.Decode(units))
}

func ascii[T string | []byte](s T) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// encodeText mantém a codificação de old, a não ser que o texto não caiba nela: a
// Unreal só grava ASCII com um byte por caractere.
func encodeText(s string, old []byte) []byte {
	if s == "" {
		return make([]byte, 4)
	}
	if ascii(s) && !wide(old) {
		return append(append(binary.LittleEndian.AppendUint32(nil, uint32(len(s)+1)), s...), 0)
	}
	units := utf16.Encode([]rune(s))
	out := binary.LittleEndian.AppendUint32(nil, uint32(-int32(len(units)+1)))
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return append(out, 0, 0)
}

func bits(raw []byte) uint64 {
	var full [8]byte
	copy(full[:], raw)
	return binary.LittleEndian.Uint64(full[:])
}

// show devolve o tipo e o texto de um valor simples. editable é falso nos que não
// têm como ser escritos de volta.
func (s *shape) show(raw []byte) (kind, value string, editable bool) {
	switch s.form {
	case null:
		return "null", "null", false
	case boolean:
		return "bool", strconv.FormatBool(raw[0] != 0), true
	case boolFlag:
		return "bool", strconv.FormatBool(raw[0]&flagBoolTrue != 0), true
	case integer:
		unused := 64 - 8*s.size
		return "number", strconv.FormatInt(int64(bits(raw)<<unused)>>unused, 10), true
	case unsigned:
		return "number", strconv.FormatUint(bits(raw), 10), true
	case float:
		if s.size == 4 {
			return "number", showFloat(float64(math.Float32frombits(uint32(bits(raw)))), 32), true
		}
		return "number", showFloat(math.Float64frombits(bits(raw)), 64), true
	case text, name:
		// Fora do ASCII, um texto de um byte por caractere depende do computador que
		// o gravou.
		return "string", decodeText(raw), wide(raw) || ascii(raw[4:])
	case guid, raw16:
		// Quatro inteiros, escritos como faz o FGuid::ToString.
		var b [16]byte
		for i := range b {
			b[i] = raw[i^3]
		}
		h := strings.ToUpper(hex.EncodeToString(b[:]))
		return "string", h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], s.form == guid
	case date:
		if d, ok := ticks.ShowDate(int64(bits(raw))); ok {
			return "string", d, true
		}
		return "string", "data inválida", false
	case span:
		return "string", ticks.ShowSpan(int64(bits(raw))), true
	}
	return "string", fmt.Sprintf("(%d bytes)", len(raw)), false
}

// name é o texto de um valor usado como chave de um mapa.
func (s *shape) name(raw []byte) string {
	if s.parts == nil {
		_, value, _ := s.show(raw)
		return value
	}
	values := make([]string, len(s.parts))
	for i, p := range s.parts {
		values[i] = p.shape.name(raw[:p.shape.size])
		raw = raw[p.shape.size:]
	}
	return strings.Join(values, ",")
}

// showFloat só usa expoente nos números que ficariam longos demais sem ele.
func showFloat(f float64, bits int) string {
	if a := math.Abs(f); a != 0 && (a < 1e-6 || a >= 1e21) {
		return strconv.FormatFloat(f, 'g', -1, bits)
	}
	return strconv.FormatFloat(f, 'f', -1, bits)
}

// parse converte o texto digitado nos bytes do valor. old são os bytes atuais.
func (s *shape) parse(value string, old []byte) ([]byte, error) {
	if s.form == text || s.form == name {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return nil, errors.New("o texto não é UTF-8 válido ou tem um caractere nulo")
		}
		if s.form == name && len(utf16.Encode([]rune(value))) > maxName {
			return nil, fmt.Errorf("este campo guarda um nome da Unreal, de até %d caracteres", maxName)
		}
		return encodeText(value, old), nil
	}
	value = strings.TrimSpace(value)
	var n uint64
	var err error
	switch s.form {
	case boolean, boolFlag:
		on, err := strconv.ParseBool(value)
		if err != nil {
			return nil, errors.New("o valor atual é lógico: use true ou false")
		}
		if s.form == boolFlag {
			n = uint64(old[0] &^ flagBoolTrue)
		}
		if on && s.form == boolFlag {
			n |= flagBoolTrue
		} else if on {
			n = 1
		}
	case integer:
		var i int64
		i, err = strconv.ParseInt(value, 10, 8*s.size)
		n = uint64(i)
	case unsigned:
		n, err = strconv.ParseUint(value, 10, 8*s.size)
	case float:
		var f float64
		f, err = strconv.ParseFloat(value, 8*s.size)
		if err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
			err = strconv.ErrSyntax
		}
		if n = math.Float64bits(f); s.size == 4 {
			n = uint64(math.Float32bits(float32(f)))
		}
	case guid:
		b, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
		if err != nil || len(b) != 16 {
			return nil, fmt.Errorf("%q não é um GUID como 00112233-4455-6677-8899-AABBCCDDEEFF", value)
		}
		out := make([]byte, 16)
		for i := range out {
			out[i] = b[i^3]
		}
		return out, nil
	case date, span:
		parse := ticks.ParseDate
		if s.form == span {
			parse = ticks.ParseSpan
		}
		i, err := parse(value)
		if err != nil {
			return nil, err
		}
		n = uint64(i)
	}
	if errors.Is(err, strconv.ErrRange) {
		return nil, fmt.Errorf("%s não cabe neste campo, um número de %d bits", value, 8*s.size)
	}
	if err != nil {
		return nil, fmt.Errorf("%q não é um valor válido para %s", value, s.typ)
	}
	return binary.LittleEndian.AppendUint64(nil, n)[:s.size], nil
}

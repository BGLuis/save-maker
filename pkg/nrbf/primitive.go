package nrbf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// primitive é um tipo primitivo (2.1.2.3).
type primitive uint8

const (
	primBool     primitive = 1
	primByte     primitive = 2
	primChar     primitive = 3
	primDecimal  primitive = 5
	primDouble   primitive = 6
	primInt16    primitive = 7
	primInt32    primitive = 8
	primInt64    primitive = 9
	primSByte    primitive = 10
	primSingle   primitive = 11
	primTimeSpan primitive = 12
	primDateTime primitive = 13
	primUInt16   primitive = 14
	primUInt32   primitive = 15
	primUInt64   primitive = 16
)

// size é o tamanho em bytes; 0 se varia com o valor.
func (p primitive) size() int {
	switch p {
	case primBool, primByte, primSByte:
		return 1
	case primInt16, primUInt16:
		return 2
	case primInt32, primUInt32, primSingle:
		return 4
	case primInt64, primUInt64, primDouble, primTimeSpan, primDateTime:
		return 8
	}
	return 0
}

func (r *reader) primitiveType() (primitive, error) {
	b, err := r.byte()
	if p := primitive(b); err == nil && p.size() == 0 && p != primChar && p != primDecimal {
		return 0, fmt.Errorf("NRBF: tipo primitivo %d inválido", b)
	}
	return primitive(b), err
}

// maxDecimalText é o maior decimal do .NET: sinal, zero, ponto e 28 casas.
const maxDecimalText = 31

func (r *reader) primitive(p primitive) (value, error) {
	v := value{off: r.pos, kind: isPrimitive, prim: p}
	var err error
	switch p {
	case primDecimal:
		var text string
		if text, err = r.text(); err == nil && len(text) > maxDecimalText {
			err = errors.New("NRBF: número decimal longo demais")
		}
	case primChar:
		c, size := utf8.DecodeRune(r.data[r.pos:])
		if c == utf8.RuneError && size <= 1 || c > 0xFFFF {
			return v, errTruncated
		}
		r.pos += size
	default:
		_, err = r.take(p.size())
	}
	return v, err
}

// Os ticks do .NET têm 100 ns e contam de 1/1/0001.
const (
	ticksPerSecond = 10_000_000
	ticksPerDay    = 86_400 * ticksPerSecond
	unixTicks      = 621_355_968_000_000_000
	maxTicks       = 3_155_378_975_999_999_999
	dateLayout     = "2006-01-02T15:04:05.9999999"

	kindUTC = 1
)

// show devolve o tipo e o texto de um primitivo, e onde os bytes dele terminam.
// editable é falso nos valores que não têm como ser escritos de volta.
func (p primitive) show(data []byte, off int) (kind, text string, end int, editable bool) {
	b := data[off:]
	kind, end, editable = "number", off+p.size(), true
	switch p {
	case primBool:
		return "bool", strconv.FormatBool(b[0] != 0), end, true
	case primByte:
		text = strconv.Itoa(int(b[0]))
	case primSByte:
		text = strconv.Itoa(int(int8(b[0])))
	case primInt16:
		text = strconv.Itoa(int(int16(binary.LittleEndian.Uint16(b))))
	case primUInt16:
		text = strconv.Itoa(int(binary.LittleEndian.Uint16(b)))
	case primInt32:
		text = strconv.Itoa(int(int32(binary.LittleEndian.Uint32(b))))
	case primUInt32:
		text = strconv.FormatUint(uint64(binary.LittleEndian.Uint32(b)), 10)
	case primInt64:
		text = strconv.FormatInt(int64(binary.LittleEndian.Uint64(b)), 10)
	case primUInt64:
		text = strconv.FormatUint(binary.LittleEndian.Uint64(b), 10)
	case primSingle:
		text = showFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), 32)
	case primDouble:
		text = showFloat(math.Float64frombits(binary.LittleEndian.Uint64(b)), 64)
	case primTimeSpan:
		kind, text = "string", showSpan(int64(binary.LittleEndian.Uint64(b)))
	case primDateTime:
		kind = "string"
		raw := binary.LittleEndian.Uint64(b)
		ticks := int64(raw & (1<<62 - 1))
		if ticks > maxTicks {
			return kind, "data inválida", end, false
		}
		ticks -= unixTicks
		sec := ticks / ticksPerSecond
		text = time.Unix(sec, (ticks-sec*ticksPerSecond)*100).UTC().Format(dateLayout)
		if raw>>62 == kindUTC {
			text += "Z"
		}
	case primDecimal:
		r := reader{data: data, pos: off}
		text, _ = r.text()
		end = r.pos
	case primChar:
		c, size := utf8.DecodeRune(b)
		kind, text, end = "string", string(c), off+size
	}
	return kind, text, end, editable
}

// showFloat só usa expoente nos números que ficariam longos demais sem ele.
func showFloat(f float64, bits int) string {
	if a := math.Abs(f); a != 0 && (a < 1e-6 || a >= 1e21) {
		return strconv.FormatFloat(f, 'g', -1, bits)
	}
	return strconv.FormatFloat(f, 'f', -1, bits)
}

// parse converte o texto digitado nos bytes do tipo. old são os bytes atuais.
func (p primitive) parse(text string, old []byte) ([]byte, error) {
	if p == primChar {
		if units := utf16.Encode([]rune(text)); len(units) != 1 {
			return nil, errors.New("este campo guarda exatamente um caractere")
		}
		return []byte(text), nil
	}
	text = strings.TrimSpace(text)
	switch p {
	case primBool:
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, errors.New("o valor atual é lógico: use true ou false")
		}
		if b {
			return []byte{1}, nil
		}
		return []byte{0}, nil
	case primSingle, primDouble:
		bits := p.size() * 8
		f, err := strconv.ParseFloat(text, bits)
		if errors.Is(err, strconv.ErrRange) {
			return nil, fmt.Errorf("%s não cabe em um número de %d bits", text, bits)
		}
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("%q não é um número", text)
		}
		if p == primSingle {
			return binary.LittleEndian.AppendUint32(nil, math.Float32bits(float32(f))), nil
		}
		return binary.LittleEndian.AppendUint64(nil, math.Float64bits(f)), nil
	case primDecimal:
		if err := checkDecimal(text); err != nil {
			return nil, err
		}
		return appendText(nil, text), nil
	case primTimeSpan:
		ticks, err := parseSpan(text)
		return binary.LittleEndian.AppendUint64(nil, uint64(ticks)), err
	case primDateTime:
		kind := binary.LittleEndian.Uint64(old) >> 62
		if kind == kindUTC {
			text = strings.TrimSuffix(text, "Z")
		}
		t, err := time.Parse(dateLayout, text)
		if err != nil || t.Year() < 1 {
			return nil, fmt.Errorf("%q não é uma data como 2024-12-31T23:59:59", text)
		}
		ticks := t.Unix()*ticksPerSecond + int64(t.Nanosecond()/100) + unixTicks
		return binary.LittleEndian.AppendUint64(nil, uint64(ticks)|kind<<62), nil
	}
	return p.parseInt(text)
}

func (p primitive) parseInt(text string) ([]byte, error) {
	bits := p.size() * 8
	var n uint64
	var err error
	switch p {
	case primByte, primUInt16, primUInt32, primUInt64:
		n, err = strconv.ParseUint(text, 10, bits)
		if _, negative := strconv.ParseInt(text, 10, 64); err != nil && negative == nil {
			err = strconv.ErrRange
		}
	default:
		var i int64
		i, err = strconv.ParseInt(text, 10, bits)
		n = uint64(i)
	}
	if errors.Is(err, strconv.ErrRange) {
		return nil, fmt.Errorf("%s não cabe neste campo, um inteiro de %d bits", text, bits)
	}
	if err != nil {
		return nil, fmt.Errorf("%q não é um número inteiro", text)
	}
	return binary.LittleEndian.AppendUint64(nil, n)[:p.size()], nil
}

var (
	decimalText = regexp.MustCompile(`^-?([0-9]+)(?:\.([0-9]+))?$`)
	maxDecimal  = new(big.Int).Lsh(big.NewInt(1), 96)
	spanText    = regexp.MustCompile(`^(-)?(?:([0-9]{1,8})\.)?([0-9]{1,2}):([0-9]{1,2}):([0-9]{1,2})(?:\.([0-9]{1,7}))?$`)
)

// checkDecimal aceita só o que o decimal do .NET guarda sem arredondar: um
// inteiro de 96 bits com até 28 casas.
func checkDecimal(text string) error {
	m := decimalText.FindStringSubmatch(text)
	if m == nil {
		return fmt.Errorf("%q não é um número", text)
	}
	if n, _ := new(big.Int).SetString(m[1]+m[2], 10); len(m[2]) > 28 || n.Cmp(maxDecimal) >= 0 {
		return fmt.Errorf("%s não cabe no tipo decimal", text)
	}
	return nil
}

// showSpan escreve a duração como o .NET: [-][d.]hh:mm:ss[.fffffff].
func showSpan(ticks int64) string {
	n, out := uint64(ticks), ""
	if ticks < 0 {
		n, out = -n, "-"
	}
	if days := n / ticksPerDay; days > 0 {
		out += fmt.Sprintf("%d.", days)
	}
	sec := n % ticksPerDay / ticksPerSecond
	out += fmt.Sprintf("%02d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	if frac := n % ticksPerSecond; frac > 0 {
		out += fmt.Sprintf(".%07d", frac)
	}
	return out
}

func parseSpan(text string) (int64, error) {
	bad := fmt.Errorf("%q não é uma duração como 1.23:59:59 (dias.horas:minutos:segundos)", text)
	m := spanText.FindStringSubmatch(text)
	if m == nil {
		return 0, bad
	}
	var part [4]uint64
	for i := range part {
		part[i], _ = strconv.ParseUint("0"+m[i+2], 10, 64)
	}
	frac, _ := strconv.ParseUint((m[6] + "0000000")[:7], 10, 64)
	if part[0] > math.MaxInt64/ticksPerDay || part[1] > 23 || part[2] > 59 || part[3] > 59 {
		return 0, bad
	}
	n := part[0]*ticksPerDay + (part[1]*3600+part[2]*60+part[3])*ticksPerSecond + frac
	if m[1] != "" && n <= 1<<63 {
		return int64(-n), nil
	}
	if n > math.MaxInt64 {
		return 0, bad
	}
	return int64(n), nil
}

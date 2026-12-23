package wolf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// Type é um tipo (tabela) de banco de dados com os nomes dados pelo autor.
type Type struct {
	Name   string
	Fields []string
	Rows   []string
}

// FieldName devolve o nome do campo, ou "" quando não existe.
func (t Type) FieldName(i int) string { return at(t.Fields, i) }

// RowName devolve o nome da linha, ou "" quando não existe.
func (t Type) RowName(i int) string { return at(t.Rows, i) }

func at(s []string, i int) string {
	if i < 0 || i >= len(s) {
		return ""
	}
	return s[i]
}

func decodeText(raw []byte, isUTF8 bool) string {
	raw = bytes.TrimSuffix(raw, []byte{0})
	if isUTF8 {
		return strings.ToValidUTF8(string(raw), "\uFFFD")
	}
	out, err := japanese.ShiftJIS.NewDecoder().Bytes(raw)
	if err != nil {
		return strings.ToValidUTF8(string(raw), "\uFFFD")
	}
	return string(out)
}

func encodeText(text string, isUTF8 bool) ([]byte, error) {
	if isUTF8 {
		return append([]byte(text), 0), nil
	}
	out, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(text))
	if err != nil {
		return nil, errors.New("o jogo usa Shift-JIS e o texto tem caracteres fora dessa codificação")
	}
	return append(out, 0), nil
}

var errProject = errors.New("wolf: não foi possível decifrar o .project (possível proteção do Wolf RPG Pro)")

// decryptProject desfaz o XOR de semente única dos .project da versão 3. O
// arquivo começa com o número de tipos, sempre pequeno: é isso que revela a
// semente certa.
func decryptProject(data []byte) (out []byte, isUTF8 bool, err error) {
	if len(data) < 4 {
		return nil, false, errProject
	}
	if binary.LittleEndian.Uint32(data) <= 0xFF {
		return data, false, nil
	}
	crypt := func(in []byte, seed int) []byte {
		out := make([]byte, len(in))
		s := uint32(int8(seed))
		for i, b := range in {
			s = lcg(s)
			out[i] = b ^ byte(s>>16)
		}
		return out
	}
	for seed := range 256 {
		if binary.LittleEndian.Uint32(crypt(data[:4], seed)) <= 0xFF {
			return crypt(data, seed), true, nil
		}
	}
	return nil, false, errProject
}

// ParseProject lê os nomes de tipos, campos e linhas de um .project.
func ParseProject(data []byte) ([]Type, error) {
	plain, isUTF8, err := decryptProject(data)
	if err != nil {
		return nil, err
	}
	type rawType struct {
		name         []byte
		fields, rows [][]byte
	}
	r := &reader{data: plain}
	var raws []rawType
	nonASCII, validUTF8 := false, true
	text := func() []byte {
		b := bytes.TrimSuffix(r.mem4(), []byte{0})
		nonASCII = nonASCII || bytes.ContainsFunc(b, func(c rune) bool { return c >= 0x80 })
		validUTF8 = validUTF8 && utf8.Valid(b)
		return b
	}
	r.each(int(r.u32()), func() {
		t := rawType{name: text()}
		r.each(int(r.u32()), func() { t.fields = append(t.fields, text()) })
		r.each(int(r.u32()), func() { t.rows = append(t.rows, text()) })
		r.mem4()
		r.skip(int(r.u32()))
		r.each(int(r.u32()), func() { r.mem4() })
		r.each(int(r.u32()), func() { r.each(int(r.u32()), func() { r.mem4() }) })
		r.each(int(r.u32()), func() { r.skip(4 * int(r.u32())) })
		r.skip(4 * int(r.u32()))
		raws = append(raws, t)
	})
	if r.err != nil {
		return nil, r.err
	}
	// Um .project da versão 3 pode vir sem criptografia, mas ainda em UTF-8.
	isUTF8 = isUTF8 || nonASCII && validUTF8

	types := make([]Type, len(raws))
	for i, raw := range raws {
		types[i].Name = decodeText(raw.name, isUTF8)
		for _, f := range raw.fields {
			types[i].Fields = append(types[i].Fields, decodeText(f, isUTF8))
		}
		for _, d := range raw.rows {
			types[i].Rows = append(types[i].Rows, decodeText(d, isUTF8))
		}
	}
	return types, nil
}

var datMagic = []byte("W\x00\x00OL")

// parseDatNames devolve, por tipo de um .dat, o primeiro texto de cada linha,
// onde o autor do jogo costuma guardar o nome do registro.
func parseDatNames(data []byte) ([][]string, error) {
	zeroMagic := append([]byte{0}, datMagic...)
	if !bytes.HasPrefix(data, datMagic) && !bytes.HasPrefix(data, zeroMagic) {
		data = bytes.Clone(data)
		xorCrypt(data, 0)
	}
	r := &reader{data: data}
	if bytes.HasPrefix(data, zeroMagic) {
		r.skip(1)
	}
	if !bytes.Equal(r.take(len(datMagic)), datMagic) {
		return nil, errors.New("wolf: .dat sem a assinatura do Wolf RPG")
	}
	isUTF8 := r.u8() == 0x55
	if !bytes.Equal(r.take(3), []byte("FM\x00")) {
		return nil, errors.New("wolf: cabeçalho .dat inesperado")
	}
	r.skip(1)

	var types [][]string
	r.each(int(r.u32()), func() {
		if r.u32() != 0xFFFFFFFE {
			r.err = errors.New("wolf: separador de tipo ausente no .dat")
			return
		}
		if r.u32() == stringIndicator {
			r.mem4()
		}
		ints, texts := 0, 0
		r.each(int(r.u32()), func() {
			switch f := r.u32(); {
			case f >= 2000:
				texts++
			case f >= 1000:
				ints++
			}
		})
		var names []string
		r.each(r.rows(ints+texts), func() {
			r.skip(4 * ints)
			name := ""
			for i := range texts {
				if raw := r.mem4(); i == 0 {
					name = decodeText(raw, isUTF8)
				}
			}
			names = append(names, name)
		})
		types = append(types, names)
	})
	return types, r.err
}

func hasCJK(s string) bool {
	return strings.ContainsFunc(s, func(c rune) bool {
		return c >= 0x3000 && c <= 0x9FFF || c >= 0xFF00 && c <= 0xFFEF
	})
}

func isPath(s string) bool { return strings.ContainsAny(s, `/\`) }

// ParseFixed combina DataBase.dat e DataBase.project (opcional) nos nomes do
// banco fixo, onde ficam itens, armas e armaduras. Em jogos traduzidos o .dat
// traz o nome traduzido e o .project mantém o rótulo japonês do editor; nesse
// caso vale o do .dat.
func ParseFixed(dat, project []byte) ([]Type, error) {
	names, err := parseDatNames(dat)
	if err != nil {
		return nil, err
	}
	var schema []Type
	if len(project) > 0 {
		if schema, err = ParseProject(project); err != nil {
			return nil, err
		}
	}
	out := make([]Type, len(names))
	for i, rows := range names {
		var p Type
		if i < len(schema) {
			p = schema[i]
		}
		translated := false
		for _, r := range rows {
			translated = translated || strings.TrimSpace(r) != "" && !hasCJK(r) && !isPath(r)
		}
		translated = translated && strings.ContainsFunc(strings.Join(p.Rows, ""), func(c rune) bool { return hasCJK(string(c)) })

		out[i] = Type{Name: p.Name, Fields: p.Fields}
		for j, datName := range rows {
			name := p.RowName(j)
			if datName != "" && !isPath(datName) && (name == "" || hasCJK(name) && !hasCJK(datName)) {
				name = datName
			} else {
				if name == "" {
					name = datName
				}
				if translated && hasCJK(name) {
					name = ""
				}
			}
			out[i].Rows = append(out[i].Rows, name)
		}
	}
	return out, nil
}

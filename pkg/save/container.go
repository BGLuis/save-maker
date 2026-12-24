package save

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/lzstring"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// layer é uma compressão ou codificação que pode embrulhar um save.
type layer struct {
	name string
	// text marca as codificações em texto. Espaços em volta delas são ignorados,
	// e o nome delas vem depois de "none" quando são a primeira camada.
	text bool
	// open devolve no máximo limit bytes, ou nada se data não estiver nesta
	// camada. O lzstring tem limite próprio.
	open func(data []byte, limit int) []byte
	wrap func(data []byte) []byte
}

// layers está na ordem de tentativa. As camadas sem assinatura ficam no fim: o
// raw-zlib, que aceita quase qualquer coisa, e depois dele o lzma, o brotli e o lzf,
// para que um save que já abria não mude de formato.
var layers = []layer{
	{"lzstring", true, func(data []byte, _ int) []byte {
		out, _ := lzstring.DecompressFromBase64(data)
		return out
	}, lzstring.CompressToBase64},
	{"base64", true, func(data []byte, _ int) []byte {
		out, err := base64.StdEncoding.DecodeString(string(data))
		if err != nil {
			return nil
		}
		return out
	}, func(data []byte) []byte { return base64.StdEncoding.AppendEncode(nil, data) }},
	{"base64url", true, unbase64URL, toBase64URL},
	{"base64url-nopad", true, unbase64URLNoPad, toBase64URLNoPad},
	{"gzip", false, func(data []byte, limit int) []byte {
		r, err := gzip.NewReader(bytes.NewReader(data))
		return inflate(r, err, limit)
	}, func(data []byte) []byte {
		var buf bytes.Buffer
		return deflate(&buf, gzip.NewWriter(&buf), data)
	}},
	{"zstd", false, unzstd, toZstd},
	{"lz4", false, unlz4, toLZ4},
	{"bzip2", false, unbzip2, toBzip2},
	{"xz", false, unxz, toXZ},
	{"zlib", false, unzlib, toZlib},
	{"zlib-utf8", false, func(data []byte, limit int) []byte { return unzlib(latin1(data), limit) },
		func(data []byte) []byte { return toLatin1UTF8(toZlib(data)) }},
	{"raw-zlib-utf8", false, func(data []byte, limit int) []byte { return unflate(latin1(data), limit) },
		func(data []byte) []byte { return toLatin1UTF8(toFlate(data)) }},
	{"raw-zlib", false, unflate, toFlate},
	{"lzma", false, unlzma, toLZMA},
	{"brotli", false, unbrotli, toBrotli},
	{"lzf", false, unlzf, toLZF},
}

func layerNamed(name string) *layer {
	for i := range layers {
		if layers[i].name == name {
			return &layers[i]
		}
	}
	return nil
}

// container descreve as camadas que embrulham o save, de fora para dentro. Os
// nomes são os que a versão Python grava nos JSON exportados.
type container struct {
	outer string // none ou a primeira camada
	inner []string
	pads  []pad // o que havia em volta de cada camada no arquivo aberto, de fora para dentro
	pack  *pack // ZIP ou TAR que guarda o arquivo com essas camadas
}

// pad são os espaços de uma camada em texto, que precisam voltar ao arquivo: os que
// ficam em volta e a quebra de linha eol a cada width caracteres, se houver.
type pad struct {
	head, tail string
	width      int
	eol        string
	packed     string // o LZF como estava, para um save sem edição sair igual
}

func (c container) String() string {
	return strings.Join(append([]string{c.outer}, c.inner...), "+")
}

func (c container) bare() bool { return c.outer == "none" && len(c.inner) == 0 }

// describe acrescenta o pacote e as camadas ao nome de um formato.
func (c container) describe(format string) string {
	if !c.bare() {
		format = c.String() + " + " + format
	}
	if c.pack != nil {
		format = c.pack.String() + " + " + format
	}
	return format
}

// describeJSON omite o nome do formato fora de um pacote: as camadas bastam.
func (c container) describeJSON() string {
	if c.pack != nil {
		return c.describe("JSON")
	}
	return c.String()
}

func (c container) add(l *layer, p pad) container {
	c.pads = append(slices.Clip(c.pads), p)
	if c.bare() && !l.text {
		c.outer = l.name
	} else {
		c.inner = append(slices.Clip(c.inner), l.name)
	}
	return c
}

func parseContainer(s string) (container, error) {
	c, depth := container{outer: "none"}, 0
	for i, name := range strings.Split(s, "+") {
		if name == "" || i == 0 && name == "none" {
			continue
		}
		l := layerNamed(name)
		if l == nil {
			return container{}, fmt.Errorf("compressão desconhecida: %q", s)
		}
		if depth++; depth > maxLayers {
			return container{}, fmt.Errorf("%q tem mais de %d camadas de compressão", s, maxLayers)
		}
		c = c.add(l, pad{})
	}
	return c, nil
}

const (
	maxLayers   = 4
	maxInflated = 1 << 30
	// maxLayer limita cada camada aberta, porque um byte do save vira dezenas na
	// memória e um arquivo minúsculo pode se expandir até maxInflated.
	maxLayer = 64 << 20
)

func inflate(r io.Reader, err error, limit int) []byte {
	if err != nil {
		return nil
	}
	// Alguns jogos deixam lixo após o fluxo ou o cortam no fim: vale o que foi
	// lido, e o parser do formato decide se está inteiro.
	out, _ := io.ReadAll(io.LimitReader(r, int64(limit)))
	return out
}

func unzlib(data []byte, limit int) []byte {
	r, err := zlib.NewReader(bytes.NewReader(data))
	return inflate(r, err, limit)
}

func unflate(data []byte, limit int) []byte {
	return inflate(flate.NewReader(bytes.NewReader(data)), nil, limit)
}

func deflate(buf *bytes.Buffer, w io.WriteCloser, data []byte) []byte {
	w.Write(data)
	w.Close()
	return buf.Bytes()
}

func toZlib(data []byte) []byte {
	var buf bytes.Buffer
	return deflate(&buf, zlib.NewWriter(&buf), data)
}

func toFlate(data []byte) []byte {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.DefaultCompression)
	return deflate(&buf, w, data)
}

// latin1 desfaz a codificação do MZ, que grava cada byte comprimido como um
// caractere Unicode.
func latin1(data []byte) []byte {
	if !utf8.Valid(data) {
		return nil
	}
	out := make([]byte, 0, len(data))
	for _, r := range string(data) {
		if r > 0xFF {
			return nil
		}
		out = append(out, byte(r))
	}
	return out
}

func toLatin1UTF8(data []byte) []byte {
	out := make([]byte, 0, len(data)*3/2)
	for _, b := range data {
		out = utf8.AppendRune(out, rune(b))
	}
	return out
}

var (
	errNotJSON  = fmt.Errorf("o conteúdo não é um save em JSON, nem comprimido em até %d camadas", maxLayers)
	errTooLarge = errors.New("o conteúdo descomprimido é grande demais para um save")
)

// unwrap entrega a try os dados e o que houver dentro deles, camada por camada,
// até ele reconhecer um formato. limit vale para a soma de tudo que for aberto,
// inclusive nas tentativas que não deram em nada.
func unwrap(data []byte, limit int, try func(data []byte, box container) bool) error {
	var walk func(data []byte, box container, depth int) error
	walk = func(data []byte, box container, depth int) error {
		if try(data, box) {
			return nil
		}
		if depth == maxLayers {
			return errNotJSON
		}
		text, spaces := trimSpace(data)
		for i := range layers {
			l, in, around := &layers[i], data, pad{}
			if l.text {
				in, around = text, spaces
			}
			out := l.open(in, min(limit, maxLayer)+1)
			if len(out) == 0 {
				continue
			}
			if limit -= len(out); limit < 0 || len(out) > maxLayer {
				return errTooLarge
			}
			if l.text {
				around.width, around.eol = lineBreaks(text)
			}
			if l.name == "lzf" {
				around.packed = string(in)
			}
			if err := walk(out, box.add(l, around), depth+1); err != errNotJSON {
				return err
			}
		}
		return errNotJSON
	}
	return walk(data, container{outer: "none"}, 0)
}

func trimSpace(data []byte) ([]byte, pad) {
	left := bytes.TrimLeftFunc(data, unicode.IsSpace)
	text := bytes.TrimRightFunc(left, unicode.IsSpace)
	return text, pad{head: string(data[:len(data)-len(left)]), tail: string(left[len(text):])}
}

// lineBreaks diz a cada quantos caracteres o texto quebra de linha, e com o quê. As
// quebras irregulares ficam de fora: repetidas no texto editado, as de um arquivo
// hostil esgotariam a memória.
func lineBreaks(text []byte) (width int, eol string) {
	width = bytes.IndexAny(text, "\r\n")
	if width < 0 {
		return 0, ""
	}
	for _, eol := range []string{"\r\n", "\n", "\r"} {
		if bytes.HasPrefix(text[width:], []byte(eol)) {
			if bytes.Equal(breakLines(bytes.ReplaceAll(text, []byte(eol), nil), width, eol), text) {
				return width, eol
			}
			break
		}
	}
	return 0, ""
}

func breakLines(text []byte, width int, eol string) []byte {
	out := make([]byte, 0, len(text)+len(text)/width*len(eol))
	for line := range slices.Chunk(text, width) {
		if len(out) > 0 {
			out = append(out, eol...)
		}
		out = append(out, line...)
	}
	return out
}

func decodeJSON(data []byte) (v any, box container, err error) {
	err = unwrap(data, maxInflated, func(data []byte, at container) (ok bool) {
		box = at
		v, err = parseJSON(data)
		return err == nil
	})
	return v, box, err
}

// parseJSON ignora os bytes nulos que o buffer_save do GameMaker deixa no fim.
func parseJSON(data []byte) (any, error) {
	v, err := ojson.Parse(bytes.TrimSpace(bytes.TrimRight(data, "\x00")))
	if err == nil && !isContainerNode(v) {
		err = errNotJSON
	}
	return v, err
}

func isContainerNode(v any) bool {
	switch v.(type) {
	case *ojson.Object, *ojson.Array:
		return true
	}
	return false
}

func (c container) encode(root any) []byte {
	return c.wrap(ojson.Marshal(root))
}

func (c container) wrap(data []byte) []byte {
	names := c.inner
	if c.outer != "none" {
		names = slices.Concat([]string{c.outer}, c.inner)
	}
	for i, name := range slices.Backward(names) {
		plain := data
		data = layerNamed(name).wrap(plain)
		if i < len(c.pads) && c.pads[i] != (pad{}) {
			p := c.pads[i]
			if p.packed != "" && bytes.Equal(unlzf([]byte(p.packed), len(plain)+1), plain) {
				data = []byte(p.packed)
			}
			if p.width > 0 {
				data = breakLines(data, p.width, p.eol)
			}
			data = slices.Concat([]byte(p.head), data, []byte(p.tail))
		}
	}
	if c.pack != nil {
		return c.pack.replace(data)
	}
	return data
}

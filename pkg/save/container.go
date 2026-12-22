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
	"strings"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/lzstring"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// container descreve como o JSON está embrulhado no arquivo. Os nomes de outer
// são os que a versão Python grava nos JSON exportados.
type container struct {
	outer  string // none, gzip, zlib, raw-zlib, zlib-utf8, raw-zlib-utf8
	inner  string // "", lzstring ou base64
	indent bool
}

func (c container) String() string {
	if c.inner != "" {
		return c.outer + "+" + c.inner
	}
	return c.outer
}

func parseContainer(s string) (container, error) {
	outer, inner, _ := strings.Cut(s, "+")
	if outer == "" || outer == "lzstring" || outer == "base64" {
		outer, inner = "none", outer
	}
	switch outer {
	case "none", "gzip", "zlib", "raw-zlib", "zlib-utf8", "raw-zlib-utf8":
	default:
		return container{}, fmt.Errorf("compressão desconhecida: %q", s)
	}
	if inner != "" && inner != "lzstring" && inner != "base64" {
		return container{}, fmt.Errorf("codificação desconhecida: %q", s)
	}
	return container{outer: outer, inner: inner}, nil
}

const maxInflated = 1 << 30

func inflate(r io.Reader, err error) []byte {
	if err != nil {
		return nil
	}
	// Alguns jogos deixam lixo após o fluxo ou o cortam no fim: vale o que foi
	// lido, e o parser de JSON decide se está inteiro.
	out, _ := io.ReadAll(io.LimitReader(r, maxInflated))
	return out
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

var errNotJSON = errors.New("o conteúdo não é um save em JSON, nem comprimido")

// decodeJSON descobre o contêiner por tentativa: só vale o que resulta em JSON.
func decodeJSON(data []byte) (any, container, error) {
	outers := []struct {
		name   string
		unwrap func() []byte
	}{
		{"none", func() []byte { return data }},
		{"gzip", func() []byte {
			r, err := gzip.NewReader(bytes.NewReader(data))
			return inflate(r, err)
		}},
		{"zlib", func() []byte { return unzlib(data) }},
		{"zlib-utf8", func() []byte { return unzlib(latin1(data)) }},
		{"raw-zlib-utf8", func() []byte { return inflate(flate.NewReader(bytes.NewReader(latin1(data))), nil) }},
		{"raw-zlib", func() []byte { return inflate(flate.NewReader(bytes.NewReader(data)), nil) }},
	}
	for _, o := range outers {
		text := bytes.TrimSpace(o.unwrap())
		if len(text) == 0 {
			continue
		}
		c := container{outer: o.name}
		if v, err := ojson.Parse(text); err == nil && isContainerNode(v) {
			c.indent = bytes.HasPrefix(text, []byte("{\n")) || bytes.HasPrefix(text, []byte("{\r\n"))
			return v, c, nil
		}
		if plain, err := lzstring.DecompressFromBase64(text); err == nil {
			if v, err := ojson.Parse(plain); err == nil && isContainerNode(v) {
				c.inner = "lzstring"
				return v, c, nil
			}
		}
		if plain, err := base64.StdEncoding.DecodeString(string(text)); err == nil {
			if v, err := ojson.Parse(plain); err == nil && isContainerNode(v) {
				c.inner = "base64"
				return v, c, nil
			}
		}
	}
	return nil, container{}, errNotJSON
}

func isContainerNode(v any) bool {
	switch v.(type) {
	case *ojson.Object, *ojson.Array:
		return true
	}
	return false
}

func unzlib(data []byte) []byte {
	r, err := zlib.NewReader(bytes.NewReader(data))
	return inflate(r, err)
}

func (c container) encode(root any) []byte {
	var out []byte
	if c.indent {
		out = ojson.MarshalIndent(root)
	} else {
		out = ojson.Marshal(root)
	}
	switch c.inner {
	case "lzstring":
		out = lzstring.CompressToBase64(out)
	case "base64":
		out = []byte(base64.StdEncoding.EncodeToString(out))
	}

	var buf bytes.Buffer
	var w io.WriteCloser
	switch c.outer {
	case "gzip":
		w = gzip.NewWriter(&buf)
	case "zlib", "zlib-utf8":
		w = zlib.NewWriter(&buf)
	case "raw-zlib", "raw-zlib-utf8":
		w, _ = flate.NewWriter(&buf, flate.DefaultCompression)
	default:
		return out
	}
	w.Write(out)
	w.Close()
	if strings.HasSuffix(c.outer, "-utf8") {
		return toLatin1UTF8(buf.Bytes())
	}
	return buf.Bytes()
}

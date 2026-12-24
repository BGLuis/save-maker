package save

import (
	"bytes"
	"encoding/base64"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// newLayers são as camadas que vieram depois das do MV e do MZ.
var newLayers = []string{"base64url", "base64url-nopad", "zstd", "lz4", "bzip2", "xz", "lzma", "brotli"}

// Amostras geradas a partir de testdata/container.json, um save inventado, com
// zstd -19, lz4, brotli -q 11, bzip2, xz, lzma e basenc --base64url (a "nopad" sem
// os "=" do fim).
func TestContainerFixtures(t *testing.T) {
	plain, err := os.ReadFile("testdata/container.json")
	if err != nil {
		t.Fatal(err)
	}
	for ext, name := range map[string]string{
		"zst": "zstd", "lz4": "lz4", "br": "brotli", "bz2": "bzip2", "xz": "xz", "lzma": "lzma",
		"b64url": "none+base64url", "b64url-nopad": "none+base64url-nopad",
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/container.json." + ext)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "save.dat")
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			f := mustOpen(t, path)
			if f.Doc.Container() != name || gold(t, f) != 7 {
				t.Fatalf("aberto com ouro %d em %q", gold(t, f), f.Doc.Container())
			}
			if inside, err := f.Doc.snapshot(); err != nil || !bytes.Equal(inside, plain) {
				t.Errorf("o conteúdo mudou ao abrir (%v)", err)
			}
			mustEdit(t, f, func(d Document) error { return d.SetGold(54321) })
			f = saveAndReopen(t, f)
			if f.Doc.Container() != name || gold(t, f) != 54321 {
				t.Errorf("reaberto com ouro %d em %q", gold(t, f), f.Doc.Container())
			}
		})
	}
}

// O que sobra depois do fluxo se perderia ao gravar, e um fluxo cortado ou
// alterado pode esconder um save danificado.
func TestDamagedStreamsAreRefused(t *testing.T) {
	plain := []byte(`{"party":{"_gold":7},"n":"???"}`)
	for _, name := range newLayers {
		l := layerNamed(name)
		whole := l.wrap(plain)
		if out := l.open(whole, 1000); !bytes.Equal(out, plain) {
			t.Fatalf("%s: %q", name, out)
		}
		for n := 1; n <= 5; n++ {
			if out := l.open(append(slices.Clone(whole), "\x00\x01\x02\x03\x04"[:n]...), 1000); out != nil {
				t.Errorf("%s aceitou %d bytes a mais", name, n)
			}
		}
		if l.text {
			continue // um texto cortado continua sendo base64
		}
		for n := range len(whole) {
			if out := l.open(whole[:n], 1000); len(out) > 0 {
				t.Errorf("%s aceitou o fluxo cortado em %d de %d bytes", name, n, len(whole))
			}
		}
	}
}

func TestNewLayersRespectTheLimit(t *testing.T) {
	for _, name := range newLayers {
		l := layerNamed(name)
		if l.text {
			continue // só encolhe
		}
		if out := l.open(l.wrap(bytes.Repeat([]byte("a"), 1<<20)), 1000); len(out) > 1000 {
			t.Errorf("%s devolveu %d bytes", name, len(out))
		}
	}
	bomb := []byte(`{"a":"` + strings.Repeat("a", maxLayer) + `"}`)
	for name, want := range map[string]error{"zstd": errTooLarge, "brotli": errNotJSON} {
		if _, err := Decode("a.json", wrapIn(t, name, bomb), &gamedb.DB{}); err != want {
			t.Errorf("bomba em %s: %v", name, err)
		}
	}
}

// Um arquivo de poucos bytes não pode exigir uma janela maior que maxLayer.
func TestDeclaredWindowIsCapped(t *testing.T) {
	plain := []byte(`{"party":{"_gold":7}}`)
	lzmaDict := toLZMA(plain)
	copy(lzmaDict[1:], "\x00\x00\x00\x08") // 128 MiB
	if out := unlzma(lzmaDict, 1000); out != nil {
		t.Error("lzma aceitou um dicionário de 128 MiB")
	}
	// Quadro com janela de 128 MiB e um bloco cru com "{}".
	frame := func(window string) []byte { return []byte("\x28\xb5\x2f\xfd\x00" + window + "\x11\x00\x00{}") }
	if out := unzstd(frame("\x88"), 1000); out != nil {
		t.Error("zstd aceitou uma janela de 128 MiB")
	}
	if out := unzstd(frame("\x80"), 1000); string(out) != "{}" {
		t.Errorf("zstd com janela de 64 MiB: %q", out)
	}
}

func TestBase64URLOnlyTakesWhatBase64Refuses(t *testing.T) {
	for text, want := range map[string]string{
		`{"party":{"_gold":7}}`:            "none+base64",
		`{"party":{"_gold":7},"n":"???"}`:  "none+base64url",
		`{"party":{"_gold":7},"n":" ???"}`: "none+base64url",
	} {
		_, box, err := decodeJSON(toBase64URL([]byte(text)))
		if err != nil || box.String() != want {
			t.Errorf("%s: %q (%v), esperava %q", text, box, err, want)
		}
	}
	// O Go ignoraria a quebra de linha, e o arquivo voltaria sem ela.
	broken := toBase64URL([]byte(`{"party":{"_gold":7},"n":"???"}`))
	broken = slices.Insert(broken, 8, '\n')
	if out := unbase64URL(broken, 1000); out != nil {
		t.Errorf("aceitou uma quebra de linha: %q", out)
	}
}

type opened struct{ engine, container string }

func decodeWith(table []layer, name string, data []byte) (opened, bool) {
	all := layers
	defer func() { layers = all }()
	layers = table
	doc, err := Decode(name, data, &gamedb.DB{})
	if err != nil {
		return opened{}, false
	}
	return opened{doc.Engine(), doc.Container()}, true
}

func oldLayers() []layer {
	return slices.DeleteFunc(slices.Clone(layers), func(l layer) bool { return slices.Contains(newLayers, l.name) || l.name == "lzf" })
}

// notNew são dados que já abriam, ou que não são save nenhum.
func notNew(t testing.TB) map[string][]byte {
	out := map[string][]byte{}
	for _, pattern := range []string{fixtures + "*.*", "testdata/*.lsd", "testdata/container.json", "../wolf/testdata/*", "../../go.*", "*.go"} {
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("%s: %v", pattern, err)
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			out[path] = data
		}
	}
	return out
}

// Brotli, lzma e base64url não têm assinatura: com eles na lista, nenhum arquivo
// que já abria pode mudar de formato, nem lixo passar a abrir.
func TestNewLayersDoNotStealOtherFiles(t *testing.T) {
	old := oldLayers()
	check := func(what, name string, data []byte) {
		before, wasOpen := decodeWith(old, name, data)
		after, isOpen := decodeWith(layers, name, data)
		if wasOpen != isOpen || before != after {
			t.Errorf("%s como %s: antes %v %v, agora %v %v\n%q", what, name, wasOpen, before, isOpen, after, data[:min(len(data), 80)])
		}
	}
	for path, data := range notNew(t) {
		for _, name := range []string{filepath.Base(path), "a.sav", "a.dat", "a.rvdata2"} {
			check(path, name, data)
		}
		for _, l := range old {
			if l.name != "lzstring" {
				check(path+" em "+l.name, "a.dat", l.wrap(data))
			}
		}
	}

	rng := rand.New(rand.NewPCG(25, 1))
	words := strings.Fields("save game slot 01 player_name ouro level-2 = : , [main] true 100 não ação Ana.\n")
	for range 1000 {
		random := make([]byte, 1+rng.IntN(200))
		for i := range random {
			random[i] = byte(rng.Uint32())
		}
		var text strings.Builder
		for range 1 + rng.IntN(30) {
			text.WriteString(words[rng.IntN(len(words))] + " \n"[rng.IntN(2):][:1])
		}
		check("bytes aleatórios", "a.dat", random)
		check("texto", "a.txt", []byte(text.String()))
		check("base64", "a.txt", base64.StdEncoding.AppendEncode(nil, random))
		check("base64 sem preenchimento", "a.txt", base64.RawStdEncoding.AppendEncode(nil, random))
		check("base64 de texto", "a.sav", base64.StdEncoding.AppendEncode(nil, []byte(text.String())))
		check("cabeçalho lzma", "a.dat", append([]byte("\x5d\x00\x00\x80\x00\xff\xff\xff\xff\xff\xff\xff\xff\x00"), random...))
	}
}

func FuzzLayersKeepWhatAlreadyOpened(f *testing.F) {
	for _, data := range notNew(f) {
		if len(data) < 20000 {
			f.Add(data)
			f.Add(toFlate(data))
		}
	}
	for _, name := range newLayers {
		f.Add(layerNamed(name).wrap([]byte(`{"party":{"_gold":7,"n":"???"}}`)))
	}
	old := oldLayers()
	f.Fuzz(func(t *testing.T, data []byte) {
		before, wasOpen := decodeWith(old, "a.dat", data)
		after, isOpen := decodeWith(layers, "a.dat", data)
		if wasOpen && (!isOpen || before != after) {
			t.Errorf("antes %v, agora %v %v", before, isOpen, after)
		}
	})
}

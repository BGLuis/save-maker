package save

import (
	"bytes"
	"encoding/binary"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/wolf"
)

// palFile monta um save do Palworld com os dados já comprimidos.
func palFile(mark string, kind byte, size, packed int, body []byte) []byte {
	out := binary.LittleEndian.AppendUint32(nil, uint32(size))
	out = binary.LittleEndian.AppendUint32(out, uint32(packed))
	return slices.Concat(out, []byte(mark), []byte{kind}, body)
}

func plz(kind byte, gvas []byte) []byte {
	body := toZlib(gvas)
	packed := len(body)
	if kind == '2' {
		body = toZlib(body)
	}
	return palFile("PlZ", kind, len(gvas), packed, body)
}

func plm(size int, stream []byte) []byte { return palFile("PlM", '1', size, len(stream), stream) }

// storedPLM guarda o GVAS em blocos sem compressão.
func storedPLM(gvas []byte) []byte {
	var stream []byte
	for part := range slices.Chunk(gvas, 256<<10) {
		stream = append(append(stream, 0xCC, 6), part...)
	}
	return plm(len(gvas), stream)
}

// playerPLM é o save de um jogador do Palworld, sem nomes nem ids reais, que o
// kraken-decode distribui sob a licença MIT (ver pkg/oodle).
func playerPLM(t testing.TB) []byte {
	raw := readSample(t, "../oodle/testdata/player.huffman.kdv")
	return plm(int(binary.LittleEndian.Uint32(raw)), raw[4:])
}

func gvasOf(t testing.TB, d Document) []byte {
	raw, err := d.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func openPal(t *testing.T, data []byte) *File {
	t.Helper()
	return openBytes(t, "Level.sav", data)
}

func TestPalworldUntouchedIsIdentical(t *testing.T) {
	sample := readSample(t, ue5Sample)
	// O zlib chega perto do limite: um LocalData.sav real encolhe mais de 400 vezes.
	sparse := append(slices.Clone(sample), make([]byte, 16<<20)...)
	for name, c := range map[string]struct {
		data, gvas []byte
		container  string
	}{
		"quase só zeros":        {plz('1', sparse), sparse, "PlZ + GVAS"},
		"quase só zeros, duplo": {plz('2', sparse), sparse, "PlZ + GVAS"},
		"zlib":                  {plz('1', sample), sample, "PlZ + GVAS"},
		"zlib duplo":            {plz('2', sample), sample, "PlZ + GVAS"},
		"blocos crus":           {storedPLM(sample), sample, "PlM + GVAS"},
		"Oodle":                 {playerPLM(t), nil, "PlM + GVAS"},
	} {
		f := openPal(t, c.data)
		if f.Doc.Container() != c.container {
			t.Errorf("%s: %q", name, f.Doc.Container())
		}
		if out, err := f.Doc.Bytes(); err != nil || !bytes.Equal(out, c.data) {
			t.Errorf("%s: sem edição, o arquivo mudou (%v)", name, err)
		}
		if got := gvasOf(t, f.Doc); c.gvas != nil && !bytes.Equal(got, c.gvas) || len(got) != int(binary.LittleEndian.Uint32(c.data)) {
			t.Errorf("%s: o GVAS mudou", name)
		}
	}
}

func TestPalworldEditIsWrittenInZlib(t *testing.T) {
	player := gvasOf(t, openPal(t, playerPLM(t)).Doc)
	text := func(class string) []byte {
		s := "/Script/Pal." + class + "\x00"
		return append(binary.LittleEndian.AppendUint32(nil, uint32(len(s))), s...)
	}
	class := func(name string) []byte {
		if !bytes.Contains(player, text("PalWorldPlayerSaveGame")) {
			t.Fatal("o save de teste não tem a classe do jogador")
		}
		return bytes.Replace(player, text("PalWorldPlayerSaveGame"), text(name), 1)
	}
	for name, c := range map[string]struct {
		data []byte
		kind byte
	}{
		"zlib":                 {plz('1', player), '1'},
		"zlib duplo":           {plz('2', player), '2'},
		"Oodle":                {playerPLM(t), '1'},
		"Oodle, Level":         {storedPLM(class("PalWorldSaveGame")), '2'},
		"Oodle, LocalData":     {storedPLM(class("PalLocalWorldSaveGame")), '2'},
		"zlib simples, Level":  {plz('1', class("PalWorldSaveGame")), '1'},
		"Oodle, outro arquivo": {storedPLM(class("PalWorldOptionSaveGame")), '1'},
	} {
		f := openPal(t, c.data)
		before := gvasOf(t, f.Doc)
		mustSetNode(t, f, "16909060", "Version") // 0x01020304
		if f.Doc.Container() != "PlZ + GVAS" {
			t.Errorf("%s: editado, mostra %q", name, f.Doc.Container())
		}
		if err := f.Save(""); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		out := readSample(t, f.Path)
		h, err := palworldHeader(out)
		inner := out[12:]
		if c.kind == '2' {
			inner = unzlib(inner, 1<<20)
		}
		after := unzlib(inner, 1<<20)
		if err != nil || string(out[8:12]) != "PlZ"+string(c.kind) || int(h.packed) != len(inner) || int(h.gvas) != len(after) {
			t.Errorf("%s: cabeçalho %q %+v, %v", name, out[8:12], h, err)
		}
		at := bytes.Index(after, []byte{4, 3, 2, 1})
		if at < 0 || len(after) != len(before) || !bytes.Equal(slices.Concat(after[:at], before[at:at+4], after[at+4:]), before) {
			t.Errorf("%s: a edição mudou outros bytes do GVAS", name)
		}
		if ok, err := f.Undo(); !ok || err != nil {
			t.Fatal(err)
		}
		if out, _ := f.Doc.Bytes(); !bytes.Equal(out, c.data) {
			t.Errorf("%s: desfazer não devolveu o arquivo original", name)
		}
	}
}

func TestPalworldInsideOtherFiles(t *testing.T) {
	save := playerPLM(t)
	for name, c := range map[string]struct {
		data      []byte
		container string
	}{
		"Level.sav": {wrapIn(t, "gzip", save), "gzip + PlM + GVAS"},
		"a.zip":     {zipOf(t, archived{"Level.sav", string(save)}, archived{"leia.txt", "oi"}), `ZIP "Level.sav" + PlM + GVAS`},
	} {
		f := openBytes(t, name, c.data)
		if f.Doc.Container() != c.container {
			t.Errorf("%s: %q", name, f.Doc.Container())
		}
		mustSetNode(t, f, "7", "Version")
		if f = saveAndReopen(t, f); nodeAt(t, f, "Version").Value != "7" {
			t.Errorf("%s: a edição se perdeu", name)
		}
	}
}

func TestPalworldErrorsAreClear(t *testing.T) {
	sample := readSample(t, ue5Sample)
	one, two, oodle := plz('1', sample), plz('2', sample), playerPLM(t)
	change := func(data []byte, at int, b ...byte) []byte {
		data = slices.Clone(data)
		copy(data[at:], b)
		return data
	}
	size := func(data []byte, n int) []byte {
		return change(data, 0, binary.LittleEndian.AppendUint32(nil, uint32(n))...)
	}
	packed := func(data []byte, n int) []byte {
		return change(data, 4, binary.LittleEndian.AppendUint32(nil, uint32(n))...)
	}
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"tipo do PlZ":             {change(one, 11, '3'), "compressão desconhecida (PlZ, tipo 0x33)"},
		"tipo do PlM":             {change(oodle, 11, '2'), "compressão desconhecida (PlM, tipo 0x32)"},
		"PlZ cortado":             {one[:len(one)-9], "truncado"},
		"PlZ duplo cortado":       {two[:len(two)-9], "truncado"},
		"PlM cortado":             {oodle[:len(oodle)-9], "truncado"},
		"só o cabeçalho":          {two[:12], "truncado"},
		"bytes a mais":            {append(slices.Clip(two), 0), "corrompido"},
		"byte a mais contado":     {palFile("PlZ", '1', len(sample), len(one)-12+1, append(slices.Clip(one[12:]), 0)), "corrompido"},
		"comprimido menor":        {packed(one, 5), "truncado"},
		"zlib de dentro":          {packed(two, 5), "corrompido"},
		"GVAS menor":              {size(one, len(sample)-1), "corrompido"},
		"GVAS maior":              {size(one, len(sample)+1), "corrompido"},
		"GVAS menor, zlib duplo":  {size(two, len(sample)-1), "corrompido"},
		"GVAS maior, zlib duplo":  {size(two, len(sample)+1), "corrompido"},
		"GVAS maior, Oodle":       {size(oodle, 30000), "corrompidos"},
		"soma do zlib":            {change(one, len(one)-1, one[len(one)-1]^1), "corrompido"},
		"dados do Oodle":          {change(oodle, 12, 0), "corrompidos"},
		"acima do limite":         {size(two, maxPalworld+1), "512 MB"},
		"acima do limite, Oodle":  {size(oodle, 1<<32-1), "512 MB"},
		"sem GVAS":                {plz('1', []byte("um texto qualquer")), "não guarda um GVAS"},
		"outro fluxo da Oodle":    {change(oodle, 13, 6), "não é suportada: fluxo do tipo 6"},
		"tamanho falso no limite": {size(two, maxPalworld), "corrompido"},
		"dois tamanhos falsos":    {packed(size(two, maxPalworld), 100<<20), "corrompido"},
		"zlib de dentro enorme":   {packed(two, maxPalworld+1), "512 MB"},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := Decode("Level.sav", c.data, &gamedb.DB{})
		runtime.ReadMemStats(&after)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, esperava %q", name, err, c.want)
		}
		// O tamanho do cabeçalho não pode reservar memória sozinho.
		if used := after.TotalAlloc - before.TotalAlloc; used > 32<<20 {
			t.Errorf("%s: %d MB reservados para %d bytes", name, used>>20, len(c.data))
		}
	}
}

// O limite maior vale só para o Palworld, e não multiplicado pelos arquivos de um pacote.
func TestPalworldSizeLimit(t *testing.T) {
	const blocks = maxLayer/(256<<10) + 8
	first := slices.Concat(readSample(t, ue5Sample), make([]byte, 256<<10))[:256<<10]
	stream := append([]byte{0xCC, 6}, first...)
	stream = append(stream, bytes.Repeat([]byte{0x0C, 10, 7, 0xFF, 0xFF, 0}, blocks)...)
	size := (blocks + 1) * 256 << 10
	d, err := Decode("Level.sav", plm(size, stream), &gamedb.DB{})
	if err != nil || len(gvasOf(t, d)) != size {
		t.Errorf("GVAS maior que uma camada comum: %v", err)
	}

	bomb := plm(maxPalworld, make([]byte, maxPalworld/(256<<10)*6))
	files := []archived{{"a.sav", string(bomb)}, {"b.sav", string(bomb)}, {"c.sav", string(bomb)}}
	if _, err := Decode("a.zip", zipOf(t, files...), &gamedb.DB{}); !errors.Is(err, errTooLarge) {
		t.Errorf("três saves de 512 MB em um ZIP: %v", err)
	}
}

// Os dois primeiros bytes do cabeçalho são de um tamanho qualquer, e a marca pode
// aparecer por acaso em um texto.
func TestPalworldDetection(t *testing.T) {
	db := &gamedb.DB{}
	sample := readSample(t, ue5Sample)
	ruby := append(slices.Clip(sample), make([]byte, 0x10804-len(sample))...)
	d, err := Decode("Level.sav", plz('2', ruby), db)
	if err != nil || d.Container() != "PlZ + GVAS" {
		t.Errorf("tamanho com a assinatura do Ruby: %v", err)
	}
	for _, text := range []string{`{"aaaaaaPlZ1":1,"gold":5}`, `{"aaaaaaPlM1":1,"gold":5}`, `{"aaaaaaPlZ2x":1,"gold":5}`} {
		if d, err := Decode("a.sav", []byte(text), db); err != nil || d.Engine() != "JSON genérico" {
			t.Errorf("%s: %v", text, err)
		}
	}
	// "x " e "x^" também são o começo de um zlib. No INI, as quebras de linha ainda formam
	// tamanhos abaixo do limite.
	long := strings.Repeat("a", 200<<10)
	for _, c := range [][3]string{
		{"a.json", `{"nom":"PlZ2x 1","gold":5}`, "JSON genérico"},
		{"a.json", `{"nom":"PlZ2x 1","gold":5,"text":"` + long + `"}`, "JSON genérico"},
		{"a.ini", "[a]\nb=1\nPlZ2x =5\n", engineGenericINI},
		{"a.ini", "[a]\nb=1\nPlZ2x^bbbbbb=5\n", engineGenericINI},  // dá alguns bytes ao descomprimir
		{"a.ini", "[a]\nb=1\nPlZ2hCZ1!aaaa=5\n", engineGenericINI}, // dá o começo de outro zlib
		{"a.ini", "[a]\nb=1\nPlZ2x =5\nc=\"" + long + "\"\n", engineGenericINI},
	} {
		if d, err := Decode(c[0], []byte(c[1]), db); err != nil || d.Engine() != c[2] {
			t.Errorf("%.30q, %d bytes: %v", c[1], len(c[1]), err)
		}
	}
	for content, want := range map[string]bool{"\x78\x9c": true, "\x78\x00": false, "\x79\x18": false} {
		if isPalworld(palFile("PlZ", '2', 100, 100, toZlib([]byte(content)))) != want {
			t.Errorf("zlib duplo com %x dentro: esperava %v", content, want)
		}
	}
	for _, short := range []string{"PlZ", "12345678PlZ", "12345678PlM"} {
		if _, err := Decode("a.sav", []byte(short), db); !errors.Is(err, wolf.ErrNotSave) {
			t.Errorf("%q: %v", short, err)
		}
	}
	if _, err := Decode("a.sav", []byte("\x00\x10\x00\x00\x00\x08\x00\x00PlX1 outro formato"), db); !errors.Is(err, wolf.ErrNotSave) {
		t.Errorf("marca desconhecida: %v", err)
	}
}

func FuzzPalworld(f *testing.F) {
	sample := readSample(f, ue5Sample)
	for _, data := range [][]byte{plz('1', sample), plz('2', sample), storedPLM(sample), playerPLM(f)} {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if !isPalworld(data) || binary.LittleEndian.Uint32(data) > 16<<20 {
			return
		}
		budget := maxInflated
		d, err := openPalworld(data, container{outer: "none"}, &budget)
		if err != nil {
			return
		}
		if out, err := d.Bytes(); err != nil || !bytes.Equal(out, data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		if d.(Tree).SetNode([]string{"Gold"}, "77") != nil {
			return
		}
		out, _ := d.Bytes()
		again, err := Decode("a.sav", out, &gamedb.DB{})
		if err != nil || !bytes.Equal(gvasOf(t, again), gvasOf(t, d)) {
			t.Fatalf("o save regravado não reabre igual: %v", err)
		}
	})
}

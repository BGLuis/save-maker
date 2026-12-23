package save

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

const archivedSave = `{"party":{"_gold":7},"note":"ação"}`

type archived struct{ name, body string }

var stamp = time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)

func zipOf(t testing.TB, files ...archived) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	w.SetComment("comentário do pacote")
	for i, f := range files {
		h := &zip.FileHeader{Name: f.name, Comment: "sobre " + f.name, Modified: stamp, Method: zip.Deflate}
		if i%2 == 1 {
			h.Method = zip.Store
		}
		h.SetMode(0o640)
		fw, err := w.CreateHeader(h)
		if err == nil {
			_, err = io.WriteString(fw, f.body)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tarOf(t testing.TB, files ...archived) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, f := range files {
		err := w.WriteHeader(&tar.Header{
			Name: f.name, Size: int64(len(f.body)), Mode: 0o640, Uid: 1000, Uname: "ana", ModTime: stamp,
			Format: tar.FormatPAX, PAXRecords: map[string]string{"SCHILY.xattr.user.tag": f.name},
		})
		if err == nil {
			_, err = io.WriteString(w, f.body)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// zipListing descreve cada arquivo do ZIP, menos os tamanhos e a soma do que foi
// editado.
func zipListing(t *testing.T, data []byte, edited string) (out []string) {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.File {
		h := f.FileHeader
		raw, err := f.OpenRaw()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(raw)
		if f.Name == edited {
			body = nil
			h.CRC32, h.CompressedSize, h.CompressedSize64, h.UncompressedSize, h.UncompressedSize64 = 0, 0, 0, 0, 0
		}
		out = append(out, fmt.Sprintf("%+v %x", h, body))
	}
	return append(out, r.Comment)
}

func tarListing(t *testing.T, data []byte, edited string) (out []string) {
	t.Helper()
	r := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := r.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == edited {
			body, h.Size = nil, 0
		}
		out = append(out, fmt.Sprintf("%+v %x", *h, body))
	}
}

func openBytes(t *testing.T, name string, data []byte) *File {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return mustOpen(t, path)
}

// O pacote pode ter arquivos de que o jogo precisa: só o save pode mudar.
func TestArchiveEditKeepsTheOtherFiles(t *testing.T) {
	files := []archived{
		{"leia-me.txt", strings.Repeat("não é um save. ", 50)},
		{"saves/jogo.json", archivedSave},
		{"img/capa.png", "\x89PNG\r\n\x1a\n\x00\x01\x02"},
	}
	for _, c := range []struct {
		name, container string
		data            []byte
		list            func(*testing.T, []byte, string) []string
	}{
		{"a.zip", `ZIP "saves/jogo.json" + JSON`, zipOf(t, files...), zipListing},
		{"a.tar", `TAR "saves/jogo.json" + JSON`, tarOf(t, files...), tarListing},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := openBytes(t, c.name, c.data)
			if f.Doc.Container() != c.container || f.Doc.Engine() != "RPG Maker MV/MZ" {
				t.Errorf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
			}
			if out, err := f.Doc.Bytes(); err != nil || !bytes.Equal(out, c.data) {
				t.Errorf("sem edição, o pacote mudou (%v)", err)
			}
			// Tamanhos diferentes mudam a posição dos arquivos seguintes.
			for _, value := range []string{strings.Repeat("maior ", 200), "x"} {
				mustEdit(t, f, func(d Document) error { return d.(Tree).SetNode([]string{"note"}, value) })
				f = saveAndReopen(t, f)
				if n := nodeAt(t, f, "note"); n.Value != value {
					t.Errorf("reaberto com %q", n.Value)
				}
				out, err := os.ReadFile(f.Path)
				if err != nil {
					t.Fatal(err)
				}
				want, got := c.list(t, c.data, "saves/jogo.json"), c.list(t, out, "saves/jogo.json")
				if !reflect.DeepEqual(got, want) {
					t.Errorf("os outros arquivos mudaram:\n%q\n%q", got, want)
				}
			}
		})
	}
}

func TestArchiveUndoRedo(t *testing.T) {
	f := openBytes(t, "a.zip", zipOf(t, archived{"a.json", archivedSave}))
	mustEdit(t, f, func(d Document) error { return d.SetGold(50) })
	if ok, err := f.Undo(); !ok || err != nil || gold(t, f) != 7 || f.Dirty() {
		t.Errorf("desfazer: ouro %d (%v)", gold(t, f), err)
	}
	if ok, err := f.Redo(); !ok || err != nil || gold(t, f) != 50 {
		t.Errorf("refazer: ouro %d (%v)", gold(t, f), err)
	}
}

// O save decide o motor pelo próprio nome, e não pelo nome do pacote.
func TestArchiveHoldsAnyFormat(t *testing.T) {
	read := func(src string) string {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	other := archived{"leia-me.txt", "oi"}
	for _, c := range []struct {
		name, engine, container string
		data                    []byte
	}{
		{"a.zip", "RPG Maker MV", `ZIP "file1.rpgsave" + none+lzstring + JSON`,
			zipOf(t, archived{"config.rpgsave", `{"alwaysDash":true}`}, archived{"file1.rpgsave", strings.TrimSpace(read(fixtures + "file2.rpgsave"))})},
		{"a.tar", "RPG Maker VX Ace", `TAR "Save01.rvdata2" + Ruby Marshal 4.8`,
			tarOf(t, other, archived{"Save01.rvdata2", read(fixtures + "sample.rvdata2")})},
		{"a.zip", "RPG Maker 2000/2003", `ZIP "Save01.lsd" + LCF`, zipOf(t, other, archived{"Save01.lsd", read("testdata/Save01.lsd")})},
		{"a.zip", engineES3, `ZIP "SaveFile.es3" + JSON`, zipOf(t, other, archived{"SaveFile.es3", read("testdata/easysave.es3")})},
		{"a.zip", "Unity/.NET (BinaryFormatter)", `ZIP "save.bin" + NRBF`, zipOf(t, other, archived{"save.bin", read(nrbfSample)})},
		{"a.tar", "Godot", `TAR "config.cfg" + ConfigFile`, tarOf(t, other, archived{"config.cfg", read(godotData + "config.cfg")})},
		{"a.zip", "Unreal Engine 5.4", `ZIP "SaveSlot.sav" + GVAS`, zipOf(t, other, archived{"SaveSlot.sav", read("testdata/gvas/ue5.sav")})},
		{"a.zip", "Wolf RPG Editor", `ZIP "a.sav" + XOR`, zipOf(t, archived{"a.sav", read("../wolf/testdata/v60.sav")}, other)},
		{"a.tar.gz", "RPG Maker MV/MZ", `gzip + TAR "a.dat" + zlib + JSON`,
			wrapIn(t, "gzip", tarOf(t, other, archived{"a.dat", string(wrapIn(t, "zlib", []byte(archivedSave)))}))},
	} {
		t.Run(c.engine, func(t *testing.T) {
			f := openBytes(t, c.name, c.data)
			if f.Doc.Engine() != c.engine || f.Doc.Container() != c.container {
				t.Fatalf("aberto como %q em %q", f.Doc.Engine(), f.Doc.Container())
			}
			if out, err := f.Doc.Bytes(); err != nil || !bytes.Equal(out, c.data) {
				t.Errorf("sem edição, o pacote mudou (%v)", err)
			}
			if _, ok := f.Doc.Gold(); !ok {
				return // o Wolf RPG não localiza o ouro sem os nomes do jogo
			}
			mustEdit(t, f, func(d Document) error { return d.SetGold(54321) })
			f = saveAndReopen(t, f)
			if gold(t, f) != 54321 || f.Doc.Container() != c.container {
				t.Errorf("reaberto com ouro %d em %q", gold(t, f), f.Doc.Container())
			}
		})
	}
}

func TestArchiveIgnoresSettingsNextToTheSave(t *testing.T) {
	settings := archived{"settings.ini", "[video]\nwidth=1920\n"}
	f := openBytes(t, "a.zip", zipOf(t, settings, archived{"save.json", archivedSave}, archived{"input.ini", "[k]\na=\"b\"\n"}))
	if !strings.Contains(f.Doc.Container(), "save.json") {
		t.Errorf("aberto como %q", f.Doc.Container())
	}
	if f = openBytes(t, "a.zip", zipOf(t, settings)); f.Doc.Engine() != engineGenericINI {
		t.Errorf("sozinho, o INI deveria abrir: %q", f.Doc.Engine())
	}
	if _, err := Decode("a.zip", zipOf(t, settings, archived{"b.ini", settings.body}), &gamedb.DB{}); err == nil || !strings.Contains(err.Error(), "b.ini") {
		t.Errorf("dois INI: %v", err)
	}
}

func rawZip(t *testing.T, h zip.FileHeader, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	h.CompressedSize64 = uint64(len(body))
	fw, err := w.CreateRaw(&h)
	if err == nil {
		_, err = io.WriteString(fw, body)
	}
	if err = errors.Join(err, w.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArchiveRefusals(t *testing.T) {
	two := []archived{{"slot1.json", `{"gold":1}`}, {"b.txt", "oi"}, {"slot2.json", `{"gold":2}`}}
	many := make([]archived, maxEntries+1)
	for i := range many {
		many[i] = archived{fmt.Sprintf("%d.txt", i), ""}
	}
	many[0].body = archivedSave
	badSum := zipOf(t, archived{"x", ""}, archived{"a.json", archivedSave})
	badSum[bytes.Index(badSum, []byte(archivedSave))+11] = 'G'
	huge := bytes.Repeat([]byte(" "), maxLayer+1)
	for name, c := range map[string]struct {
		data []byte
		want []string
	}{
		"dois saves no ZIP":     {zipOf(t, two...), []string{`"slot1.json"`, `"slot2.json"`}},
		"dois saves no TAR":     {tarOf(t, two...), []string{`"slot1.json"`, `"slot2.json"`}},
		"documento do Word":     {zipOf(t, archived{"[Content_Types].xml", "<Types/>"}, archived{"word/document.xml", "<w/>"}), []string{"ZIP", "word/document.xml"}},
		"ZIP vazio":             {zipOf(t), []string{"não guarda nenhum arquivo"}},
		"com senha":             {rawZip(t, zip.FileHeader{Name: "a.json", Flags: 1, UncompressedSize64: 5}, "cifra"), []string{`"a.json"`, "senha"}},
		"compressão do ZIP":     {rawZip(t, zip.FileHeader{Name: "a.json", Method: 14, UncompressedSize64: 5}, "lzma?"), []string{`"a.json"`, "método de compressão 14"}},
		"acima de maxInflated":  {rawZip(t, zip.FileHeader{Name: "a.json", UncompressedSize64: maxInflated + 1}, "x"), []string{`"a.json"`, errTooLarge.Error()}},
		"acima de maxLayer":     {zipOf(t, archived{"a.json", string(huge)}), []string{`"a.json"`, errTooLarge.Error()}},
		"bomba dentro do save":  {zipOf(t, archived{"a.json.gz", string(wrapIn(t, "gzip", huge))}), []string{`"a.json.gz"`, errTooLarge.Error()}},
		"tamanho falso":         {rawZip(t, zip.FileHeader{Name: "a.json", UncompressedSize64: 3}, archivedSave), []string{`"a.json"`}},
		"soma errada":           {badSum, []string{`"a.json"`, "checksum"}},
		"arquivos demais (ZIP)": {zipOf(t, many...), []string{errTooManyEntries.Error()}},
		"arquivos demais (TAR)": {tarOf(t, many...), []string{errTooManyEntries.Error()}},
		"ZIP cortado":           {zipOf(t, two...)[:80], []string{"danificado"}},
		"TAR cortado":           {tarOf(t, two...)[:tarBlock*5], []string{"danificado"}},
		"save danificado":       {zipOf(t, archived{"Save01.lsd", "\x0bLcfSaveData\x64\x7f"}), []string{`"Save01.lsd"`}},
		"save do Ren'Py":        {zipOf(t, archived{"json", `{"_save_name":""}`}, archived{"renpy_version", "Ren'Py 8"}, archived{"log", "\x80\x02}."}), []string{errRenPy.Error()}},
		"nome com controle":     {zipOf(t, archived{"\x1b[2J.txt", "oi"}), []string{`\x1b[2J.txt`}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Decode("a.zip", c.data, &gamedb.DB{})
			if err == nil {
				t.Fatal("esperava erro")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q não cita %q", err, want)
				}
			}
		})
	}
}

// Cada arquivo cabe no limite, mas abrir todos custaria mais do que ele. O texto
// também é base64 válido, então cada um conta duas vezes.
func TestArchiveLimitIsShared(t *testing.T) {
	body := strings.Repeat("a", 400)
	data := zipOf(t, archived{"a.txt", body}, archived{"b.txt", body}, archived{"c.json", archivedSave})
	for budget, fits := range map[int]bool{2000: true, 900: false} {
		_, ok, err := openArchive(data, container{outer: "none"}, &budget, &gamedb.DB{})
		if !ok || (err == nil) != fits || !fits && !errors.Is(err, errTooLarge) {
			t.Errorf("caberia: %v; veio %v", fits, err)
		}
	}
}

// Entradas que repetem os mesmos bytes multiplicariam o tamanho ao regravar.
func TestArchiveRefusesOverlappingEntries(t *testing.T) {
	data := zipOf(t, archived{"x", ""}, archived{"a.json", archivedSave + strings.Repeat(" ", 1000)})
	dir := bytes.Index(data, []byte("PK\x01\x02"))
	end := bytes.LastIndex(data, []byte("PK\x05\x06"))
	last := dir + bytes.LastIndex(data[dir:end], []byte("PK\x01\x02"))
	out := bytes.Clone(data[:end])
	for range 3 {
		out = append(out, data[last:end]...)
	}
	tail := bytes.Clone(data[end:])
	tail[8], tail[10] = 5, 5
	size := len(out) - dir
	tail[12], tail[13] = byte(size), byte(size>>8)
	if _, err := Decode("a.zip", append(out, tail...), &gamedb.DB{}); err == nil || !strings.Contains(err.Error(), "ocupam mais") {
		t.Errorf("%v", err)
	}
}

// O Java grava as pastas de um ZIP como fluxos deflate vazios, que ocupam bytes.
func TestArchiveWithJavaDirectories(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range []struct{ name, packed, body string }{
		{"saves_", "\x03\x00", ""}, {"saves/a.json", string(toFlate([]byte(archivedSave))), archivedSave},
	} {
		h := zip.FileHeader{
			Name: f.name, Method: zip.Deflate, Flags: 8, ModifiedDate: 0x5043, ModifiedTime: 0x2000,
			CRC32: crc32.ChecksumIEEE([]byte(f.body)), CompressedSize64: uint64(len(f.packed)), UncompressedSize64: uint64(len(f.body)),
		}
		fw, err := w.CreateRaw(&h)
		if err == nil {
			_, err = io.WriteString(fw, f.packed)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	// O archive/zip não grava uma pasta assim; o nome é trocado depois.
	f := openBytes(t, "a.zip", bytes.ReplaceAll(buf.Bytes(), []byte("saves_"), []byte("saves/")))
	mustEdit(t, f, func(d Document) error { return d.SetGold(50) })
	f = saveAndReopen(t, f)
	out, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil || gold(t, f) != 50 || len(r.File) != 2 {
		t.Fatalf("ouro %d (%v)", gold(t, f), err)
	}
	if d := r.File[0]; d.Name != "saves/" || d.ModifiedDate != 0x5043 || d.ModifiedTime != 0x2000 {
		t.Errorf("pasta: %+v", d.FileHeader)
	}
}

func TestArchiveExport(t *testing.T) {
	f := openBytes(t, "a.zip", zipOf(t, archived{"a.json", string(wrapIn(t, "gzip", []byte(archivedSave)))}))
	out := f.Export()
	if _, err := Import(out, ""); err == nil || !strings.Contains(err.Error(), "--compression gzip") || !strings.Contains(err.Error(), "a.json") {
		t.Errorf("importar trocaria o pacote inteiro pelo save: %v", err)
	}
	raw, err := Import(out, "gzip")
	if err != nil {
		t.Fatal(err)
	}
	v, box, err := decodeJSON(raw)
	if err != nil || box.String() != "gzip" || string(ojson.Marshal(v)) != archivedSave {
		t.Errorf("%s em %s (%v)", ojson.Marshal(v), box, err)
	}

	f = openBytes(t, "a.zip", zipOf(t, archived{"a.es3", `{"gold":{"__type":"int","value":7}}`}))
	if _, err := Import(f.Export(), ""); err == nil || !strings.Contains(err.Error(), "a.es3") {
		t.Errorf("Easy Save 3: importar trocaria o pacote inteiro pelo save: %v", err)
	}
}

func FuzzArchive(f *testing.F) {
	files := []archived{{"a.txt", "oi"}, {"a.json", archivedSave}}
	f.Add(zipOf(f, files...))
	f.Add(tarOf(f, files...))
	db := &gamedb.DB{}
	f.Fuzz(func(t *testing.T, data []byte) {
		budget := 1 << 20
		doc, _, err := openArchive(data, container{outer: "none"}, &budget, db)
		if err != nil || doc == nil {
			return
		}
		if out, err := doc.Bytes(); err != nil || len(out) == 0 {
			t.Fatalf("um pacote que abre precisa poder ser gravado: %v", err)
		}
	})
}

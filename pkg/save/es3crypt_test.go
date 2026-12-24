package save

import (
	"bytes"
	"compress/gzip"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Senha inventada para os testes, com acento de propósito: a chave sai dos bytes em UTF-8.
const testPassword = "teste-çã-7f3a"

var testIV = []byte("\x9e\x01\xc4\x7a\x33\xf0\x5b\x88\x12\xee\x4d\x90\xa7\x6c\xd5\x2f")

func lockES3(t testing.TB, password string, plain []byte) []byte {
	t.Helper()
	lock, err := newES3Lock(password, testIV)
	if err != nil {
		t.Fatal(err)
	}
	return lock.encrypt(plain)
}

func writeES3(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "SaveFile.es3")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func unlockES3(t *testing.T, path string) *File {
	t.Helper()
	f, err := OpenWithPassword(path, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// opensslES3 faz com o openssl o que o Easy Save faria, para que um engano no nosso
// código não se confirme sozinho.
func opensslES3(t *testing.T, data []byte, flags ...string) []byte {
	t.Helper()
	tool, err := exec.LookPath("openssl")
	if err != nil {
		t.Skip("sem o openssl para comparar")
	}
	key, err := pbkdf2.Key(sha1.New, testPassword, testIV, 100, 16)
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"enc", "-aes-128-cbc", "-K", hex.EncodeToString(key), "-iv", hex.EncodeToString(testIV)}, flags...)
	cmd := exec.Command(tool, args...)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestES3PasswordMatchesOpenSSL(t *testing.T) {
	src := []byte(readES3(t))
	for _, layer := range []string{"none", "gzip"} {
		packed := wrapIn(t, layer, src)
		sealed := append(bytes.Clone(testIV), opensslES3(t, packed, "-e")...)
		if got := lockES3(t, testPassword, packed); !bytes.Equal(got, sealed) {
			t.Errorf("%s: o openssl cifra diferente", layer)
		}
		f := unlockES3(t, writeES3(t, sealed))
		if got := plain(t, f.Doc); got != string(src) {
			t.Errorf("%s: o conteúdo decifrado não é o original", layer)
		}
		out, err := f.Doc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if got := opensslES3(t, out[16:], "-d"); !bytes.Equal(got, packed) {
			t.Errorf("%s: o openssl não lê de volta o que gravamos", layer)
		}
	}
}

// Os dois arquivos vieram do gzip e do openssl, sem passar pelo nosso código.
func TestES3PasswordOpensForeignFiles(t *testing.T) {
	for name, container := range map[string]string{"easysave-senha.es3": "senha", "easysave-senha-gzip.es3": "senha + gzip"} {
		f := unlockES3(t, "testdata/"+name)
		if f.Doc.Engine() != engineES3 || f.Doc.Container() != container || plain(t, f.Doc) != readES3(t) {
			t.Errorf("%s: %s em %q", name, f.Doc.Engine(), f.Doc.Container())
		}
	}
}

func TestES3PasswordUntouchedSaveIsIdentical(t *testing.T) {
	src := []byte(readES3(t))
	// Todos os restos da divisão por 16, porque o preenchimento muda com o tamanho.
	for n := range 17 {
		text := append(bytes.Clone(src), strings.Repeat(" ", n)...)
		sealed := lockES3(t, testPassword, text)
		path := writeES3(t, sealed)
		f := unlockES3(t, path)
		if err := f.Save(""); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, sealed) {
			t.Errorf("com %d espaços no fim, o save sem edição mudou", n)
		}
	}
	f := unlockES3(t, writeES3(t, lockES3(t, testPassword, wrapIn(t, "gzip", src))))
	if f.Doc.Container() != "senha + gzip" {
		t.Errorf("formato: %q", f.Doc.Container())
	}
	if err := f.Save(""); err != nil {
		t.Fatal(err)
	}
	if got := plain(t, unlockES3(t, f.Path).Doc); got != string(src) {
		t.Error("com gzip, o texto descomprimido mudou")
	}
}

func TestES3PasswordEditSurvivesAndStaysLocked(t *testing.T) {
	src := readES3(t)
	for _, layer := range []string{"none", "gzip"} {
		f := unlockES3(t, writeES3(t, lockES3(t, testPassword, wrapIn(t, layer, []byte(src)))))
		mustEdit(t, f, func(d Document) error { return d.SetGold(9999) })
		f.Undo()
		if f.Dirty() || plain(t, f.Doc) != src {
			t.Errorf("%s: desfazer não devolveu o save", layer)
		}
		f.Redo()
		for _, name := range []string{f.Path, filepath.Join(t.TempDir(), "Copia.es3")} {
			if err := f.Save(name); err != nil {
				t.Fatal(err)
			}
			raw, _ := os.ReadFile(name)
			if bytes.Contains(raw, []byte("playerName")) {
				t.Errorf("%s: o save foi gravado sem cifra", layer)
			}
			if _, err := Open(name); !errors.Is(err, ErrPassword) {
				t.Errorf("%s: aberto sem senha: %v", layer, err)
			}
			want := strings.Replace(src, `"value" : 250`, `"value" : 9999`, 1)
			if got := plain(t, unlockES3(t, name).Doc); got != want {
				t.Errorf("%s: a edição mudou mais que o valor:\n%s", layer, got)
			}
		}
	}
}

func TestES3PasswordErrorsTellWhatIsWrong(t *testing.T) {
	src := []byte(readES3(t))
	sealed := lockES3(t, testPassword, src)
	zipped := lockES3(t, testPassword, wrapIn(t, "gzip", src))
	flip := func(data []byte, at int) []byte {
		data = bytes.Clone(data)
		data[at] ^= 0x55
		return data
	}
	middle := len(zipped) / 2
	// O dano dentro de um texto comprido deixa o JSON inteiro.
	long := lockES3(t, testPassword, []byte(`{"note":{"__type":"string","value":"`+strings.Repeat("a", 400)+`"}}`))
	// O gzip abre inteiro, mas a soma no fim dele diz que o conteúdo mudou.
	badSum := wrapIn(t, "gzip", src)
	badSum = lockES3(t, testPassword, flip(badSum, len(badSum)-6))
	for name, c := range map[string]struct {
		data     []byte
		password string
		want     error // nil: a mensagem fala em arquivo danificado
	}{
		"sem senha":                 {sealed, "", ErrPassword},
		"senha errada":              {sealed, "outra", ErrWrongPassword},
		"senha errada, gzip":        {zipped, "outra", ErrWrongPassword},
		"começo danificado":         {flip(sealed, 3), testPassword, ErrWrongPassword},
		"cortado num bloco":         {sealed[:len(sealed)-32], testPassword, nil},
		"gzip cortado num bloco":    {zipped[:len(zipped)-32], testPassword, nil},
		"último bloco danificado":   {flip(sealed, len(sealed)-1), testPassword, nil},
		"meio danificado":           {flip(sealed, len(sealed)/2), testPassword, nil},
		"texto danificado":          {flip(long, 200), testPassword, nil},
		"meio do gzip danificado":   {flip(zipped, middle), testPassword, nil},
		"soma do gzip não bate":     {badSum, testPassword, nil},
		"cortado fora de um bloco":  {sealed[:len(sealed)-5], testPassword, errES3Unreadable},
		"idem, sem senha":           {sealed[:len(sealed)-5], "", errES3Unreadable},
		"só o vetor inicial":        {sealed[:16], testPassword, errES3Unreadable},
		"texto que não é Easy Save": {lockES3(t, testPassword, []byte("um texto qualquer")), testPassword, ErrWrongPassword},
	} {
		path := writeES3(t, c.data)
		f, err := OpenWithPassword(path, c.password)
		switch {
		case err == nil:
			t.Errorf("%s: abriu %s", name, plain(t, f.Doc))
			continue
		case c.want != nil && !errors.Is(err, c.want):
			t.Errorf("%s: %v", name, err)
		case c.want == nil && (errors.Is(err, ErrWrongPassword) || !strings.Contains(err.Error(), "danificado")):
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(err.Error(), testPassword) || strings.Contains(err.Error(), "outra") {
			t.Errorf("%s: o erro mostra a senha: %v", name, err)
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(after, c.data) {
			t.Errorf("%s: abrir mudou o arquivo", name)
		}
	}
}

// Uma senha errada em 256 decifra o começo como "{": isso não pode virar "arquivo danificado".
func TestES3WrongPasswordIsNotCalledDamage(t *testing.T) {
	sealed := lockES3(t, testPassword, []byte(readES3(t)))
	rng := rand.New(rand.NewPCG(44, 1))
	for range 3000 {
		guess := make([]byte, 8)
		for i := range guess {
			guess[i] = 'a' + byte(rng.IntN(26))
		}
		if _, err := DecodeWithPassword("a.es3", sealed, string(guess), nil); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("%v", err)
		}
	}
}

// Os bytes cifrados podem, por acaso, parecer outra coisa: a pessoa ainda precisa
// ver o pedido de senha.
func TestES3EncryptedAlwaysAsksForThePassword(t *testing.T) {
	rng := rand.New(rand.NewPCG(44, 2))
	data := make([]byte, 256)
	for i := range 2000 {
		for j := range data {
			data[j] = byte(rng.Uint32())
		}
		if i%10 == 0 {
			copy(data, rubyHeader)
		}
		if _, err := Decode("SaveFile.es3", data, &gamedb.DB{}); err != ErrPassword {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
	// A senha é coisa do Easy Save: os outros formatos mantêm as mensagens deles.
	copy(data, "\x00\x00\x00\x00")
	for _, name := range []string{"a.sav", "a.dat", "a.json", "a.lsd", "a.rpgsave", "a.ini"} {
		if _, err := Decode(name, data, &gamedb.DB{}); err == nil || errors.Is(err, ErrPassword) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Um save sem cifra abre igual, com senha ou sem ela.
	for _, layer := range []string{"none", "gzip"} {
		d, err := DecodeWithPassword("a.es3", wrapIn(t, layer, []byte(readES3(t))), testPassword, &gamedb.DB{})
		if err != nil || d.Container() != layer {
			t.Errorf("%s: %v", layer, err)
		}
	}
	_, err := Decode("a.zip", zipOf(t, archived{"SaveFile.es3", string(lockES3(t, testPassword, []byte(readES3(t))))}), &gamedb.DB{})
	if err == nil || errors.Is(err, ErrPassword) || !strings.Contains(err.Error(), "tire-o do pacote") {
		t.Errorf("num ZIP: %v", err)
	}
}

func TestES3ExportRecordsTheCipherWithoutThePassword(t *testing.T) {
	path := writeES3(t, lockES3(t, testPassword, wrapIn(t, "gzip", []byte(readES3(t)))))
	exported := unlockES3(t, path).Export()
	if !bytes.Contains(exported, []byte(`"encrypted": true`)) || !bytes.Contains(exported, []byte("playerName")) {
		t.Errorf("%s", exported)
	}
	if bytes.Contains(exported, []byte(testPassword)) {
		t.Error("a senha está no JSON exportado")
	}
	for _, compression := range []string{"", "none"} {
		if _, err := Import(exported, compression); err == nil || !strings.Contains(err.Error(), "senha") {
			t.Errorf("import com %q geraria um save sem cifra: %v", compression, err)
		}
	}
	// O JSON de um save sem cifra também não pode tomar o lugar de um cifrado.
	if err := CheckImportTarget(path); err == nil || !strings.Contains(err.Error(), "senha") {
		t.Errorf("destino cifrado: %v", err)
	}
	for _, free := range []string{filepath.Join(t.TempDir(), "novo.es3"), copyFixture(t, es3Fixture)} {
		if err := CheckImportTarget(free); err != nil {
			t.Errorf("%s: %v", free, err)
		}
	}
	// Um JSON do próprio jogo pode ter essa chave.
	if _, err := Import([]byte(`{"encrypted":true,"gold":1}`), "none"); err != nil {
		t.Error(err)
	}
}

// Pedir uma senha que não existe esconderia o defeito do arquivo.
func TestES3DamageIsNotTakenForACipher(t *testing.T) {
	src := []byte(readES3(t))
	// Múltiplos de 16, como um save cifrado, e que não são UTF-8.
	cutLetter := append([]byte(`{"n":{"__type":"string","value":"`), bytes.Repeat([]byte("a"), 30)...)
	cutLetter = append(cutLetter, "ç"[0])
	zipped := wrapIn(t, "gzip", src)
	badZip := zipOf(t, archived{"a.txt", "x"}, archived{"b.txt", "yy"})
	badZip = append(badZip[:60:60], bytes.Repeat([]byte{0xFF}, 20)...)
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"JSON cortado numa letra": {cutLetter, "danificado"},
		"idem, com BOM e recuo":   {slices.Concat([]byte("\xEF\xBB\xBF{\r\n\t \r\n\t\t   "), cutLetter[1:33], cutLetter[63:]), "danificado"},
		"gzip com lixo":           {append(bytes.Clone(zipped[:10]), bytes.Repeat([]byte{0xFF}, 38)...), "danificado"},
		"começo de um gzip":       {zipped[:32], "danificado"},
		"ZIP danificado":          {badZip, "ZIP"},
		"zeros":                   {make([]byte, 64), "não é JSON nem gzip"},
	} {
		if len(c.data)%16 != 0 || len(c.data) < 32 {
			t.Fatalf("%s: %d bytes não passam por um save cifrado", name, len(c.data))
		}
		for _, file := range []string{"SaveFile.es3", "SAVEFILE.ES3.BAK"} {
			for _, password := range []string{"", testPassword} {
				_, err := DecodeWithPassword(file, c.data, password, &gamedb.DB{})
				if err == nil || errors.Is(err, ErrPassword) || errors.Is(err, ErrWrongPassword) || !strings.Contains(err.Error(), c.want) {
					t.Errorf("%s em %s, senha %q: %v", name, file, password, err)
				}
				if c.want == "danificado" && strings.Contains(err.Error(), "não é JSON") {
					t.Errorf("%s em %s: a mensagem nega o que o arquivo é: %v", name, file, err)
				}
			}
		}
	}
}

// Poucos KB cifrados podem se expandir sem fim. A soma errada fica depois do limite:
// só a encontra quem descomprime tudo.
func TestES3GzipInsideTheCipherIsBounded(t *testing.T) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	chunk := make([]byte, 1<<20)
	for range maxLayer/len(chunk) + 1 {
		w.Write(chunk)
	}
	w.Close()
	bomb := buf.Bytes()
	bomb[len(bomb)-6] ^= 1
	if _, err := DecodeWithPassword("a.es3", lockES3(t, testPassword, bomb), testPassword, nil); err != errTooLarge {
		t.Error(err)
	}
}

// Gravar cria SaveFile.es3.bak, que também precisa abrir quando o save tem senha.
func TestES3PasswordBackupOpens(t *testing.T) {
	src := readES3(t)
	f := unlockES3(t, writeES3(t, lockES3(t, testPassword, []byte(src))))
	mustEdit(t, f, func(d Document) error { return d.SetGold(9999) })
	if err := f.Save(""); err != nil {
		t.Fatal(err)
	}
	backup := f.Path + ".bak"
	if _, err := Open(backup); !errors.Is(err, ErrPassword) {
		t.Fatalf("sem senha: %v", err)
	}
	if err := CheckImportTarget(backup); err == nil {
		t.Error("o import trocaria a cópia com senha por um save sem ela")
	}
	f = unlockES3(t, backup)
	if plain(t, f.Doc) != src {
		t.Error("a cópia não é o save de antes da edição")
	}
	// Gravar a própria cópia cria outra, com mais um .bak no nome.
	if err := f.Save(""); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(backup + ".bak"); !errors.Is(err, ErrPassword) {
		t.Errorf("cópia da cópia: %v", err)
	}
	// Sem senha, a cópia abre como antes.
	for text, engine := range map[string]string{src: engineES3, `{"version":2}`: "JSON genérico"} {
		if got := decodeES3(t, "SaveFile.es3.bak", text).Engine(); got != engine {
			t.Errorf("%q, esperava %q", got, engine)
		}
	}
}

func TestES3PasswordIsAskedByName(t *testing.T) {
	sealed := lockES3(t, testPassword, []byte(readES3(t)))
	for name, asks := range map[string]bool{
		"a.es3": true, "A.ES3": true, "a.es3.bak": true, "A.Es3.BAK": true, "a.es3.bak.bak": true,
		"a.bak": false, "a.es3.txt": false, "es3": false,
	} {
		if _, err := Decode(name, sealed, &gamedb.DB{}); errors.Is(err, ErrPassword) != asks {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Cortado fora de um bloco, nem o save nem a cópia têm senha a pedir.
	for _, name := range []string{"a.es3", "a.es3.bak"} {
		if _, err := Decode(name, sealed[:len(sealed)-5], &gamedb.DB{}); err != errES3Unreadable {
			t.Errorf("%s cortado: %v", name, err)
		}
	}
}

func TestES3PasswordOpensAnEmptySave(t *testing.T) {
	d, err := DecodeWithPassword("a.es3", lockES3(t, testPassword, []byte("{}")), testPassword, nil)
	if err != nil || plain(t, d) != "{}" {
		t.Error(err)
	}
}

// Recuperar a cópia por cima do save estragado não pode custar nenhum dos dois.
func TestSavingABackupOverTheSaveKeepsBoth(t *testing.T) {
	src := readES3(t)
	withGold := func(gold string) string { return strings.Replace(src, `"value" : 250`, `"value" : `+gold, 1) }
	seal := func(text string) string { return string(lockES3(t, testPassword, []byte(text))) }
	bare := func(text string) string { return text }
	for name, c := range map[string]struct {
		pack        func(string) string
		dst, opened string
		taken       int                                   // nomes seguintes já ocupados
		via         func(t *testing.T, dir string) string // por onde o save é aberto
	}{
		"com senha":      {seal, "SaveFile.es3", "SaveFile.es3.bak", 2, nil},
		"sem senha":      {bare, "SaveFile.es3", "SaveFile.es3.bak", 0, nil},
		"cópia da cópia": {seal, "SaveFile.es3.bak", "SaveFile.es3.bak.bak", 0, nil},
		"por outro caminho": {seal, "SaveFile.es3", "SaveFile.es3.bak", 0, func(t *testing.T, dir string) string {
			link := filepath.Join(t.TempDir(), "atalho")
			if err := os.Symlink(dir, link); err != nil {
				t.Skip(err)
			}
			return link
		}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dst, opened := filepath.Join(dir, c.dst), filepath.Join(dir, c.opened)
			files := map[string]string{dst: c.pack(withGold("1")), opened: c.pack(src)}
			// Quem já ocupa o nome seguinte também não se perde.
			free := opened + ".bak"
			for range c.taken {
				files[free] = "outra cópia"
				free += ".bak"
			}
			for path, body := range files {
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			from := dir
			if c.via != nil {
				from = c.via(t, dir)
			}
			f := unlockES3(t, filepath.Join(from, c.opened))
			mustEdit(t, f, func(d Document) error { return d.SetGold(9999) })
			if err := f.Save(dst); err != nil {
				t.Fatal(err)
			}
			want := maps.Clone(files)
			delete(want, dst)
			want[free] = files[dst]
			for path, want := range want {
				if got, _ := os.ReadFile(path); string(got) != want {
					t.Errorf("%s não guarda o que devia (%d bytes, esperava %d)", filepath.Base(path), len(got), len(want))
				}
			}
			if got := plain(t, unlockES3(t, dst).Doc); got != withGold("9999") {
				t.Error("o save novo não tem a edição")
			}
			if c.pack(src) != src {
				if _, err := Open(dst); !errors.Is(err, ErrPassword) {
					t.Errorf("o save novo perdeu a senha: %v", err)
				}
			}
		})
	}
}

// Ir a outro arquivo e voltar não é uma sessão nova: cada .bak ainda é o original, e
// não se faz cópia do que esta sessão gravou.
func TestSavingBackAndForthKeepsTheOriginals(t *testing.T) {
	path := copyFixture(t, es3Fixture)
	dir := filepath.Dir(path)
	other, replaced := filepath.Join(dir, "Outro.es3"), `{"gold":{"__type":"int","value":1}}`
	os.WriteFile(other, []byte(replaced), 0o644)
	f := mustOpen(t, path)
	for i := range 4 {
		for _, dst := range []string{path, other} {
			mustEdit(t, f, func(d Document) error { return d.SetGold(1000 + i) })
			if err := f.Save(dst); err != nil {
				t.Fatal(err)
			}
			want := ""
			if i == 0 {
				want = dst + ".bak"
			}
			if f.Backup != want {
				t.Errorf("gravação %d em %s: disse que a cópia é %q", i, filepath.Base(dst), f.Backup)
			}
		}
	}
	for path, want := range map[string]string{path: readES3(t), other: replaced} {
		if got, _ := os.ReadFile(path + ".bak"); string(got) != want {
			t.Errorf("o original de %s se perdeu", filepath.Base(path))
		}
	}
	if names := fileNames(t, dir); len(names) != 4 {
		t.Errorf("ficaram na pasta: %v", names)
	}
}

// O .bak também pode ser o que acabou de ser gravado, com as edições.
func TestSavingOverTheNameOfTheLastCopyKeepsIt(t *testing.T) {
	f := mustOpen(t, copyFixture(t, es3Fixture))
	dst := copyFixture(t, es3Fixture)
	mustEdit(t, f, func(d Document) error { return d.SetGold(1000) })
	if err := f.Save(dst + ".bak"); err != nil {
		t.Fatal(err)
	}
	mustEdit(t, f, func(d Document) error { return d.SetGold(2000) })
	if err := f.Save(dst); err != nil {
		t.Fatal(err)
	}
	if got := gold(t, mustOpen(t, dst+".bak")); got != 1000 {
		t.Errorf("a cópia gravada antes agora tem ouro %d", got)
	}
}

func TestFailedSaveOverTheOriginalLeavesBothFiles(t *testing.T) {
	src := readES3(t)
	opened := copyFixture(t, es3Fixture)
	dir := filepath.Dir(opened)
	dst := filepath.Join(dir, "a.es3")
	os.Rename(opened, dst+".bak")
	os.WriteFile(dst, []byte(`{"gold":{"__type":"int","value":1}}`), 0o644)
	f := mustOpen(t, dst+".bak")
	mustEdit(t, f, func(d Document) error { return d.SetGold(9999) })
	os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	if err := f.Save(dst); err == nil {
		t.Skip("este usuário grava até em pasta só de leitura")
	}
	kept, _ := os.ReadFile(dst + ".bak")
	before, _ := os.ReadFile(dst)
	if string(kept) != src || !strings.Contains(string(before), `"value":1}`) || !f.Dirty() || f.Path != dst+".bak" {
		t.Error("a gravação que falhou mudou um arquivo ou o save aberto")
	}
}

func FuzzES3Password(f *testing.F) {
	src, err := os.ReadFile(es3Fixture)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(src, true)
	f.Add(layerNamed("gzip").wrap(src), true)
	f.Add([]byte{}, true)
	f.Add([]byte(`{"a":1}`), true)
	f.Add(lockES3(f, testPassword, src), false)
	f.Add(testIV, false)
	f.Fuzz(func(t *testing.T, data []byte, seal bool) {
		if seal {
			data = lockES3(t, testPassword, data)
		}
		if !es3Encrypted(data) {
			return
		}
		d, err := openLockedES3(data, testPassword)
		if err != nil || d.Container() != "senha" {
			return
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, data) {
			t.Fatal("o save sem edição mudou")
		}
	})
}

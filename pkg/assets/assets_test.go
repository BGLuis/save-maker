package assets

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const keyHex = "d41d8cd98f00b204e9800998ecf8427e"

var png = append(bytes.Clone(pngStart), []byte("\x00\x00\x00\x01\x00\x00\x00\x01resto da imagem")...)

// Vetor montado à mão a partir de Decrypter.decryptArrayBuffer do rpg_core.js:
// descarta 16 bytes de cabeçalho e faz XOR dos 16 seguintes com a chave.
func TestDecryptVector(t *testing.T) {
	enc, _ := hex.DecodeString("5250474d560000000003010000000000" + "5d4dc29e820aa80ee9800995a5b0062c" + "aabb")
	key, _ := ParseKey(keyHex)
	out, err := Decrypt(enc, key)
	if err != nil || !bytes.Equal(out, append(bytes.Clone(pngStart), 0xAA, 0xBB)) {
		t.Fatalf("%x %v", out, err)
	}
	if !bytes.Equal(Encrypt(out, key), enc) {
		t.Error("cifrar de novo não devolveu o original")
	}
}

func game(t *testing.T, system string) string {
	t.Helper()
	root := t.TempDir()
	key, _ := ParseKey(keyHex)
	files := map[string][]byte{
		"www/data/System.json":        []byte(system),
		"www/img/characters/A.rpgmvp": Encrypt(png, key),
		"www/audio/bgm/T.rpgmvo":      Encrypt([]byte("OggS\x00\x02 dados do áudio"), key),
		"www/audio/bgm/T.rpgmvm":      Encrypt([]byte("\x00\x00\x00\x20ftypM4A \x00\x00\x00\x00..."), key),
		"www/img/system/Window.png":   png,
		"www/icon/icon.png":           png,
	}
	for rel, data := range files {
		path := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, data, 0o644)
	}
	return root
}

func TestDecryptGameToAnotherFolder(t *testing.T) {
	root, out := game(t, `{"encryptionKey":"`+keyHex+`","hasEncryptedImages":true}`), t.TempDir()
	res, err := DecryptAll(root, Options{Out: out})
	if err != nil || res.Files != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	got, _ := os.ReadFile(filepath.Join(out, "www/img/characters/A.png"))
	if !bytes.Equal(got, png) {
		t.Error("imagem diferente da original")
	}
	system, _ := os.ReadFile(filepath.Join(root, "www/data/System.json"))
	if !bytes.Contains(system, []byte(`"hasEncryptedImages":true`)) || res.System != "" {
		t.Error("extrair para outra pasta não pode alterar o jogo")
	}
}

// Quem decifrou e editou uma imagem não pode perdê-la ao decifrar de novo.
func TestDecryptAgainKeepsEditedFiles(t *testing.T) {
	for name, inPlace := range map[string]bool{"outra pasta": false, "dentro do jogo": true} {
		t.Run(name, func(t *testing.T) {
			root := game(t, `{"encryptionKey":"`+keyHex+`","hasEncryptedImages":true}`)
			opt, out := Options{}, root
			if !inPlace {
				out = t.TempDir()
				opt.Out = out
			}
			for range 2 { // o que não mudou pode ser decifrado de novo
				if _, err := DecryptAll(root, opt); err != nil {
					t.Fatal(err)
				}
			}
			edited := filepath.Join(out, "www/img/characters/A.png")
			os.WriteFile(edited, []byte("editada"), 0o644)
			if _, err := DecryptAll(root, opt); err == nil || !strings.Contains(err.Error(), edited) {
				t.Errorf("esperava um erro com o arquivo: %v", err)
			}
			if got, _ := os.ReadFile(edited); string(got) != "editada" {
				t.Error("a imagem editada foi sobrescrita")
			}
		})
	}
}

func TestInPlaceTurnsFlagsOffAndEncryptTurnsThemOn(t *testing.T) {
	root := game(t, "\ufeff"+`{"a":1,"encryptionKey":"`+keyHex+`","hasEncryptedImages":true,"hasEncryptedAudio":true,"z":2}`)
	if _, err := DecryptAll(root, Options{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "www/data/System.json")
	system, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(system), `"hasEncryptedImages":false,"hasEncryptedAudio":false,"z":2}`) {
		t.Errorf("System.json: %s", system)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Error("System.json alterado sem backup")
	}
	enc := filepath.Join(root, "www/img/characters/A.rpgmvp")
	before, _ := os.ReadFile(enc)
	os.Remove(enc)
	if _, err := EncryptAll(root, false, Options{}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(enc)
	if !bytes.Equal(before, after) {
		t.Error("cifrar não recriou o arquivo do jogo")
	}
	for _, rel := range []string{"www/icon/icon.rpgmvp", "www/img/system/Window.rpgmvp"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("%s: o motor lê o original sem decifrar", rel)
		}
	}
	system, _ = os.ReadFile(path)
	if !bytes.Contains(system, []byte(`"hasEncryptedImages":true`)) {
		t.Error("flags não voltaram")
	}
}

func TestKeyRecoveredFromImage(t *testing.T) {
	key, err := FindKey(game(t, `{}`))
	if err != nil || hex.EncodeToString(key) != keyHex {
		t.Errorf("%x %v", key, err)
	}
}

func TestWrongKeyIsReported(t *testing.T) {
	root := game(t, `{"encryptionKey":"00000000000000000000000000000000"}`)
	out := t.TempDir()
	if _, err := DecryptAll(root, Options{Out: out}); err == nil {
		t.Error("esperava erro de chave")
	}
}

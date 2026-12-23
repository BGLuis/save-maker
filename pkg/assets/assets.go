// Package assets decifra e cifra as imagens e os áudios do RPG Maker MV e MZ.
package assets

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/ojson"
)

// O motor só cifra os 16 primeiros bytes do conteúdo, depois deste cabeçalho.
var header = []byte("RPGMV\x00\x00\x00\x00\x03\x01\x00\x00\x00\x00\x00")

const blockSize = 16

// Todo PNG começa com os mesmos 16 bytes: a assinatura e o início do bloco IHDR.
var pngStart = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")

type format struct{ plain, mv, mz string }

var formats = []format{
	{".png", ".rpgmvp", ".png_"},
	{".m4a", ".rpgmvm", ".m4a_"},
	{".ogg", ".rpgmvo", ".ogg_"},
}

// ErrNotEncrypted indica um arquivo sem o cabeçalho de criptografia.
var ErrNotEncrypted = errors.New("o arquivo não tem o cabeçalho de criptografia do RPG Maker MV/MZ")

// PlainExt devolve a extensão decifrada de um arquivo cifrado, ou "".
func PlainExt(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	for _, f := range formats {
		if ext == f.mv || ext == f.mz {
			return f.plain
		}
	}
	return ""
}

// ParseKey lê a chave em hexadecimal, como aparece em System.json.
func ParseKey(s string) ([]byte, error) {
	key, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil || len(key) != blockSize {
		return nil, fmt.Errorf("chave inválida: esperava %d dígitos hexadecimais", blockSize*2)
	}
	return key, nil
}

func xorStart(data, key []byte) []byte {
	out := slices.Clone(data)
	for i := range min(blockSize, len(out)) {
		out[i] ^= key[i]
	}
	return out
}

// Decrypt decifra o conteúdo de um arquivo.
func Decrypt(data, key []byte) ([]byte, error) {
	if len(data) < len(header) || !bytes.HasPrefix(data, header[:5]) {
		return nil, ErrNotEncrypted
	}
	return xorStart(data[len(header):], key), nil
}

// Encrypt cifra o conteúdo de um arquivo.
func Encrypt(data, key []byte) []byte {
	return append(slices.Clone(header), xorStart(data, key)...)
}

// valid confere a assinatura do conteúdo, para acusar chave errada em vez de
// gravar arquivos ilegíveis.
func valid(ext string, data []byte) bool {
	switch ext {
	case ".png":
		return bytes.HasPrefix(data, pngStart[:8])
	case ".ogg":
		return bytes.HasPrefix(data, []byte("OggS"))
	case ".m4a":
		return len(data) >= 8 && string(data[4:8]) == "ftyp"
	}
	return true
}

// FindSystem procura o System.json do jogo.
func FindSystem(root string) string {
	for _, rel := range []string{"data", "www/data", "../data", "../www/data", "../../data"} {
		path := filepath.Join(root, filepath.FromSlash(rel), "System.json")
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func readSystem(path string) (*ojson.Object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v, err := ojson.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	system, ok := v.(*ojson.Object)
	if !ok {
		return nil, fmt.Errorf("%s: não é um objeto JSON", path)
	}
	return system, nil
}

// FindKey obtém a chave do System.json ou, na falta dela, a deduz de uma imagem
// cifrada. root pode ser a pasta do jogo ou um único arquivo.
func FindKey(root string) ([]byte, error) {
	dir := root
	if info, err := os.Stat(root); err != nil {
		return nil, err
	} else if !info.IsDir() {
		dir = filepath.Dir(root)
	}
	if path := FindSystem(dir); path != "" {
		if system, err := readSystem(path); err == nil {
			v, _ := system.Get("encryptionKey")
			if s, _ := v.(string); s != "" {
				return ParseKey(s)
			}
		}
	}
	var key []byte
	err := walk(root, func(path string) error {
		if PlainExt(path) != ".png" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || len(data) < 2*blockSize || !bytes.HasPrefix(data, header[:5]) {
			return nil
		}
		key = xorStart(data[blockSize:2*blockSize], pngStart)
		return fs.SkipAll
	})
	if err != nil {
		return nil, err
	}
	if key == nil {
		return nil, errors.New("a chave não está em System.json e não há imagem cifrada de onde deduzi-la; informe-a com --key")
	}
	return key, nil
}

func walk(root string, visit func(path string) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return visit(path)
	})
}

// Options controla a conversão de uma pasta.
type Options struct {
	Key []byte // vazio: FindKey
	// Out é a pasta de destino, que repete a estrutura da origem. Vazio grava ao
	// lado dos arquivos originais, que são mantidos, e ajusta o System.json.
	Out      string
	Progress func(done, total int, path string)
}

// Result resume uma conversão.
type Result struct {
	Files  int
	Out    string
	System string // System.json ajustado, se houve
}

// DecryptAll decifra um arquivo ou todos os de uma pasta. Para no primeiro destino
// que já existe com outro conteúdo, porque ele pode ter sido editado.
func DecryptAll(root string, opt Options) (Result, error) {
	return convert(root, opt, false, func(path string) string {
		if ext := PlainExt(path); ext != "" {
			return strings.TrimSuffix(path, filepath.Ext(path)) + ext
		}
		return ""
	}, func(dst string, data, key []byte) ([]byte, error) {
		out, err := Decrypt(data, key)
		if err != nil {
			return nil, err
		}
		if !valid(filepath.Ext(dst), out) {
			return nil, errors.New("o conteúdo decifrado não é válido: a chave está errada ou o jogo usa outra criptografia")
		}
		if old, err := os.ReadFile(dst); err == nil && !bytes.Equal(old, out) {
			return nil, fmt.Errorf("%s já existe com outro conteúdo, talvez editado: mova ou apague o arquivo para decifrar de novo", dst)
		}
		return out, nil
	})
}

// EncryptAll cifra um arquivo ou as pastas img e audio de um jogo. mz escolhe as
// extensões do MZ.
func EncryptAll(root string, mz bool, opt Options) (Result, error) {
	info, err := os.Stat(root)
	if err != nil {
		return Result{}, err
	}
	return convert(root, opt, true, func(path string) string {
		if rel, _ := filepath.Rel(root, path); info.IsDir() && !readEncrypted(rel, mz) {
			return ""
		}
		return encryptedName(path, mz)
	}, func(_ string, data, key []byte) ([]byte, error) { return Encrypt(data, key), nil })
}

// Encryptable conta os arquivos que EncryptAll cifraria na pasta root.
func Encryptable(root string, mz bool) int {
	n := 0
	// Uma pasta ilegível conta como vazia; EncryptAll é quem informa o erro.
	_ = walk(root, func(path string) error {
		if rel, _ := filepath.Rel(root, path); readEncrypted(rel, mz) && encryptedName(path, mz) != "" {
			n++
		}
		return nil
	})
	return n
}

func encryptedName(path string, mz bool) string {
	ext := filepath.Ext(path)
	for _, f := range formats {
		if strings.EqualFold(ext, f.plain) {
			if mz {
				return strings.TrimSuffix(path, ext) + f.mz
			}
			return strings.TrimSuffix(path, ext) + f.mv
		}
	}
	return ""
}

// readEncrypted informa se o motor decifra o arquivo ao carregar. Fora de img/ e
// audio/ não decifra (ícone da janela), e o MV abre duas imagens de sistema antes
// de ter a chave.
func readEncrypted(rel string, mz bool) bool {
	rel = strings.TrimPrefix(strings.ToLower(filepath.ToSlash(rel)), "www/")
	if !mz && (rel == "img/system/loading.png" || rel == "img/system/window.png") {
		return false
	}
	return strings.HasPrefix(rel, "img/") || strings.HasPrefix(rel, "audio/")
}

func convert(root string, opt Options, encrypted bool, target func(string) string, transform func(dst string, data, key []byte) ([]byte, error)) (Result, error) {
	info, err := os.Stat(root)
	if err != nil {
		return Result{}, err
	}
	var paths []string
	err = walk(root, func(path string) error {
		if target(path) != "" {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	if len(paths) == 0 {
		return Result{}, fmt.Errorf("nenhum arquivo a converter em %s", root)
	}
	key := opt.Key
	if key == nil {
		if key, err = FindKey(root); err != nil {
			return Result{}, err
		}
	}

	base := root
	if !info.IsDir() {
		base = filepath.Dir(root)
	}
	res := Result{Out: opt.Out}
	if res.Out == "" {
		res.Out = base
	}
	for i, path := range paths {
		rel, err := filepath.Rel(base, target(path))
		if err != nil {
			return res, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return res, err
		}
		dst := filepath.Join(res.Out, rel)
		out, err := transform(dst, data, key)
		if err != nil {
			return res, fmt.Errorf("%s: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return res, err
		}
		if err := fsutil.WriteAtomic(dst, out); err != nil {
			return res, err
		}
		res.Files++
		if opt.Progress != nil {
			opt.Progress(i+1, len(paths), rel)
		}
	}
	if opt.Out == "" && info.IsDir() {
		res.System, err = setFlags(base, encrypted, key)
	}
	return res, err
}

// setFlags diz ao motor qual versão dos arquivos carregar.
func setFlags(root string, encrypted bool, key []byte) (string, error) {
	path := FindSystem(root)
	if path == "" {
		return "", nil
	}
	system, err := readSystem(path)
	if err != nil {
		return "", err
	}
	system.Set("hasEncryptedImages", encrypted)
	system.Set("hasEncryptedAudio", encrypted)
	if encrypted {
		system.Set("encryptionKey", hex.EncodeToString(key))
	}
	if err := fsutil.Backup(path); err != nil {
		return "", err
	}
	return path, fsutil.WriteAtomic(path, ojson.Marshal(system))
}

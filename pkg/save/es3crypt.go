package save

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	// ErrPassword indica um save que só abre com a senha: use OpenWithPassword.
	ErrPassword = errors.New("o save do Easy Save 3 parece criptografado com senha: informe a senha para abri-lo")
	// ErrWrongPassword não distingue a senha errada do dano no começo do arquivo,
	// porque o formato não tem nada que confirme a senha.
	ErrWrongPassword = errors.New("a senha está errada ou o começo do arquivo está danificado")

	errES3Damaged    = errors.New("a senha parece certa, mas o arquivo está danificado ou foi cortado")
	errES3Broken     = errors.New("o arquivo começa como JSON ou gzip, mas não se lê como um save do Easy Save 3: pode estar danificado ou ter sido cortado")
	errES3Unreadable = errors.New("o conteúdo não é JSON nem gzip: o arquivo não é um save do Easy Save 3, está danificado ou foi cortado")
	errES3Packed     = errors.New("o save do Easy Save 3 parece criptografado com senha: tire-o do pacote para abri-lo")
	errES3Import     = errors.New("este JSON saiu de um save com senha, e o import o gravaria sem ela, o que o jogo não leria: edite o próprio save")
	errImportTarget  = errors.New("o save no destino tem senha, e o import gravaria outro sem ela, o que o jogo não leria: escolha outro nome ou edite o próprio save")
)

// es3Lock é a cifra de um save: IV e AES-128-CBC com PKCS #7, com a chave tirada da
// senha por PBKDF2, que usa o próprio IV como sal.
type es3Lock struct {
	block cipher.Block
	iv    []byte
}

func newES3Lock(password string, iv []byte) (*es3Lock, error) {
	key, err := pbkdf2.Key(sha1.New, password, iv, 100, 16)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	return &es3Lock{block, iv}, err
}

// encrypt reaproveita o IV do arquivo aberto, para que um save sem edição saia
// idêntico. Em troca, quem tiver duas versões gravadas aqui vê, sem a senha, até
// que bloco elas são iguais.
func (l *es3Lock) encrypt(data []byte) []byte {
	n := aes.BlockSize - len(data)%aes.BlockSize
	out := slices.Concat(l.iv, data, bytes.Repeat([]byte{byte(n)}, n))
	body := out[aes.BlockSize:]
	cipher.NewCBCEncrypter(l.block, l.iv).CryptBlocks(body, body)
	return out
}

// decrypt devolve ok false, e o texto com o que sobrou no fim, se o preenchimento
// não for válido.
func (l *es3Lock) decrypt(body []byte) (text []byte, ok bool) {
	text = make([]byte, len(body))
	cipher.NewCBCDecrypter(l.block, l.iv).CryptBlocks(text, body)
	n := int(text[len(text)-1])
	if n < 1 || n > aes.BlockSize || !bytes.HasSuffix(text, bytes.Repeat([]byte{byte(n)}, n)) {
		return text, false
	}
	return text[:len(text)-n], true
}

var gzipHeader = []byte{0x1F, 0x8B, 8}

// es3Encrypted informa se data pode ser um save cifrado. O formato não tem
// assinatura: resta o que ele não é. Os cabeçalhos curtos de outros formatos, como o
// de dois bytes do zlib, ficam de fora, porque um IV sorteado pode repeti-los. O mesmo
// ocorre com {", mas um JSON danificado é mais comum que um IV em 33 mil.
func es3Encrypted(data []byte) bool {
	return len(data) >= 2*aes.BlockSize && len(data)%aes.BlockSize == 0 && !utf8.Valid(data) &&
		!es3Start(data) && !bytes.HasPrefix(data, []byte("PK\x03\x04"))
}

// IsES3Name informa se name é o de um save do Easy Save 3 ou de uma cópia .bak dele.
func IsES3Name(name string) bool {
	name = strings.ToLower(name)
	for strings.HasSuffix(name, ".bak") {
		name = strings.TrimSuffix(name, ".bak")
	}
	return strings.HasSuffix(name, ".es3")
}

// openLockedES3 abre um save cifrado, que dentro da cifra pode estar em gzip.
func openLockedES3(data []byte, password string) (Document, error) {
	lock, err := newES3Lock(password, bytes.Clone(data[:aes.BlockSize]))
	if err != nil {
		return nil, err
	}
	text, whole := lock.decrypt(data[aes.BlockSize:])
	if !es3Start(text) {
		return nil, ErrWrongPassword
	}
	if !whole {
		return nil, errES3Damaged
	}
	box := container{outer: "none"}
	if bytes.HasPrefix(text, gzipHeader) {
		r, err := gzip.NewReader(bytes.NewReader(text))
		// Ao contrário das outras camadas, o gzip precisa estar íntegro: aqui, o que
		// não se lê até o fim é dano, e não sobra deixada pelo jogo.
		text = readWhole(r, err, maxLayer+1)
		if len(text) > maxLayer {
			return nil, errTooLarge
		}
		box = box.add(layerNamed("gzip"), pad{})
	}
	// Um bloco danificado no meio de um texto não quebra o JSON, mas não é UTF-8.
	if len(text) == 0 || !utf8.Valid(text) {
		return nil, errES3Damaged
	}
	doc, err := openES3(text, box, ".es3")
	if err == errNotES3 {
		return nil, errES3Damaged
	}
	if err != nil {
		return nil, err
	}
	doc.(*es3Doc).lock = lock
	return doc, nil
}

// es3Start informa se o texto começa como um save sem cifra. Só o "{" não basta:
// uma senha errada em 256 o acerta.
func es3Start(text []byte) bool {
	if bytes.HasPrefix(text, gzipHeader) {
		return true
	}
	s := es3Scanner{data: bytes.TrimPrefix(text, []byte("\xEF\xBB\xBF"))}
	return s.next('{') && (s.next('"') || s.next('}'))
}

// CheckImportTarget recusa um destino .es3, ou a cópia .bak de um, que guarda um save
// com senha: o que o Import gera não a tem. Com outra extensão, nada diz que o arquivo
// é um save cifrado, e o destino é aceito.
func CheckImportTarget(path string) error {
	if _, err := Open(path); errors.Is(err, ErrPassword) {
		return errImportTarget
	}
	return nil
}

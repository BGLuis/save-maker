package save

import (
	"bytes"
	"compress/bzip2"
	"encoding/base64"
	"io"

	"github.com/andybalholm/brotli"
	bzip2w "github.com/dsnet/compress/bzip2"
	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
	"github.com/ulikunitz/xz"
	"github.com/ulikunitz/xz/lzma"
)

// readWhole exige o fluxo inteiro e íntegro, ao contrário de inflate: estes
// formatos se conferem sozinhos, e o que sobrasse depois deles seria perdido ao
// gravar.
func readWhole(r io.Reader, err error, limit int) []byte {
	if err != nil {
		return nil
	}
	out, err := io.ReadAll(io.LimitReader(r, int64(limit)))
	if err != nil {
		return nil
	}
	return out
}

// readUnsigned é readWhole para as camadas sem assinatura. Dados quaisquer também
// se expandem até o limite antes de dar erro, então chegar nele não prova nada.
func readUnsigned(r io.Reader, err error, limit int) []byte {
	out := readWhole(r, err, limit)
	if len(out) == limit {
		return nil
	}
	return out
}

func unzstd(data []byte, limit int) []byte {
	// O leitor também aceitaria quadros de metadados no início, que não voltariam.
	if !bytes.HasPrefix(data, []byte("\x28\xb5\x2f\xfd")) {
		return nil
	}
	r, err := zstd.NewReader(bytes.NewReader(data), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxLayer))
	if err != nil {
		return nil
	}
	defer r.Close()
	return readWhole(r, nil, limit)
}

func toZstd(data []byte) []byte { return zstd.EncodeTo(nil, data) }

func unlz4(data []byte, limit int) []byte {
	// O leitor também aceitaria o formato legado, que o jogo não receberia de volta.
	if !bytes.HasPrefix(data, []byte("\x04\x22\x4d\x18")) {
		return nil
	}
	return readWhole(lz4.NewReader(bytes.NewReader(data)), nil, limit)
}

func toLZ4(data []byte) []byte {
	var buf bytes.Buffer
	return deflate(&buf, lz4.NewWriter(&buf), data)
}

func unbzip2(data []byte, limit int) []byte {
	return readWhole(bzip2.NewReader(bytes.NewReader(data)), nil, limit)
}

func toBzip2(data []byte) []byte {
	var buf bytes.Buffer
	w, _ := bzip2w.NewWriter(&buf, nil)
	return deflate(&buf, w, data)
}

func unxz(data []byte, limit int) []byte {
	// A biblioteca toma por completo um arquivo cortado entre dois blocos: só o
	// rodapé, que pode vir seguido de zeros, mostra que ele acabou.
	if !bytes.HasSuffix(bytes.TrimRight(data, "\x00"), []byte("YZ")) {
		return nil
	}
	r, err := xz.ReaderConfig{DictCap: maxLayer}.NewReader(bytes.NewReader(data))
	return readWhole(r, err, limit)
}

func toXZ(data []byte) []byte {
	var buf bytes.Buffer
	w, _ := xz.NewWriter(&buf)
	return deflate(&buf, w, data)
}

func unlzma(data []byte, limit int) []byte {
	// Sem assinatura, só o cabeçalho que os compressores escrevem separa o LZMA de
	// dados quaisquer.
	if len(data) < lzma.HeaderLen || !lzma.ValidHeader(data[:lzma.HeaderLen]) {
		return nil
	}
	in := bytes.NewReader(data)
	r, err := lzma.ReaderConfig{DictCap: maxLayer}.NewReader(in)
	out := readUnsigned(r, err, limit)
	if in.Len() > 0 {
		return nil
	}
	return out
}

func toLZMA(data []byte) []byte {
	var buf bytes.Buffer
	// Nem todo leitor de LZMA aceita um fluxo que não declara o tamanho.
	w, _ := lzma.WriterConfig{SizeInHeader: true, Size: int64(len(data))}.NewWriter(&buf)
	return deflate(&buf, w, data)
}

func unbrotli(data []byte, limit int) []byte {
	return readUnsigned(brotli.NewReader(bytes.NewReader(data)), nil, limit)
}

func toBrotli(data []byte) []byte {
	var buf bytes.Buffer
	return deflate(&buf, brotli.NewWriter(&buf), data)
}

// O base64url só fica com o que o base64 comum recusa: sem "-", "_" nem falta de
// preenchimento, os dois são o mesmo texto.
func unbase64URL(data []byte, _ int) []byte {
	if !bytes.ContainsAny(data, "-_") {
		return nil
	}
	return decodeExact(base64.URLEncoding, data)
}

// Um texto que não precisa de preenchimento não diz se o jogo o usa: fica com o
// base64url, ou com o base64 se também não tiver "-" nem "_".
func unbase64URLNoPad(data []byte, _ int) []byte {
	if len(data)%4 == 0 {
		return nil
	}
	return decodeExact(base64.RawURLEncoding, data)
}

// decodeExact recusa o que o Go tolera e não voltaria igual, como quebras de linha
// no meio do texto.
func decodeExact(enc *base64.Encoding, data []byte) []byte {
	out, err := enc.DecodeString(string(data))
	if err != nil || !bytes.Equal(enc.AppendEncode(nil, out), data) {
		return nil
	}
	return out
}

func toBase64URL(data []byte) []byte { return base64.URLEncoding.AppendEncode(nil, data) }

func toBase64URLNoPad(data []byte) []byte { return base64.RawURLEncoding.AppendEncode(nil, data) }

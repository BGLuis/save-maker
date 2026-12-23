package save

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"slices"
	"strings"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/wolf"
)

// maxEntries limita os arquivos de um pacote, porque cada um é testado em todos
// os formatos.
const maxEntries = 1000

// pack é o ZIP ou TAR de onde o save foi tirado.
type pack struct {
	format string
	box    container // camadas em volta do pacote
	data   []byte
	entry  packEntry
	save   []byte // conteúdo do save quando o pacote foi aberto
}

// packEntry é um arquivo comum guardado em um pacote.
type packEntry struct {
	name string
	size uint64
	read func() ([]byte, error)
	// swap devolve o pacote com o conteúdo deste arquivo trocado.
	swap func(save []byte) ([]byte, error)
}

func (p *pack) String() string {
	return p.box.describe(fmt.Sprintf("%s %q", p.format, p.entry.name))
}

func (p *pack) replace(save []byte) []byte {
	if bytes.Equal(save, p.save) {
		return p.box.wrap(p.data)
	}
	out, err := p.entry.swap(save)
	if err != nil {
		// openArchive já refez o pacote uma vez, então isto não deve ocorrer; se
		// ocorrer, File.Save recusa gravar um arquivo vazio.
		return nil
	}
	return p.box.wrap(out)
}

// openArchive abre o único save de um ZIP ou TAR. ok é false se data não for um
// pacote. budget é o que ainda se pode descomprimir, somando todos os arquivos.
func openArchive(data []byte, box container, budget *int, db *gamedb.DB) (doc Document, ok bool, err error) {
	format, list := "ZIP", zipEntries
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) && !bytes.HasPrefix(data, []byte("PK\x05\x06")) {
		if _, err := tar.NewReader(bytes.NewReader(data)).Next(); err != nil {
			return nil, false, nil
		}
		format, list = "TAR", tarEntries
	}
	entries, err := list(data)
	if err != nil {
		return nil, true, fmt.Errorf("%s: %w", format, err)
	}
	if renPy(entries) {
		return nil, true, errRenPy
	}

	total := 0
	for _, e := range entries {
		if e.size > maxInflated {
			return nil, true, fmt.Errorf("%s, arquivo %q: %w", format, e.name, errTooLarge)
		}
		if e.size <= maxLayer {
			total += int(e.size)
		}
	}
	if total > *budget {
		return nil, true, fmt.Errorf("%s: %w", format, errTooLarge)
	}

	var names, saves, configs, problems []string
	var config Document
	for _, e := range entries {
		names = append(names, fmt.Sprintf("%q", e.name))
		d, err := openEntry(&pack{format: format, box: box, data: data, entry: e}, budget, db)
		if *budget < 0 {
			return nil, true, fmt.Errorf("%s: %w", format, errTooLarge)
		}
		switch {
		case err == nil && d.Engine() == engineGenericINI:
			config = d
			configs = append(configs, fmt.Sprintf("%q", e.name))
		case err == nil:
			doc = d
			saves = append(saves, fmt.Sprintf("%q", e.name))
		case !errors.Is(err, errNotJSON) && !errors.Is(err, wolf.ErrNotSave):
			problems = append(problems, fmt.Sprintf("%q: %v", e.name, err))
		}
	}
	// Um INI comum ao lado do save costuma ser a configuração do jogo.
	if len(saves) == 0 {
		doc, saves = config, configs
	}
	switch {
	case len(saves) == 1:
		return doc, true, nil
	case len(saves) > 1:
		return nil, true, fmt.Errorf("o %s tem mais de um save: %s; extraia o que quer editar e abra-o direto", format, listed(saves, ", "))
	case len(names) == 0:
		return nil, true, fmt.Errorf("o %s não guarda nenhum arquivo", format)
	case len(problems) > 0:
		return nil, true, fmt.Errorf("nenhum save pôde ser aberto neste %s: %s", format, listed(problems, "; "))
	}
	return nil, true, fmt.Errorf("nenhum arquivo deste %s foi reconhecido como save: %s", format, listed(names, ", "))
}

func openEntry(p *pack, budget *int, db *gamedb.DB) (Document, error) {
	if p.entry.size > maxLayer {
		return nil, errTooLarge
	}
	*budget -= int(p.entry.size)
	var err error
	if p.save, err = p.entry.read(); err != nil {
		return nil, err
	}
	// O formato pode editar os bytes que recebe, e replace compara com os originais.
	doc, err := decode(p.entry.name, bytes.Clone(p.save), p, budget, db)
	if err != nil {
		return nil, err
	}
	// Um pacote que não pode ser refeito precisa falhar aqui, e não depois das
	// edições.
	if _, err := p.entry.swap(p.save); err != nil {
		return nil, fmt.Errorf("o pacote não pode ser regravado: %w", err)
	}
	return doc, nil
}

func listed(items []string, sep string) string {
	const most = 10
	if len(items) <= most {
		return strings.Join(items, sep)
	}
	return fmt.Sprintf("%s e mais %d", strings.Join(items[:most], sep), len(items)-most)
}

var errRenPy = errors.New("é um save do Ren'Py, que ainda não é suportado")

// renPy evita abrir como save o JSON desse formato, que só guarda metadados: o
// progresso do jogo fica em log, um pickle do Python.
func renPy(entries []packEntry) bool {
	has := func(name string) bool {
		return slices.ContainsFunc(entries, func(e packEntry) bool { return e.name == name })
	}
	return has("renpy_version") && has("log")
}

var errTooManyEntries = fmt.Errorf("o pacote tem mais de %d arquivos; extraia o save e abra-o direto", maxEntries)

func damaged(err error) error { return fmt.Errorf("o pacote está danificado: %w", err) }

func zipEntries(data []byte) ([]packEntry, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, damaged(err)
	}
	if len(r.File) > maxEntries {
		return nil, errTooManyEntries
	}
	var out []packEntry
	left := uint64(len(data))
	for i, f := range r.File {
		// Entradas que apontam para os mesmos bytes fariam o pacote regravado
		// crescer sem limite.
		if f.CompressedSize64 > left {
			return nil, damaged(errors.New("os arquivos ocupam mais do que o tamanho dele"))
		}
		left -= f.CompressedSize64
		if !f.Mode().IsRegular() {
			continue
		}
		out = append(out, packEntry{
			name: f.Name, size: f.UncompressedSize64,
			read: func() ([]byte, error) { return readZip(f) },
			swap: func(save []byte) ([]byte, error) { return swapZip(r, i, save) },
		})
	}
	return out, nil
}

func readZip(f *zip.File) ([]byte, error) {
	const encrypted = 1
	if f.Flags&encrypted != 0 {
		return nil, errors.New("protegido por senha; extraia o arquivo e abra-o direto")
	}
	r, err := f.Open()
	if errors.Is(err, zip.ErrAlgorithm) {
		return nil, fmt.Errorf("método de compressão %d do ZIP não suportado", f.Method)
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// swapZip copia os outros arquivos sem os descomprimir.
func swapZip(r *zip.Reader, target int, save []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for i, f := range r.File {
		const dataDescriptor = 8
		h := f.FileHeader
		var body io.Reader
		switch {
		case i == target:
			packed := save
			if h.Method == zip.Deflate {
				packed = toFlate(save)
			}
			h.CRC32 = crc32.ChecksumIEEE(save)
			h.CompressedSize64, h.UncompressedSize64 = uint64(len(packed)), uint64(len(save))
			body = bytes.NewReader(packed)
		case f.Mode().IsDir() && f.UncompressedSize64 == 0:
			// O Java grava as pastas como um fluxo deflate vazio, que o
			// archive/zip lê mas se recusa a copiar.
			h.Method, h.Flags = zip.Store, h.Flags&^dataDescriptor
			h.CRC32, h.CompressedSize64 = 0, 0
			body = bytes.NewReader(nil)
		default:
			var err error
			if body, err = f.OpenRaw(); err != nil {
				return nil, err
			}
		}
		fw, err := w.CreateRaw(&h)
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(fw, body); err != nil {
			return nil, err
		}
	}
	if err := w.SetComment(r.Comment); err != nil {
		return nil, err
	}
	err := w.Close()
	return buf.Bytes(), err
}

const tarBlock = 512

func tarEntries(data []byte) ([]packEntry, error) {
	src := bytes.NewReader(data)
	r := tar.NewReader(src)
	var out []packEntry
	for n := 0; ; n++ {
		h, err := r.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, damaged(err)
		}
		if n == maxEntries {
			return nil, errTooManyEntries
		}
		sparse := h.Typeflag == tar.TypeGNUSparse
		for key := range h.PAXRecords {
			sparse = sparse || strings.HasPrefix(key, "GNU.sparse.")
		}
		if h.Typeflag != tar.TypeReg && !sparse {
			continue
		}
		// Fora dos arquivos esparsos, Next para logo após o cabeçalho.
		start := len(data) - src.Len()
		_, paxSize := h.PAXRecords["size"]
		out = append(out, packEntry{
			name: h.Name, size: uint64(h.Size),
			read: func() ([]byte, error) {
				if sparse || paxSize {
					return nil, errors.New("tipo de arquivo do TAR não suportado; extraia-o e abra-o direto")
				}
				if h.Size > int64(len(data)-start) {
					return nil, io.ErrUnexpectedEOF
				}
				end := start + int(h.Size)
				return data[start:end:end], nil
			},
			swap: func(save []byte) ([]byte, error) { return swapTar(data, start, int(h.Size), save), nil },
		})
	}
}

// swapTar troca só os bytes do arquivo que começa em start e, no cabeçalho dele,
// o tamanho e a soma de verificação. O tar.Writer não serve aqui: normaliza os
// cabeçalhos e não grava arquivos esparsos.
func swapTar(data []byte, start, size int, save []byte) []byte {
	padding := func(n int) int { return -n & (tarBlock - 1) }
	header := slices.Clone(data[start-tarBlock : start])
	copy(header[124:136], fmt.Sprintf("%011o\x00", len(save)))
	copy(header[148:156], "        ")
	sum := 0
	for _, b := range header {
		sum += int(b)
	}
	copy(header[148:156], fmt.Sprintf("%06o\x00 ", sum))
	end := min(len(data), start+size+padding(size))
	return slices.Concat(data[:start-tarBlock], header, save, make([]byte, padding(len(save))), data[end:])
}

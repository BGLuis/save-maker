// Package ini acha as seções, as chaves e o lugar dos valores em um arquivo INI.
// O que há em cada valor depende do motor que gravou o arquivo, e quem chama diz
// onde ele termina.
package ini

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
)

// Entry é uma linha chave=valor. Section e Key vêm como estão no arquivo, com as
// aspas e os escapes; Section é vazia antes da primeira seção.
type Entry struct {
	Section, Key string
	Start, End   int // posição do valor nos dados
}

// Parse lista as chaves na ordem do arquivo. comments são os caracteres que começam
// um comentário. value recebe a posição do primeiro caractere do valor, que pode
// ocupar várias linhas, e devolve a do fim. Linhas que não são seção, chave ou
// comentário são um erro: o arquivo não é um INI.
func Parse(data []byte, comments string, value func(start int) (end int, err error)) ([]Entry, error) {
	var out []Entry
	section, pos := "", 0
	fail := func(err error) ([]Entry, error) {
		return nil, fmt.Errorf("linha %d: %w", 1+bytes.Count(data[:pos], []byte("\n")), err)
	}
	for {
		for pos < len(data) && (isBlank(data[pos]) || data[pos] == '\n') {
			pos++
		}
		if pos == len(data) {
			return out, nil
		}
		switch {
		case strings.IndexByte(comments, data[pos]) >= 0:
			pos = lineEnd(data, pos)
			continue
		case data[pos] == '[':
			end := closing(data[:lineEnd(data, pos)], pos+1, ']')
			if end < 0 {
				return fail(errors.New("seção sem ]"))
			}
			if section = trim(data[pos+1 : end]); section == "" {
				return fail(errors.New("seção sem nome"))
			}
			pos = end + 1
		default:
			end := pos
			if data[pos] == '"' {
				if end = closing(data, pos+1, '"'); end < 0 {
					return fail(errors.New("chave sem o fecha aspas"))
				}
			}
			n := bytes.IndexAny(data[end:lineEnd(data, end)], "=;")
			if n < 0 || data[end+n] == ';' {
				return fail(errors.New("chave sem ="))
			}
			if end > pos && trim(data[end+1:end+n]) != "" {
				return fail(errors.New("texto depois das aspas da chave"))
			}
			e := Entry{Section: section, Key: trim(data[pos : end+n])}
			if e.Key == "" {
				return fail(errors.New("valor sem chave"))
			}
			for pos = end + n + 1; pos < len(data) && isBlank(data[pos]); {
				pos++
			}
			var err error
			e.Start = pos
			if e.End, err = value(pos); err != nil {
				return fail(err)
			}
			out, pos = append(out, e), e.End
		}
		for pos < len(data) && isBlank(data[pos]) {
			pos++
		}
		if pos < len(data) && data[pos] != '\n' && strings.IndexByte(comments, data[pos]) < 0 {
			return fail(errors.New("texto depois do fim do valor ou da seção"))
		}
	}
}

const blanks = " \t\r"

func isBlank(b byte) bool { return strings.IndexByte(blanks, b) >= 0 }

func trim(data []byte) string { return strings.Trim(string(data), blanks) }

func lineEnd(data []byte, pos int) int {
	if n := bytes.IndexByte(data[pos:], '\n'); n >= 0 {
		return pos + n
	}
	return len(data)
}

// closing acha o primeiro b que não vem depois de uma barra invertida.
func closing(data []byte, pos int, b byte) int {
	for ; pos < len(data); pos++ {
		switch data[pos] {
		case '\\':
			pos++
		case b:
			return pos
		}
	}
	return -1
}

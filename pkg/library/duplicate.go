package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// directSlots são os formatos em que o jogo lista os saves olhando a pasta, e
// quantos slots ele mostra. O MV e o MZ listam pelo global, e dos outros não se
// sabe: neles um arquivo novo é só uma cópia.
var directSlots = map[string]int{".rvdata2": 16, ".rvdata": 4, ".rxdata": 4, ".lsd": 15}

var (
	numbered   = regexp.MustCompile(`(?i)^(save)(\d+)$`)
	copySuffix = regexp.MustCompile(`\.\d+$`)
)

// IsCopy informa se o nome é o de uma cópia feita por Duplicate, como
// file2.1.rpgsave.
func IsCopy(name string) bool {
	return copySuffix.MatchString(strings.TrimSuffix(name, filepath.Ext(name)))
}

// DuplicatesAsSlot informa se o jogo mostraria a cópia de name como um slot novo,
// havendo um número livre.
func DuplicatesAsSlot(name string) bool {
	ext := filepath.Ext(name)
	return directSlots[strings.ToLower(ext)] > 0 && numbered.MatchString(copySuffix.ReplaceAllString(strings.TrimSuffix(name, ext), ""))
}

// Duplicate copia o save para um nome livre ao lado dele, que Slots reconhece,
// sem sobrescrever nada. slot informa se o jogo o mostra como um slot novo.
func Duplicate(path string) (dst string, slot bool, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	dir, name := filepath.Split(path)
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", false, err
	}
	// O jogo pode rodar num sistema que não diferencia maiúsculas. Um .bak que
	// sobrou de um slot apagado faria a cópia parecer já editada.
	taken := map[string]bool{}
	for _, e := range entries {
		taken[strings.TrimSuffix(strings.ToLower(e.Name()), ".bak")] = true
	}
	ext := filepath.Ext(name)
	stem := copySuffix.ReplaceAllString(strings.TrimSuffix(name, ext), "")
	var candidates []string
	slots := 0
	if DuplicatesAsSlot(name) {
		m := numbered.FindStringSubmatch(stem)
		for n := 1; n <= directSlots[strings.ToLower(ext)]; n++ {
			candidates = append(candidates, fmt.Sprintf("%s%0*d%s", m[1], len(m[2]), n, ext))
		}
		slots = len(candidates)
	}
	for n := 1; n < 1000; n++ {
		candidates = append(candidates, stem+"."+strconv.Itoa(n)+ext)
	}
	for i, c := range candidates {
		if taken[strings.ToLower(c)] {
			continue
		}
		dst = dir + c
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", false, err
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			// Só o que acabou de ser criado aqui é apagado.
			return "", false, errors.Join(err, os.Remove(dst))
		}
		return dst, i < slots, nil
	}
	return "", false, errors.New("não há nome livre para a cópia")
}

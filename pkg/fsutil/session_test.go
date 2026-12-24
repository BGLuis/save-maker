package fsutil

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func put(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func link(t *testing.T, make func(from, to string) error, from, to string) {
	t.Helper()
	if err := make(from, to); err != nil {
		t.Skip(err)
	}
}

func holds(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		body, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		got[e.Name()] = string(body)
	}
	if !maps.Equal(got, want) {
		t.Errorf("ficou %v, esperava %v", got, want)
	}
}

func (s *Session) must(t *testing.T, path, body, backup string) {
	t.Helper()
	if got, err := s.Write(path, []byte(body)); err != nil || got != backup {
		t.Errorf("gravar %s: cópia %q, %v; esperava %q", body, got, err, backup)
	}
}

// O disco pode encher entre a cópia e a gravação. Tentar de novo não pode empilhar
// cópias, e a que existe ainda guarda o conteúdo trocado.
func TestSessionRetryUsesTheSameCopy(t *testing.T) {
	dir := t.TempDir()
	opened := put(t, filepath.Join(dir, "a.json.bak"), "original")
	path := put(t, filepath.Join(dir, "a.json"), "estragado")
	var s Session
	s.Keep(opened)
	for range 3 {
		if _, _, err := s.target(path); err != nil {
			t.Fatal(err)
		}
	}
	s.must(t, path, "novo", path+".bak.bak")
	s.must(t, path, "mais novo", "")
	holds(t, dir, map[string]string{"a.json": "mais novo", "a.json.bak": "original", "a.json.bak.bak": "estragado"})
}

// Um link no lugar do .bak apontaria para o save editado, e não para o original.
func TestSessionReplacesALinkInPlaceOfTheCopy(t *testing.T) {
	for name, make := range map[string]func(from, to string) error{"simbólico": os.Symlink, "rígido": os.Link} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := put(t, filepath.Join(dir, "a.json"), "original")
			link(t, make, path, path+".bak")
			var s Session
			s.Keep(path)
			s.must(t, path, "um", path+".bak")
			s.must(t, path, "dois", "")
			holds(t, dir, map[string]string{"a.json": "dois", "a.json.bak": "original"})
		})
	}
}

// Gravar pelo link troca só o link: o save apontado e a cópia dele ficam como estão.
func TestSessionTreatsALinkAsAnotherFile(t *testing.T) {
	dir := t.TempDir()
	path := put(t, filepath.Join(dir, "a.json"), "original")
	short := filepath.Join(dir, "b.json")
	link(t, os.Symlink, path, short)
	link(t, os.Symlink, path, short+".bak")
	var s Session
	s.Keep(path)
	s.must(t, path, "um", path+".bak")
	s.must(t, short, "dois", short+".bak")
	holds(t, dir, map[string]string{"a.json": "um", "a.json.bak": "original", "b.json": "dois", "b.json.bak": "um"})
}

// A cópia feita agora também pode estar no nome da próxima.
func TestSessionKeepsItsOwnCopies(t *testing.T) {
	dir := t.TempDir()
	path := put(t, filepath.Join(dir, "a.json"), "estragado")
	opened := put(t, path+".bak", "original")
	var s Session
	s.Keep(opened)
	s.must(t, path, "um", path+".bak.bak")
	s.must(t, opened, "dois", path+".bak.bak.bak")
	holds(t, dir, map[string]string{"a.json": "um", "a.json.bak": "dois", "a.json.bak.bak": "estragado", "a.json.bak.bak.bak": "original"})
}

func TestSessionKeepsACopyOpenedByAnotherPath(t *testing.T) {
	for name, via := range map[string]func(t *testing.T, dir string) string{
		"link para o arquivo": func(t *testing.T, dir string) string {
			to := filepath.Join(t.TempDir(), "atalho")
			link(t, os.Symlink, filepath.Join(dir, "a.json.bak"), to)
			return to
		},
		"link para a pasta": func(t *testing.T, dir string) string {
			to := filepath.Join(t.TempDir(), "atalho")
			link(t, os.Symlink, dir, to)
			return filepath.Join(to, "a.json.bak")
		},
		"relativo": func(t *testing.T, dir string) string {
			t.Chdir(dir)
			return "a.json.bak"
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := put(t, filepath.Join(dir, "a.json"), "estragado")
			put(t, path+".bak", "original")
			var s Session
			s.Keep(via(t, dir))
			s.must(t, path, "novo", path+".bak.bak")
			holds(t, dir, map[string]string{"a.json": "novo", "a.json.bak": "original", "a.json.bak.bak": "estragado"})
		})
	}
}

// O mesmo destino por outro caminho não é um destino novo.
func TestSessionKnowsTheTargetByAnotherPath(t *testing.T) {
	dir := t.TempDir()
	path := put(t, filepath.Join(dir, "a.json"), "original")
	short := filepath.Join(t.TempDir(), "atalho")
	link(t, os.Symlink, dir, short)
	var s Session
	s.must(t, path, "um", path+".bak")
	s.must(t, filepath.Join(short, "a.json"), "dois", "")
	holds(t, dir, map[string]string{"a.json": "dois", "a.json.bak": "original"})
}

// O jogo pode gravar no meio da sessão: o progresso dele ganha uma cópia, e o .bak
// continua com o original.
func TestSessionCopiesWhatAnotherProgramWrote(t *testing.T) {
	for name, between := range map[string]bool{"no mesmo arquivo": false, "depois de ir a outro": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := put(t, filepath.Join(dir, "a.json"), "original")
			want := map[string]string{"a.json": "quatro", "a.json.bak": "original", "a.json.bak.bak": "do jogo"}
			var s Session
			s.Keep(path)
			s.must(t, path, "um", path+".bak")
			if between {
				s.must(t, filepath.Join(dir, "b.json"), "dois", "")
				want["b.json"] = "dois"
			}
			put(t, path, "do jogo")
			s.must(t, path, "três", path+".bak.bak")
			s.must(t, path, "quatro", "")
			holds(t, dir, want)
		})
	}
}

func TestSessionRetryAfterAnotherProgramWrote(t *testing.T) {
	for name, c := range map[string]struct {
		before, backup string
		want           map[string]string
	}{
		"destino que existia": {"original", ".bak.bak", map[string]string{"a.json": "novo", "a.json.bak": "original", "a.json.bak.bak": "do jogo"}},
		"destino novo":        {"", ".bak", map[string]string{"a.json": "novo", "a.json.bak": "do jogo"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "a.json")
			if c.before != "" {
				put(t, path, c.before)
			}
			var s Session
			if _, _, err := s.target(path); err != nil {
				t.Fatal(err)
			}
			put(t, path, "do jogo")
			s.must(t, path, "novo", path+c.backup)
			holds(t, dir, c.want)
		})
	}
}

// Se antes da nova tentativa o destino sumiu, ou voltou ao que a sessão gravou, a cópia
// da tentativa que falhou não é do conteúdo trocado.
func TestSessionRetryWithNothingToCopy(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "original")
	var s Session
	s.must(t, path, "um", path+".bak")
	for _, change := range []func(){func() { os.Remove(path) }, func() { put(t, path, "um") }} {
		put(t, path, "do jogo")
		if _, _, err := s.target(path); err != nil {
			t.Fatal(err)
		}
		change()
		s.must(t, path, "um", "")
	}
}

func TestSessionRetryThroughALink(t *testing.T) {
	dir := t.TempDir()
	path, short := put(t, filepath.Join(dir, "a.json"), "original"), filepath.Join(dir, "b.json")
	link(t, os.Symlink, path, short)
	var s Session
	if _, _, err := s.target(short); err != nil {
		t.Fatal(err)
	}
	s.must(t, short, "novo", short+".bak")
	holds(t, dir, map[string]string{"a.json": "original", "b.json": "novo", "b.json.bak": "original"})
}

// A cópia troca o link por onde o arquivo foi aberto, e ele continua protegido.
func TestSessionKeepsTheFileBehindAReplacedLink(t *testing.T) {
	dir := t.TempDir()
	path, other := put(t, filepath.Join(dir, "a.json"), "a"), put(t, filepath.Join(dir, "x.json"), "x")
	opened := put(t, other+".bak", "original")
	link(t, os.Symlink, opened, path+".bak")
	var s Session
	s.Keep(path + ".bak")
	s.must(t, path, "um", path+".bak")
	s.must(t, other, "dois", other+".bak.bak")
	holds(t, dir, map[string]string{"a.json": "um", "a.json.bak": "a", "x.json": "dois", "x.json.bak": "original", "x.json.bak.bak": "x"})
}

func TestSessionSkipsABrokenLinkInTheNextName(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "estragado")
	opened := put(t, path+".bak", "original")
	link(t, os.Symlink, path+".falta", path+".bak.bak")
	var s Session
	s.Keep(opened)
	s.must(t, path, "novo", path+".bak.bak.bak")
}

// A cópia de uma gravação que falhou só serve enquanto guardar o mesmo conteúdo.
func TestSessionRetryAfterTheCopyWasReplaced(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "original")
	var s Session
	if _, _, err := s.target(path); err != nil {
		t.Fatal(err)
	}
	put(t, path+".bak", "do jogo")
	s.must(t, path, "novo", path+".bak.bak")
	holds(t, filepath.Dir(path), map[string]string{"a.json": "novo", "a.json.bak": "do jogo", "a.json.bak.bak": "original"})
}

// Quem desfaz a edição copiando o .bak de volta não ganha mais uma cópia a cada vez.
func TestSessionReusesTheCopyOfARestoredFile(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "original")
	var s Session
	for range 3 {
		s.must(t, path, "um", path+".bak")
		s.must(t, path, "dois", "")
		put(t, path, "original")
	}
	holds(t, filepath.Dir(path), map[string]string{"a.json": "original", "a.json.bak": "original"})
}

// Lido pelo link, o save parece igual à cópia, que não existe mais.
func TestSessionRetryAfterALinkReplacedTheCopy(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "original")
	var s Session
	if _, _, err := s.target(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".bak"); err != nil {
		t.Fatal(err)
	}
	link(t, os.Symlink, path, path+".bak")
	s.must(t, path, "novo", path+".bak")
	holds(t, filepath.Dir(path), map[string]string{"a.json": "novo", "a.json.bak": "original"})
}

func TestSessionLeavesAnUnreadableFileAlone(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "original")
	put(t, path+".bak", "antigo")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("este usuário ou sistema lê o arquivo mesmo assim")
	}
	var s Session
	if _, err := s.Write(path, []byte("novo")); err == nil {
		t.Error("trocou um arquivo que não pôde copiar")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	holds(t, filepath.Dir(path), map[string]string{"a.json": "original", "a.json.bak": "antigo"})
}

// Com um link no lugar do save, gravar no .bak trocaria a única cópia do original.
func TestSessionDoesNotReuseTheFileBeingReplaced(t *testing.T) {
	path := put(t, filepath.Join(t.TempDir(), "a.json"), "original")
	var s Session
	s.must(t, path, "um", path+".bak")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	link(t, os.Symlink, path+".bak", path)
	s.must(t, path+".bak", "dois", path+".bak.bak")
	holds(t, filepath.Dir(path), map[string]string{"a.json": "dois", "a.json.bak": "dois", "a.json.bak.bak": "original"})
}

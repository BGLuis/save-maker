package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = "../../tests/fixtures/file2.rpgsave"

func exec(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(args, &out, &out)
	return code, out.String()
}

func TestExportThenImport(t *testing.T) {
	dir := t.TempDir()
	js, sv := filepath.Join(dir, "a.json"), filepath.Join(dir, "file1.rpgsave")
	if code, out := exec(t, "export", fixture, js); code != 0 {
		t.Fatal(out)
	}
	if code, out := exec(t, "import", js, sv); code != 0 {
		t.Fatal(out)
	}
	want, _ := os.ReadFile(fixture)
	got, _ := os.ReadFile(sv)
	if !bytes.Equal(bytes.TrimSpace(want), got) {
		t.Error("ida e volta alterou o save")
	}
}

func TestExitCodes(t *testing.T) {
	for want, args := range map[int][]string{0: {"help"}, 1: {"export", "não-existe.rpgsave"}, 2: {"decrypt", "--nada"}} {
		if code, out := exec(t, args...); code != want {
			t.Errorf("%v: saída %d, esperava %d (%s)", args, code, want, out)
		}
	}
	if code, out := exec(t, "decrpyt", "x"); code == 0 || !strings.Contains(out, "argumentos") {
		t.Errorf("comando errado: %d %s", code, out)
	}
}

func TestFlagsAfterThePath(t *testing.T) {
	o, err := parseCrypt("decrypt", []string{"jogo", "--key", strings.Repeat("0f", 16), "--in-place"}, "_x", nil)
	if err != nil || o.Out != "" || len(o.Key) != 16 || filepath.Base(o.path) != "jogo" {
		t.Errorf("%+v %v", o, err)
	}
	if _, err := parseCrypt("decrypt", []string{"jogo", "--in-place", "-o", "x"}, "_x", nil); err == nil {
		t.Error("--in-place e --out se contradizem")
	}
}

func TestInterfaceChoice(t *testing.T) {
	for _, c := range []struct {
		args     []string
		terminal bool
		gui      bool
	}{
		{nil, true, false}, {nil, false, true}, {[]string{fixture}, false, true}, {[]string{fixture}, true, false},
		{[]string{"--gui"}, true, true}, {[]string{"--interactive", fixture}, false, false}, {[]string{"gui", fixture}, true, true},
	} {
		if o, err := resolveUI(c.args, c.terminal); err != nil || o.gui != c.gui {
			t.Errorf("%v (terminal %v): %+v %v", c.args, c.terminal, o, err)
		}
	}
}

func TestNativeFlag(t *testing.T) {
	for _, c := range []struct {
		args   []string
		native bool
	}{{[]string{"--native"}, true}, {[]string{fixture, "--native"}, true}, {[]string{"--gui"}, false}, {nil, false}} {
		o, err := resolveUI(c.args, true)
		if err != nil || o.native != c.native || c.native && !o.gui {
			t.Errorf("%v: %+v %v", c.args, o, err)
		}
	}
}

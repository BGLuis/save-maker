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
		{[]string{"--native", fixture}, true, true},
	} {
		if o, err := resolveUI(c.args, c.terminal); err != nil || o.gui != c.gui {
			t.Errorf("%v (terminal %v): %+v %v", c.args, c.terminal, o, err)
		}
	}
}

func TestExportReadsThePasswordFromTheEnvironment(t *testing.T) {
	const locked, password = "../../pkg/save/testdata/easysave-senha.es3", "teste-çã-7f3a" // inventada
	js := filepath.Join(t.TempDir(), "a.json")
	refused := func(when, want string) {
		t.Helper()
		code, out := exec(t, "export", locked, js)
		if code != 1 || !strings.Contains(out, want) || strings.Contains(out, os.Getenv(passwordEnv)) && os.Getenv(passwordEnv) != "" {
			t.Errorf("%s: %d %s", when, code, out)
		}
		if _, err := os.Stat(js); err == nil {
			t.Errorf("%s: gravou o JSON", when)
		}
	}
	t.Setenv(passwordEnv, "")
	refused("sem senha nem terminal", passwordEnv)
	t.Setenv(passwordEnv, "não é esta")
	refused("senha errada", "a senha está errada")

	t.Setenv(passwordEnv, password)
	code, out := exec(t, "export", locked, js)
	if code != 0 {
		t.Fatal(out)
	}
	data, err := os.ReadFile(js)
	if err != nil || !bytes.Contains(data, []byte("playerName")) {
		t.Errorf("JSON exportado: %v %s", err, data)
	}
	if bytes.Contains(data, []byte(password)) || strings.Contains(out, password) {
		t.Error("a senha aparece no JSON ou na saída")
	}

	dst := filepath.Join(t.TempDir(), "SaveFile.es3")
	if code, out := exec(t, "import", js, dst); code != 1 || !strings.Contains(out, "senha") {
		t.Errorf("import sem cifra: %d %s", code, out)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("import gravou um save sem cifra")
	}
}

// Um JSON sem cifra não pode tomar, sem aviso, o lugar de um save com senha.
func TestImportKeepsALockedSave(t *testing.T) {
	js, dst := filepath.Join(t.TempDir(), "a.json"), filepath.Join(t.TempDir(), "SaveFile.es3")
	locked, err := os.ReadFile("../../pkg/save/testdata/easysave-senha.es3")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dst, locked, 0o644)
	if code, out := exec(t, "export", "../../pkg/save/testdata/easysave.es3", js); code != 0 {
		t.Fatal(out)
	}
	if code, out := exec(t, "import", js, dst); code != 1 || !strings.Contains(out, "tem senha") {
		t.Errorf("%d %s", code, out)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, locked) {
		t.Error("o save com senha foi trocado")
	}
}

// O backup do destino não pode passar por cima do próprio arquivo importado.
func TestImportKeepsItsSource(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.json")
	os.WriteFile(dst+".bak", []byte(`{"gold": 250}`), 0o644)
	os.WriteFile(dst, []byte(`{"gold": 1}`), 0o644)
	if code, out := exec(t, "import", dst+".bak", dst, "--compression", "none"); code != 0 {
		t.Fatal(out)
	}
	for path, want := range map[string]string{dst: `{"gold":250}`, dst + ".bak": `{"gold": 250}`, dst + ".bak.bak": `{"gold": 1}`} {
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s: %s", filepath.Base(path), got)
		}
	}
}

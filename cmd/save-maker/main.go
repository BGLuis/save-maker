// Command save-maker reúne ferramentas para RPG Maker: edita saves, desempacota
// jogos e decifra imagens e áudios.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/fsutil"
	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/save"
	"github.com/BGLuis/save-maker/pkg/ui/native"
	"github.com/BGLuis/save-maker/pkg/ui/tui"
	"github.com/BGLuis/save-maker/pkg/unpack"
	"github.com/charmbracelet/x/term"
	"github.com/mattn/go-isatty"
)

var (
	version = "0.1.0-dev"
	commit  = "none"
	date    = "unknown"
)

const usage = `Save Maker — ferramentas para RPG Maker

Uso:
  save-maker [--gui | --tui] [save ou pasta do jogo]
  save-maker <comando> [opções]

Sem opções abre no terminal; fora de um terminal, abre a janela.

Comandos:
  info <jogo>                 Mostra motor, empacotamento, criptografia e próximos passos
  unpack <pacote|jogo>        Extrai .rgssad, .rgss2a, .rgss3a, .wolf e .exe do Enigma Virtual Box
      -o, --out <pasta>         Destino (padrão: <nome>_extraido ao lado do pacote)
  decrypt <jogo|arquivo>      Decifra imagens e áudios do RPG Maker MV/MZ
      -o, --out <pasta>         Destino (padrão: <nome>_decifrado ao lado da origem)
      --in-place                Grava dentro do jogo, mantém os cifrados e ajusta System.json
      --key <hex>               Chave, se não estiver em System.json
  encrypt <jogo|arquivo>      Cifra de volta; mesmas opções de decrypt
      --mz                      Usa as extensões do MZ (detectado em pastas de jogo)
  export <save> [saida.json]  Converte um save em JSON legível
  import <json> <save>        Converte o JSON exportado de MV/MZ em save
      --compression <nome>      Troca a compressão (ex.: none+lzstring, zlib-utf8)
  version, help

Para um save do Easy Save 3 com senha, export a pede no terminal, sem mostrá-la, ou
a lê da variável de ambiente ` + passwordEnv + `.
`

// passwordEnv guarda a senha do save quando não há terminal. Uma opção na linha de
// comando a deixaria no histórico e na lista de processos.
const passwordEnv = "SAVE_MAKER_PASSWORD"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

type command func(args []string, out io.Writer) error

var commands = map[string]command{
	"info": runInfo, "unpack": runUnpack, "decrypt": runDecrypt, "encrypt": runEncrypt,
	"export": runExport, "import": runImport,
}

var errUsage = errors.New("argumentos inválidos; veja save-maker help")

func run(args []string, out, errOut io.Writer) int {
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	switch name {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintf(out, "Save Maker v%s (commit: %s, data: %s)\n", version, commit, date)
		return 0
	}
	var err error
	if cmd, ok := commands[name]; ok {
		err = cmd(args[1:], out)
	} else {
		err = runUI(args)
	}
	if err == nil {
		return 0
	}
	lines := strings.Split(err.Error(), "\n")
	for i, l := range lines {
		lines[i] = library.Printable(l)
	}
	message := strings.Join(lines, "\n")
	if errors.Is(err, errUsage) {
		fmt.Fprintln(errOut, message)
		return 2
	}
	fmt.Fprintln(errOut, "erro:", message)
	return 1
}

// parse aceita opções antes e depois dos argumentos posicionais.
func parse(fs *flag.FlagSet, args []string, minArgs, maxArgs int) ([]string, error) {
	fs.SetOutput(io.Discard)
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("%w (%v)", errUsage, err)
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(positional) < minArgs || len(positional) > maxArgs {
		return nil, errUsage
	}
	return positional, nil
}

type uiOptions struct {
	gui  bool
	path string
}

func resolveUI(args []string, terminal bool) (uiOptions, error) {
	fs := flag.NewFlagSet("save-maker", flag.ContinueOnError)
	var gui, tui bool
	fs.BoolVar(&gui, "gui", false, "")
	fs.BoolVar(&tui, "tui", false, "")
	// Nome da opção enquanto a janela era experimental.
	fs.BoolVar(&gui, "native", false, "")
	// Nome da opção na versão em Python, usado pelos atalhos já instalados.
	fs.BoolVar(&tui, "interactive", false, "")
	if len(args) > 0 && (args[0] == "gui" || args[0] == "tui") {
		args = append([]string{"--" + args[0]}, args[1:]...)
	}
	paths, err := parse(fs, args, 0, 1)
	if err != nil {
		return uiOptions{}, err
	}
	o := uiOptions{gui: gui || !tui && !terminal}
	if len(paths) > 0 {
		o.path = paths[0]
		if _, err := os.Stat(o.path); err != nil {
			return o, fmt.Errorf("%q não é um comando nem um arquivo existente; veja save-maker help", o.path)
		}
	}
	return o, nil
}

func runUI(args []string) error {
	terminal := isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd())
	o, err := resolveUI(args, terminal)
	if err != nil {
		return err
	}
	path, err := library.DefaultPath()
	if err != nil {
		return err
	}
	lib, err := library.Load(path)
	if err != nil {
		return err
	}
	if o.gui {
		return native.Run(lib, o.path)
	}
	return tui.Run(lib, o.path)
}

func runInfo(args []string, out io.Writer) error {
	paths, err := parse(flag.NewFlagSet("info", flag.ContinueOnError), args, 1, 1)
	if err != nil {
		return err
	}
	info, err := gameinfo.Inspect(paths[0])
	if err != nil {
		return err
	}
	engine := info.Engine
	if engine == "" {
		engine = "não reconhecido"
	}
	fmt.Fprintf(out, "Jogo:    %s\nPasta:   %s\nMotor:   %s\nCifrados: %d (imagens e áudios)\nSaves:   %d\n",
		library.Printable(info.Title), library.Printable(info.Root), engine, info.Encrypted, info.Saves)
	for _, a := range info.Archives {
		fmt.Fprintf(out, "Pacote:  %s (%s)\n", library.Printable(a.Path), a.Kind)
	}
	if len(info.Steps) > 0 {
		fmt.Fprintln(out, "\nPróximos passos:")
		for _, s := range info.Steps {
			fmt.Fprintln(out, "  •", library.Printable(s))
		}
	}
	return nil
}

// progress mostra o andamento em uma linha, só quando a saída é um terminal.
func progress(out io.Writer) func(done, total int, path string) {
	f, ok := out.(*os.File)
	if !ok || !isatty.IsTerminal(f.Fd()) {
		return nil
	}
	return func(done, total int, _ string) {
		fmt.Fprintf(out, "\r%d/%d", done, total)
		if done == total {
			fmt.Fprint(out, "\r\x1b[K")
		}
	}
}

func outFlag(fs *flag.FlagSet) *string {
	out := fs.String("out", "", "")
	fs.StringVar(out, "o", "", "")
	return out
}

func runUnpack(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("unpack", flag.ContinueOnError)
	dst := outFlag(fs)
	paths, err := parse(fs, args, 1, 1)
	if err != nil {
		return err
	}
	results, err := unpack.Unpack(paths[0], *dst, progress(out))
	for _, r := range results {
		fmt.Fprintf(out, "%s (%s): arquivos extraídos: %d, em %s\n", library.Printable(filepath.Base(r.Archive)), r.Kind, r.Files, library.Printable(r.Out))
	}
	return err
}

type cryptOptions struct {
	path string
	mz   bool
	assets.Options
}

func parseCrypt(name string, args []string, suffix string, out io.Writer) (cryptOptions, error) {
	var o cryptOptions
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	dst := outFlag(fs)
	inPlace := fs.Bool("in-place", false, "")
	key := fs.String("key", "", "")
	if name == "encrypt" {
		fs.BoolVar(&o.mz, "mz", false, "")
	}
	paths, err := parse(fs, args, 1, 1)
	if err != nil {
		return o, err
	}
	if *inPlace && *dst != "" {
		return o, fmt.Errorf("%w: use --out ou --in-place, não os dois", errUsage)
	}
	if o.path, err = filepath.Abs(paths[0]); err != nil {
		return o, err
	}
	if *key != "" {
		if o.Key, err = assets.ParseKey(*key); err != nil {
			return o, err
		}
	}
	o.Out = *dst
	if o.Out == "" && !*inPlace {
		o.Out = strings.TrimSuffix(o.path, filepath.Ext(o.path)) + suffix
		if info, err := os.Stat(o.path); err == nil && info.IsDir() {
			o.Out = o.path + suffix
		}
	}
	o.Progress = progress(out)
	return o, nil
}

func reportCrypt(out io.Writer, verb string, r assets.Result) {
	fmt.Fprintf(out, "Arquivos %s: %d, em %s\n", verb, r.Files, library.Printable(r.Out))
	if r.System != "" {
		fmt.Fprintf(out, "System.json ajustado (original em %s.bak)\n", library.Printable(r.System))
	}
}

func runDecrypt(args []string, out io.Writer) error {
	o, err := parseCrypt("decrypt", args, "_decifrado", out)
	if err != nil {
		return err
	}
	r, err := assets.DecryptAll(o.path, o.Options)
	if err != nil {
		return err
	}
	reportCrypt(out, "decifrados", r)
	return nil
}

func runEncrypt(args []string, out io.Writer) error {
	o, err := parseCrypt("encrypt", args, "_cifrado", out)
	if err != nil {
		return err
	}
	if info, err := os.Stat(o.path); err == nil && info.IsDir() && !o.mz {
		game, err := gameinfo.Inspect(o.path)
		if err != nil {
			return err
		}
		o.mz = game.Engine == "RPG Maker MZ"
	}
	r, err := assets.EncryptAll(o.path, o.mz, o.Options)
	if err != nil {
		return err
	}
	reportCrypt(out, "cifrados", r)
	return nil
}

// openSave abre o save e, se for o caso, pede a senha dele.
func openSave(path string) (*save.File, error) {
	f, err := save.Open(path)
	if !errors.Is(err, save.ErrPassword) {
		return f, err
	}
	if password := os.Getenv(passwordEnv); password != "" {
		return save.OpenWithPassword(path, password)
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		return nil, fmt.Errorf("%w; rode o comando em um terminal ou defina a variável de ambiente %s", err, passwordEnv)
	}
	fmt.Fprintf(os.Stderr, "Senha de %s: ", library.Printable(filepath.Base(path)))
	password, err := term.ReadPassword(os.Stdin.Fd())
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	return save.OpenWithPassword(path, string(password))
}

func runExport(args []string, out io.Writer) error {
	paths, err := parse(flag.NewFlagSet("export", flag.ContinueOnError), args, 1, 2)
	if err != nil {
		return err
	}
	f, err := openSave(paths[0])
	if err != nil {
		return err
	}
	dst := paths[0] + ".json"
	if len(paths) == 2 {
		dst = paths[1]
	}
	if err := f.ExportTo(dst); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s exportado para %s\n", f.Doc.Engine(), dst)
	return nil
}

func runImport(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	compression := fs.String("compression", "", "")
	paths, err := parse(fs, args, 2, 2)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		return err
	}
	raw, err := save.Import(data, *compression)
	if err != nil {
		return err
	}
	if err := save.CheckImportTarget(paths[1]); err != nil {
		return err
	}
	if _, err := fsutil.BackupKeeping(paths[1], paths[0]); err != nil {
		return err
	}
	if err := fsutil.WriteAtomic(paths[1], raw); err != nil {
		return err
	}
	fmt.Fprintf(out, "Save gravado em %s\n", paths[1])
	return nil
}

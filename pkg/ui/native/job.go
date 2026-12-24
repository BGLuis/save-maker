package native

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BGLuis/save-maker/pkg/assets"
	"github.com/BGLuis/save-maker/pkg/gameinfo"
	"github.com/BGLuis/save-maker/pkg/library"
	"github.com/BGLuis/save-maker/pkg/unpack"
	"github.com/egoist/mygo/ui"
)

type jobState int

const (
	ready jobState = iota
	working
	finished
	failed
)

// decryptStep marca, na fila, a decifragem; os outros passos são o caminho do
// pacote a extrair. encryptStep e importStep só vêm dos cartões das ferramentas,
// e o NUL impede que se confundam com um caminho.
const (
	decryptStep = ""
	encryptStep = "\x00cifrar"
	importStep  = "\x00importar"
)

const (
	progressEvery = 100 * time.Millisecond
	chewHold      = 250 * time.Millisecond
)

// job é o que a janela faz com o jogo aberto: os passos que faltam e o que está
// em andamento. A fila é da janela porque o exame do jogo continua listando um
// pacote já extraído.
type job struct {
	queue []string
	state jobState
	step  string // o passo do trabalho atual ou do último

	inPlace     bool
	done, total int
	file        string
	out, err    string
	kept        string // o fim do nome da cópia do arquivo que a importação trocou

	found  toolScan // o que as ferramentas acharam no disco
	reveal bool     // traz o cartão grande para a tela no próximo quadro

	id    int // distingue um trabalho do anterior
	beats int // avisos de progresso recebidos
	beat  time.Time
	fresh bool // chegou progresso desde o último quadro
	shut  bool // a boca está fechada, mastigando
}

// newJob lê o disco: chame fora da thread da janela.
func newJob(info *gameinfo.Info) job {
	j := job{found: scanTools(info)}
	for _, a := range info.Archives {
		j.queue = append(j.queue, a.Path)
	}
	if info.Encrypted > 0 {
		j.queue = append(j.queue, decryptStep)
	}
	return j
}

// packages conta os pacotes que faltam extrair.
func (j *job) packages() int {
	n := len(j.queue)
	if slices.Contains(j.queue, decryptStep) {
		n--
	}
	return n
}

func (j *job) drop(step string) {
	j.queue = slices.DeleteFunc(j.queue, func(s string) bool { return s == step })
}

// status descreve o trabalho em andamento.
func (j *job) status() string {
	switch j.step {
	case decryptStep:
		return "Decifrando imagens e áudios"
	case encryptStep:
		return "Cifrando imagens e áudios"
	}
	return "Desempacotando " + library.Printable(filepath.Base(j.step))
}

// chew fecha e abre a boca conforme o progresso chega. Sem progresso novo ela
// fica aberta e a janela para de pedir quadros.
func (j *job) chew(c *ui.Context) {
	now := c.Now()
	if j.fresh {
		j.fresh, j.beat = false, now
		j.beats++
	}
	since := now.Sub(j.beat)
	j.shut = j.state == working && since < chewHold && j.beats/4%2 == 1
	if j.shut {
		c.After(chewHold - since)
	}
}

// run faz o passo step do jogo aberto. inPlace decifra dentro do jogo.
func (a *app) run(step string, inPlace bool) {
	if a.job.state == working {
		return
	}
	// Um arquivo ainda em exame não pode trocar o jogo no meio do trabalho.
	a.giveUp()
	a.chew(resting)
	a.job = job{queue: a.job.queue, found: a.job.found, state: working, step: step, inPlace: inPlace, id: a.job.id + 1}
	switch step {
	case decryptStep:
		a.job.total = a.info.Encrypted
	case encryptStep:
		a.job.total = a.job.found.plain
	}
	id, info, found := a.job.id, a.info, a.job.found
	root := info.Root
	// update entrega fn à janela, se o trabalho ainda for este.
	update := func(fn func()) {
		a.post(func() {
			if a.job.id == id && a.job.state == working {
				fn()
			}
		})
	}
	var last time.Time
	progress := func(done, total int, path string) {
		// Os avisos chegam aos milhares por segundo; a janela só precisa de alguns.
		if done < total && time.Since(last) < progressEvery {
			return
		}
		last = time.Now()
		update(func() {
			a.job.done, a.job.total, a.job.file, a.job.fresh = done, total, path, true
		})
	}
	go func() {
		var files int
		var out string
		var err error
		switch step {
		case encryptStep:
			var res assets.Result
			res, err = encrypt(info, found.from, progress)
			files, out = res.Files, res.Out
		case decryptStep:
			opt := assets.Options{Progress: progress}
			if !inPlace {
				opt.Out = root + "_decifrado"
			}
			var res assets.Result
			res, err = assets.DecryptAll(root, opt)
			files, out = res.Files, res.Out
		default:
			var res []unpack.Result
			if res, err = unpack.Unpack(step, "", progress); err == nil {
				files, out = res[0].Files, res[0].Out
			}
		}
		rescan := scanTools(info)
		update(func() {
			a.job.found = rescan
			if err != nil {
				a.job.state, a.job.err = failed, library.Printable(err.Error())
				return
			}
			a.job.state, a.job.done, a.job.out = finished, files, out
			a.job.drop(step)
			// A boca só mastiga na tela do jogo.
			if a.screen == gameView {
				a.chew(chomping)
			}
		})
	}()
}

// openFolder mostra a pasta no gerenciador de arquivos do sistema.
func (a *app) openFolder(path string) {
	// A barra no fim obriga o Windows a tratar o caminho como pasta: sem ela o
	// ShellExecute poderia rodar um "X_extraido.exe" posto ao lado de "X_extraido".
	if !strings.HasSuffix(path, string(filepath.Separator)) {
		path += string(filepath.Separator)
	}
	go func() {
		if err := a.openPath(path); err != nil {
			a.post(func() { a.notice = "Não consegui abrir a pasta: " + library.Printable(err.Error()) })
		}
	}()
}

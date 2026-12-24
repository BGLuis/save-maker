package save

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
)

// Gerado por testdata/adventurecreator/Program.cs com o BinaryFormatter do .NET 8.
const acSample = "testdata/adventurecreator/binary.save"

// O \/ e o é escapado mostram que o texto não é regravado.
const (
	acJSONMain  = `{"mainData":{"currentPlayerID":0,"timeScale":1.0,"previousSceneName":"Sagu\u00e3o \/ Cais","runtimeVariablesData":"0:1|1:250|2:Mira:-1|3:0.5","menuLockData":"3:True|8:False","cursorIsOff":false},"playerData":[{"playerID":0,"currentScene":2,"inventoryData":"40:1:#:#:#|12:3:#:#:#|40:2:#:#:#"}]}`
	acJSONScene = `{"sceneNumber":2,"sceneName":"Sala","localVariablesData":"0:7","allScriptData":[{"objectID":9,"data":"{\"isOn\":true}"}]}`
	acJSONOther = `{"sceneNumber":3,"sceneName":"Corredor","localVariablesData":""}`
	acJSONTwo   = acJSONMain + "||" + acJSONScene + "|ROOMDELIMITER|" + acJSONOther
)

func decodeAC(t *testing.T, name, text string) *File {
	t.Helper()
	d, err := Decode(name, []byte(text), &gamedb.DB{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Engine() != "Unity (Adventure Creator)" {
		t.Fatalf("aberto como %q", d.Engine())
	}
	return &File{Path: name, Doc: d}
}

func acText(t *testing.T, f *File) string {
	t.Helper()
	out, err := f.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestACOpensAndKeepsEveryByte(t *testing.T) {
	binary := string(readSample(t, acSample))
	main, scenes, _ := strings.Cut(strings.TrimPrefix(binary, "Binary"), "||")
	for name, c := range map[string]struct {
		text, container string
		scenes          int // -1 se o save não tem essa parte
	}{
		"binário":                    {binary, "NRBF em base64", 2},
		"binário sem prefixo":        {main + "||" + scenes, "NRBF em base64", 2},
		"binário sem cenas":          {"Binary" + main, "NRBF em base64", -1},
		"opções":                     {string(readSample(t, "testdata/adventurecreator/options.prefs")), "NRBF em base64", -1},
		"JSON com uma cena":          {acJSONMain + "||" + acJSONScene, "JSON", 1},
		"JSON com duas cenas":        {acJSONTwo, "JSON", 2},
		"JSON com prefixo":           {"Json" + acJSONTwo, "JSON", 2},
		"JSON só com prefixo":        {"Json" + acJSONMain, "JSON", -1},
		"espaços, BOM e bytes nulos": {"\uFEFFJson\uFEFF\n" + acJSONMain + " || \r\n" + acJSONScene + "\n|ROOMDELIMITER|\t" + acJSONOther + "\r\n\x00", "JSON", 2},
		"binário com fim de linha":   {binary + "\r\n", "NRBF em base64", 2},
		"chave repetida": {strings.Replace(acJSONMain, `"cursorIsOff":false`, `"cursorIsOff":false, "cursorIsOff" : true`, 1) + "||" + acJSONScene,
			"JSON", 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := decodeAC(t, "a.save", c.text)
			if acText(t, f) != c.text {
				t.Error("sem edição, o arquivo mudou")
			}
			if f.Doc.Container() != c.container {
				t.Errorf("em %q", f.Doc.Container())
			}
			nodes, err := f.Doc.(Tree).Children(nil)
			if err != nil {
				t.Fatal(err)
			}
			if c.scenes < 0 {
				if len(nodes) != 1 || nodes[0].Key != "principal" {
					t.Errorf("raiz: %+v", nodes)
				}
				return
			}
			if len(nodes) != 2 || nodes[0].Key != "principal" || nodes[1].Key != "cenas" || nodes[1].Children != c.scenes {
				t.Fatalf("raiz: %+v", nodes)
			}
			if n := nodeAt(t, f, "cenas", "0", "localVariablesData"); n.Value != "0:7" {
				t.Errorf("cena 0: %+v", n)
			}
		})
	}
}

// Cada parte é serializada em separado: o que não foi editado precisa voltar com os
// mesmos bytes, e o JSON perderia a chave repetida se fosse regravado.
func TestACEditRewritesOnlyItsPart(t *testing.T) {
	odd := strings.Replace(acJSONOther, `"sceneNumber":3`, `"sceneNumber": 2,"sceneNumber": 3`, 1)
	text := "Json " + acJSONMain + " || " + acJSONScene + "\n|ROOMDELIMITER|" + odd + "\n"
	for _, c := range []struct{ path, value, old, next string }{
		{"principal/mainData/runtimeVariablesData", "0:1|1:9|2:Mira:-1|3:0.5", "1:250", "1:9"},
		{"principal/mainData/runtimeVariablesData (lista)/1", "9", "1:250", "1:9"},
		{"principal/mainData/runtimeVariablesData (lista)/2", "Ana", "2:Mira:-1", "2:Ana:-1"},
		{"principal/mainData/runtimeVariablesData (lista)/3", "2", "3:0.5", "3:2.0"},
		{"principal/playerData/0/inventoryData (lista)/40 (2)", "7", "40:2:#", "40:7:#"},
		{"principal/mainData/timeScale", "2", `"timeScale":1.0`, `"timeScale":2.0`},
		{"cenas/0/localVariablesData (lista)/0", "8", `"localVariablesData":"0:7"`, `"localVariablesData":"0:8"`},
		{"cenas/0/sceneName", "Quarto", "Sala", "Quarto"},
	} {
		f := decodeAC(t, "a.save", text)
		mustSetNode(t, f, c.value, strings.Split(c.path, "/")...)
		want := strings.Replace(text, c.old, c.next, 1)
		if got := acText(t, f); got != want {
			t.Errorf("%s:\n%s\nesperava\n%s", c.path, got, want)
		}
		if ok, err := f.Undo(); !ok || err != nil || acText(t, f) != text {
			t.Errorf("%s: desfazer não restaurou o arquivo: %v", c.path, err)
		}
		if ok, err := f.Redo(); !ok || err != nil || acText(t, f) != want {
			t.Errorf("%s: refazer: %v", c.path, err)
		}
	}

	path := filepath.Join(t.TempDir(), "jogo_0.save")
	raw := readSample(t, acSample)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	mustSetNode(t, f, "999", "principal", "mainData", "runtimeVariablesData (lista)", "1")
	f = saveAndReopen(t, f)
	if n := nodeAt(t, f, "principal", "mainData", "runtimeVariablesData"); n.Value != "0:1|1:999|2:Mira:-1|3:0.5" {
		t.Errorf("variáveis: %+v", n)
	}
	main, scenes, _ := strings.Cut(string(raw), "||")
	if gotMain, gotScenes, _ := strings.Cut(acText(t, f), "||"); gotScenes != scenes || gotMain == main || !strings.HasPrefix(gotMain, "Binary") {
		t.Error("a edição da parte principal mudou as cenas ou o prefixo")
	}
	before := acText(t, f)
	mustSetNode(t, f, "0:8", "cenas", "1", "localVariablesData")
	main, _, _ = strings.Cut(before, "||")
	if gotMain, _, _ := strings.Cut(acText(t, f), "||"); gotMain != main {
		t.Error("a edição de uma cena mudou a parte principal")
	}
	// O BinaryFormatter grava uma vez só o texto igual das duas cenas.
	if n := nodeAt(t, f, "cenas", "0", "localVariablesData"); n.Value != "0:7" {
		t.Errorf("a outra cena mudou: %+v", n)
	}
}

func TestACShowsLists(t *testing.T) {
	for _, text := range []string{string(readSample(t, acSample)), acJSONTwo} {
		f := decodeAC(t, "a.save", text)
		for _, c := range []struct{ path, kind, value string }{
			{"principal/mainData/runtimeVariablesData", "string", "0:1|1:250|2:Mira:-1|3:0.5"},
			{"principal/mainData/runtimeVariablesData (lista)/1", "number", "250"},
			{"principal/mainData/runtimeVariablesData (lista)/2", "string", "Mira"},
			{"principal/playerData/0/inventoryData (lista)/40", "number", "1"},
			{"principal/playerData/0/inventoryData (lista)/40 (2)", "number", "2"},
		} {
			if n := nodeAt(t, f, strings.Split(c.path, "/")...); n.Kind != c.kind || n.Value != c.value {
				t.Errorf("%s: %+v", c.path, n)
			}
		}
		// A exportação já tem o texto: a lista só repetiria os dados.
		if out := string(f.Export()); strings.Contains(out, "(lista)") || !strings.Contains(out, "0:1|1:250") {
			t.Errorf("exportado: %s", out)
		}
	}
	// Uma chave com o nome da lista já existe: as chaves de um nível são únicas.
	f := decodeAC(t, "a.save", `{"mainData":{"inventoryData":"1:2","inventoryData (lista)":"x"}}||{}`)
	if n := nodeAt(t, f, "principal", "mainData", "inventoryData (lista)"); n.Kind != "string" || n.Value != "x" {
		t.Errorf("%+v", n)
	}
	mustSetNode(t, f, "y", "principal", "mainData", "inventoryData (lista)")
}

// Um separador dentro de um valor desloca tudo o que vem depois, e o jogo deixa de ler
// o save.
func TestACRefusesWhatTheGameWouldNotRead(t *testing.T) {
	samples := map[string]string{"binário": string(readSample(t, acSample)), "JSON": acJSONTwo}
	for name, text := range samples {
		f := decodeAC(t, "a.save", text)
		for _, c := range [][2]string{
			{"principal/mainData/previousSceneName", "a||b"},
			{"principal/mainData/previousSceneName", "a|ROOMDELIMITER|b"},
			{"principal/mainData/menuLockData", "3:True||8:False"},
			{"principal/mainData/runtimeVariablesData", "0:1||1:250"},
			{"principal/mainData/runtimeVariablesData", "0:1|1:2:50|2:Mira:-1|3:0.5"},  // : no valor
			{"principal/mainData/runtimeVariablesData", "0:1|1:250|2:Mi|ra:-1|3:0.5"},  // | no valor
			{"principal/mainData/runtimeVariablesData", "0:1|1:250|2:Mi:ra:-1|3:0.5"},  // : em um item de três campos
			{"principal/mainData/runtimeVariablesData", "0:1|1:250|2:Mira:-1|4:a:b:c"}, // item novo
			{"principal/mainData/runtimeVariablesData", "0:1|1:250|2:Mira:-1|3:0.5|"},  // item vazio
			{"principal/mainData/runtimeVariablesData (lista)/2", "Mi|ra"},
			{"principal/mainData/runtimeVariablesData (lista)/2", "Mi:ra"},
			{"principal/mainData/runtimeVariablesData (lista)/1", "muito"},
			{"principal/mainData/runtimeVariablesData (lista)/1", "2147483648"},
			{"principal/mainData/runtimeVariablesData (lista)/1", "1.5"},
			{"principal/mainData/runtimeVariablesData (lista)/3", "1e39"}, // não cabe em um float
			{"principal/mainData/runtimeVariablesData (lista)/9", "1"},
			{"principal/mainData/runtimeVariablesData (lista)", "0:1"},
			{"principal/playerData/0/inventoryData (lista)/40", "1:#"},
			{"principal/mainData/currentPlayerID", "1.5"},
			{"principal/mainData/currentPlayerID", "2147483648"},
			{"principal/mainData/timeScale", "1e39"},
			{"cenas/0/localVariablesData", "0:7||"},
			{"principal", "x"}, {"cenas", "x"}, {"cenas/0", "x"}, {"cenas/00", "x"}, {"cenas/2/sceneName", "x"}, {"outra/x", "x"},
		} {
			path := strings.Split(c[0], "/")
			if err := f.Doc.(Tree).CheckNode(path, c[1]); err == nil {
				t.Errorf("%s: CheckNode aceitou %q em %s", name, c[1], c[0])
			}
			if err := setNode(f, c[1], path...); err == nil {
				t.Errorf("%s: %s aceitou %q", name, c[0], c[1])
			}
		}
		if f.Doc.(Tree).SetNode(nil, "x") == nil {
			t.Errorf("%s: a raiz foi trocada", name)
		}
		if acText(t, f) != text {
			t.Errorf("%s: uma edição recusada mudou o arquivo", name)
		}
	}
	// O texto inteiro continua livre para o que a lista não faz: acrescentar e tirar
	// itens e trocar o tipo de um valor.
	f := decodeAC(t, "a.save", acJSONTwo)
	for _, value := range []string{"0:1|1:2.5|2:Mira:-1|7:abc", "1:3", ""} {
		mustSetNode(t, f, value, "principal", "mainData", "runtimeVariablesData")
	}
}

// O que o jogo não gravaria como uma lista continua só como texto.
func TestACTextThatIsNotAList(t *testing.T) {
	inventory := []string{"principal", "mainData", "inventoryData"}
	long := strings.Repeat("1:2|", maxACEntries-1) + "1:2"
	for name, c := range map[string]struct {
		text  string
		items int
	}{
		"no limite de itens": {long, maxACEntries},
		// Cada item vira um nó, e a árvore de um arquivo hostil esgotaria a memória.
		"acima do limite": {long + "|1:2", 0},
		// O nó mostra outro caractere no lugar do byte inválido, e editar um item o gravaria.
		"byte fora do UTF-8": {"1:2|3:a\xffb", 0},
		// A pessoa leria que o valor dela tem um "||" que ela não digitou.
		"com ||":            {"1:2||3:4", 0},
		"com ROOMDELIMITER": {"1:2|ROOMDELIMITER|3:4", 0},
		"vazio":             {"", 0},
	} {
		text := `{"mainData":{"inventoryData":"` + c.text + `"}}||{}`
		f := decodeAC(t, "a.save", text)
		nodes, err := f.Doc.(Tree).Children(inventory[:2])
		if err != nil {
			t.Fatal(err)
		}
		list, shown := findNode(nodes, "inventoryData (lista)")
		if shown != (c.items > 0) || list.Children != c.items {
			t.Errorf("%s: %+v", name, list)
		}
		if c.items == 0 && setNode(f, "9", "principal", "mainData", "inventoryData (lista)", "1") == nil {
			t.Errorf("%s: o item foi editado", name)
		}
		if acText(t, f) != text {
			t.Errorf("%s: o arquivo mudou", name)
		}
		mustSetNode(t, f, "5:6", inventory...)
	}
	// Um nó só para leitura não pode ser editado pelos itens.
	readOnly := Node{Key: "inventoryData", Kind: "string", Value: "→ a|5:6", ReadOnly: true}
	if got := acEntriesOf([]Node{readOnly}, readOnly); got != nil {
		t.Errorf("só para leitura: %+v", got)
	}
}

// Um pedaço que já fugia da forma id:valor não impede de editar o resto da lista.
func TestACKeepsOddChunksOfAList(t *testing.T) {
	f := decodeAC(t, "a.save", `{"mainData":{"inventoryData":"-1|7:1:#"}}||{}`)
	mustSetNode(t, f, "5", "principal", "mainData", "inventoryData (lista)", "7")
	mustSetNode(t, f, "-1|7:5:#|9:2:#", "principal", "mainData", "inventoryData")
	if got := acText(t, f); got != `{"mainData":{"inventoryData":"-1|7:5:#|9:2:#"}}||{}` {
		t.Error(got)
	}
	if setNode(f, "-2|7:5:#", "principal", "mainData", "inventoryData") == nil {
		t.Error("aceitou um pedaço novo sem id e valor")
	}
}

func TestACListText(t *testing.T) {
	f := decodeAC(t, "a.save", acJSONTwo)
	inventory := "principal/playerData/0/inventoryData"
	for path, want := range map[string][2]string{
		inventory + " (lista)/40 (2)":          {inventory, "40::#:#:#|12::#:#:#|40::#:#:#"},
		"cenas/0/localVariablesData (lista)/0": {"cenas/0/localVariablesData", "0:"},
		inventory:                              {}, inventory + " (lista)": {}, "principal/mainData/timeScale": {},
		"principal": {}, "cenas": {}, "cenas/0": {}, "cenas/0/sceneName": {}, "cenas/9/x": {}, "outra/x": {},
	} {
		text, shape := f.Doc.(ListTree).ListText(strings.Split(path, "/"))
		if strings.Join(text, "/") != want[0] || shape != want[1] {
			t.Errorf("%s: %q %q", path, text, shape)
		}
	}
	if text, _ := f.Doc.(ListTree).ListText(nil); text != nil {
		t.Errorf("raiz: %q", text)
	}
}

// Um "||" entre aspas faz parte do valor, e não separa nada.
func TestACSeparatorInsideJSONText(t *testing.T) {
	main := strings.Replace(acJSONMain, "Mira", `a||{\"b\"|ROOMDELIMITER|\\`, 1)
	scene := strings.Replace(acJSONScene, "Sala", `Sala|ROOMDELIMITER|{||`, 1)
	text := main + "||" + scene + "|ROOMDELIMITER|" + acJSONOther
	f := decodeAC(t, "a.save", text)
	if acText(t, f) != text {
		t.Error("o arquivo mudou")
	}
	if n := nodeAt(t, f, "cenas", "0", "sceneName"); n.Value != "Sala|ROOMDELIMITER|{||" {
		t.Errorf("cena 0: %+v", n)
	}
	if n := nodeAt(t, f, "cenas"); n.Children != 2 {
		t.Errorf("cenas: %+v", n)
	}
}

func TestACLeavesOtherSavesAlone(t *testing.T) {
	main, _, _ := strings.Cut(strings.TrimPrefix(string(readSample(t, acSample)), "Binary"), "||")
	nrbf := base64.StdEncoding.EncodeToString(readSample(t, nrbfSample))
	for name, c := range map[string]struct{ text, engine string }{
		"JSON comum":                          {`{"gold":1,"mainData":{"a":"b||c"}}`, "JSON genérico"},
		"parte principal em JSON sem prefixo": {acJSONMain, "JSON genérico"},
		"NRBF em base64":                      {nrbf, "Unity/.NET (BinaryFormatter)"},
		"parte principal em NRBF sem prefixo": {main, "Unity/.NET (BinaryFormatter)"},
		"texto com || em um INI":              {"[a]\nb=\"c||d\"\n", "INI genérico"},
	} {
		d, err := Decode("a.dat", []byte(c.text), &gamedb.DB{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out, _ := d.Bytes(); d.Engine() != c.engine || string(out) != c.text {
			t.Errorf("%s: aberto como %q", name, d.Engine())
		}
	}
	options := string(readSample(t, "testdata/adventurecreator/options.prefs"))
	if !strings.HasSuffix(options, "w==") {
		t.Fatal("a amostra mudou")
	}
	// Sem as classes do Adventure Creator, vale o erro de sempre.
	for name, text := range map[string]string{
		"JSON de outro jogo": `{"gold":1}||{"a":1}`, "NRBF de outro jogo": "Binary" + nrbf + "||" + nrbf,
		"só o prefixo": "Binary", "JSON sem mainData": `Json{"language":0}`, "outro separador": acJSONMain + "|" + acJSONScene,
		"sobras depois da parte principal": "Json" + acJSONMain + "{}", "base64 que voltaria diferente": strings.TrimSuffix(options, "w==") + "x==",
	} {
		if _, err := Decode("a.dat", []byte(text), &gamedb.DB{}); err != errNotJSON {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestACDamaged(t *testing.T) {
	for name, text := range map[string]string{"binário": string(readSample(t, acSample)), "JSON": acJSONTwo} {
		divider := strings.Index(text, "||")
		for n := divider + 2; n < len(text); n++ {
			d, err := Decode("a.save", []byte(text[:n]), &gamedb.DB{})
			if err == nil {
				// Cortado no fim exato de uma cena, o arquivo continua bem formado.
				if name == "JSON" && text[:n] == acJSONMain+"||"+acJSONScene {
					continue
				}
				t.Fatalf("%s: abriu com %d dos %d bytes como %s", name, n, len(text), d.Engine())
			}
			if !strings.Contains(err.Error(), "Adventure Creator") {
				t.Fatalf("%s com %d bytes: %v", name, n, err)
			}
		}
		if _, err := Decode("a.save", []byte(text+"||{}"), &gamedb.DB{}); err == nil {
			t.Errorf("%s: abriu com sobras no fim", name)
		}
	}
}

// O BinaryFormatter grava as cenas em uma lista só: o separador de cenas é do JSON.
func TestACBinaryHasNoSceneDivider(t *testing.T) {
	text := string(readSample(t, acSample))
	_, scenes, _ := strings.Cut(text, "||")
	if _, err := Decode("a.save", []byte(text+"|ROOMDELIMITER|"+scenes), &gamedb.DB{}); err == nil || !strings.Contains(err.Error(), "dados desconhecidos") {
		t.Errorf("%v", err)
	}
}

func TestACInsideCompression(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.save")
	if err := os.WriteFile(path, wrapIn(t, "gzip", []byte(acJSONTwo)), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	mustSetNode(t, f, "8", "cenas", "0", "localVariablesData (lista)", "0")
	f = saveAndReopen(t, f)
	if n := nodeAt(t, f, "cenas", "0", "localVariablesData"); n.Value != "0:8" || f.Doc.Container() != "gzip + JSON" {
		t.Errorf("reaberto com %q em %q", n.Value, f.Doc.Container())
	}
}

func FuzzAC(f *testing.F) {
	raw, err := os.ReadFile(acSample)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Add([]byte(acJSONTwo))
	f.Add([]byte("Json\uFEFF" + acJSONMain + "||{}|ROOMDELIMITER|" + acJSONOther))
	box := container{outer: "none"}
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := openAC(data, box)
		if err != nil {
			return
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		(&File{Doc: d}).Export()
		edited := 0
		for _, leaf := range nrbfLeaves(t, d.(Tree), nil) {
			if leaf.ReadOnly || edited == 12 {
				continue
			}
			edited++
			for _, v := range []string{"1", "wxyz", "0:1|1:2", "a||b"} {
				check := d.(Tree).CheckNode(leaf.path, v)
				set := d.(Tree).SetNode(slices.Clone(leaf.path), v)
				if (check == nil) != (set == nil) {
					t.Fatalf("%v %q: CheckNode=%v SetNode=%v", leaf.path, v, check, set)
				}
				if set == nil && strings.Contains(v, "||") {
					t.Fatalf("%v aceitou %q", leaf.path, v)
				}
				out, _ := d.Bytes()
				if _, err := openAC(out, box); err != nil {
					t.Fatalf("trocar %v por %q deixou o arquivo ilegível: %v", leaf.path, v, err)
				}
			}
		}
	})
}

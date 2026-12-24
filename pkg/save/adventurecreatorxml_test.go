package save

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/save-maker/pkg/gamedb"
	"github.com/BGLuis/save-maker/pkg/wolf"
)

// Gerado por testdata/adventurecreatorxml/Program.cs com o XmlSerializer do .NET 8, na
// mesma estrutura do texto que um desenvolvedor publicou.
const acXMLSample = "testdata/adventurecreatorxml/sample.save"

func xmlPath(path string) []string { return strings.Split(path, "/") }

func TestACXMLOpensAndKeepsEveryByte(t *testing.T) {
	sample := string(readSample(t, acXMLSample))
	bom := strings.ReplaceAll(strings.ReplaceAll(sample, "<?xml", "\uFEFF<?xml"), "&lt;?xml", "\uFEFF&lt;?xml")
	for name, text := range map[string]string{
		"sem U+FEFF":           sample,
		"com U+FEFF":           bom,
		"sem prefixo":          strings.TrimPrefix(sample, "XML"),
		"sem cenas":            sample[:strings.Index(sample, "||")],
		"opções":               `XML<OptionsData><language>0</language><sfxVolume>1</sfxVolume></OptionsData>`,
		"fim de linha e nulos": sample + "\r\n\x00",
		"recuado":              strings.ReplaceAll(sample, "><", ">\r\n  <!-- a||b --><") + "\n",
		"aspas simples e CDATA": strings.Replace(strings.ReplaceAll(sample, `"1.0"`, `'1.0'`),
			"<previousSceneName />", "<previousSceneName\n/>", 1),
	} {
		f := decodeAC(t, "a.save", text)
		if acText(t, f) != text || f.Doc.Container() != "XML" {
			t.Errorf("%s: o arquivo mudou ou abriu em %q", name, f.Doc.Container())
		}
		if name == "opções" {
			continue
		}
		if n := nodeAt(t, f, xmlPath("principal/playerData/0/currentSceneName")...); n.Value != "Porto" {
			t.Errorf("%s: %+v", name, n)
		}
		if name == "sem cenas" {
			continue
		}
		if n := nodeAt(t, f, xmlPath("cenas/0/allScriptData/0/data/_optionLabels")...); n.Value != "Sim & não|Sair" {
			t.Errorf("%s: %+v", name, n)
		}
	}
}

func TestACXMLShowsTheKindOfEachField(t *testing.T) {
	f := decodeAC(t, "a.save", string(readSample(t, acXMLSample)))
	for _, c := range []struct{ path, kind, value string }{
		{"principal/mainData/currentPlayerID", "number", "0"},
		{"principal/mainData/cursorIsOff", "bool", "false"},
		// O jogo grava 1 em um campo decimal, e a janela diz o tipo pelo valor.
		{"principal/mainData/timeScale", "number", "1.0"},
		{"principal/playerData/0/playerLocX", "number", "-1.5"},
		{"cenas/0/allScriptData/1/data/fadeTime", "number", "0.0"},
		{"principal/mainData/previousSceneName", "string", ""},
		{"principal/mainData/persistentScriptData", "array", ""},
		{"principal/mainData/runtimeVariablesData", "string", "4:12|9:250|11:Mira & <Téo>:-1"},
		{"principal/mainData/runtimeVariablesData (lista)/11", "string", "Mira & <Téo>"},
		{"principal/playerData", "array", ""},
		{"principal/playerData/0/inventoryData (lista)/3", "number", "2"},
		{"cenas/0/allScriptData/1/data", "object", ""},
		{"cenas/0/allScriptData/1/data/isOn", "bool", "true"},
		// Uma cena chamada 7 pode voltar a ter um nome comum.
		{"cenas/1/sceneName", "string", "7"},
	} {
		if n := nodeAt(t, f, xmlPath(c.path)...); n.Kind != c.kind || n.Value != c.value {
			t.Errorf("%s: %+v", c.path, n)
		}
	}
	if n := nodeAt(t, f, xmlPath("principal/mainData/persistentScriptData")...); n.Children != 0 {
		t.Errorf("lista vazia: %+v", n)
	}
	if n := nodeAt(t, f, xmlPath("cenas/0/allScriptData/1/data")...); n.Type != "VisibilityData" || n.Children != 4 {
		t.Errorf("dados do componente: %+v", n)
	}
	if out := string(f.Export()); !strings.Contains(out, "Mira & <Téo>") || strings.Contains(out, "(lista)") || !strings.Contains(out, `"isOn": true`) {
		t.Errorf("exportado: %s", out)
	}
}

func TestACXMLEditChangesOnlyItsBytes(t *testing.T) {
	text := string(readSample(t, acXMLSample))
	for _, c := range []struct{ path, value, old, next string }{
		{"principal/mainData/runtimeVariablesData", "4:12|9:5|11:a:b", "4:12|9:250|11:Mira &amp; &lt;Téo&gt;:-1", "4:12|9:5|11:a:b"},
		{"principal/mainData/runtimeVariablesData (lista)/9", "5", "9:250", "9:5"},
		{"principal/mainData/runtimeVariablesData (lista)/11", "R&D", "Mira &amp; &lt;Téo&gt;", "R&amp;D"},
		{"principal/mainData/previousSceneName", "Sala", "<previousSceneName />", "<previousSceneName>Sala</previousSceneName>"},
		{"principal/mainData/menuLockData", "", "2:True|8:False", ""},
		{"principal/mainData/timeScale", "1.5", "<timeScale>1<", "<timeScale>1.5<"},
		{"principal/mainData/timeScale", "2", "<timeScale>1<", "<timeScale>2<"},
		{"principal/mainData/timeScale", "1.0", "<timeScale>1<", "<timeScale>1<"},
		{"principal/mainData/timeScale", "1", "<timeScale>1<", "<timeScale>1<"},
		{"principal/mainData/cursorIsOff", "TRUE", "<cursorIsOff>false", "<cursorIsOff>true"},
		{"principal/playerData/0/playerLocX", "3", "-1.5", "3"},
		{"cenas/0/sceneNumber", "8", "<sceneNumber>2", "<sceneNumber>8"},
		{"cenas/1/localVariablesData", "0:1", "<localVariablesData />", "<localVariablesData>0:1</localVariablesData>"},
		{"cenas/0/allScriptData/1/data/isOn", "false", "isOn&gt;true", "isOn&gt;false"},
		{"cenas/0/allScriptData/1/data/fadeTime", "0.5", "fadeTime&gt;0", "fadeTime&gt;0.5"},
		{"cenas/0/allScriptData/0/data/_optionLabels", "<b>&", "Sim &amp;amp; não|Sair", "&amp;lt;b&amp;gt;&amp;amp;"},
	} {
		f := decodeAC(t, "a.save", text)
		mustSetNode(t, f, c.value, xmlPath(c.path)...)
		if strings.Count(text, c.old) != 1 {
			t.Fatalf("%q não é único na amostra", c.old)
		}
		want := strings.Replace(text, c.old, c.next, 1)
		if got := acText(t, f); got != want {
			t.Errorf("%s:\n%s\nesperava\n%s", c.path, got, want)
		}
		if f.CanUndo() != (want != text) || f.Dirty() != (want != text) {
			t.Errorf("%s: %q conta como edição: %v", c.path, c.value, f.CanUndo())
		}
		if want == text {
			continue
		}
		if ok, err := f.Undo(); !ok || err != nil || acText(t, f) != text {
			t.Errorf("%s: desfazer não restaurou o arquivo: %v", c.path, err)
		}
		if ok, err := f.Redo(); !ok || err != nil || acText(t, f) != want {
			t.Errorf("%s: refazer: %v", c.path, err)
		}
	}
}

// O que o XmlSerializer lê de cada escrita foi conferido com o .NET 8.
func TestACXMLWritesTextTheGameReadsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.save")
	if err := os.WriteFile(path, readSample(t, acXMLSample), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mustOpen(t, path)
	for _, c := range []struct{ value, written string }{
		{`a & b < c > d "e" 'f' &amp; ]]>`, `a &amp; b &lt; c &gt; d "e" 'f' &amp;amp; ]]&gt;`},
		{" á 😀 ", " á 😀 "},
		{"a\tb\nc", "a\tb\nc"},
		{"a\r\nb\r", "a&#xD;\nb&#xD;"}, // o XML trocaria \r por \n
		{"  ", "<![CDATA[  ]]>"},       // só de espaços, o jogo leria vazio
		{"<?xml?>", "&lt;?xml?&gt;"},
		{"5", "5"},
		{"true", "true"},
		{"Sala", "Sala"},
	} {
		for _, at := range []string{"principal/mainData/previousSceneName", "cenas/0/allScriptData/0/data/_optionLabels"} {
			mustSetNode(t, f, c.value, xmlPath(at)...)
			f = saveAndReopen(t, f)
			if n := nodeAt(t, f, xmlPath(at)...); n.Value != c.value || n.Kind != "string" {
				t.Errorf("%s: %q voltou como %+v", at, c.value, n)
			}
		}
		if text := acText(t, f); !strings.Contains(text, "<previousSceneName>"+c.written+"</previousSceneName>") {
			t.Errorf("%q gravado como %s", c.value, text)
		}
	}
}

func TestACXMLRefusesWhatTheGameWouldNotRead(t *testing.T) {
	text := string(readSample(t, acXMLSample))
	text = strings.Replace(text, "<activeLists />", `<activeLists xsi:nil="true" />`, 1)
	text = strings.Replace(text, "<activeLists />", `<activeLists xsi:nil='1'></activeLists>`, 1)
	text = strings.Replace(text, "<playerLocX>-1.5</playerLocX>", "<playerLocX />", 1)
	text = strings.Replace(text, "<menuLockData>", "<menuLockData><!-- nota -->", 1)
	f := decodeAC(t, "a.save", text)
	for _, c := range [][2]string{
		{"principal/mainData/previousSceneName", "a\x00b"},
		{"principal/mainData/previousSceneName", "a\x1fb"},
		{"principal/mainData/previousSceneName", "a\uFFFEb"},
		{"principal/mainData/previousSceneName", "a\uFFFFb"},
		{"principal/mainData/previousSceneName", "a\xffb"},
		{"principal/mainData/previousSceneName", " \r"},
		{"principal/mainData/previousSceneName", "a||b"},
		{"principal/mainData/previousSceneName", strings.Repeat("a", maxXMLSize)},
		{"principal/mainData/currentPlayerID", "1.5"},
		{"principal/mainData/currentPlayerID", ""},
		{"principal/mainData/currentPlayerID", "2147483648"},
		{"principal/mainData/timeScale", "1e39"},
		{"principal/mainData/timeScale", "1,5"},
		{"principal/mainData/cursorIsOff", "talvez"},
		{"principal/mainData/persistentScriptData", "x"},
		{"principal/mainData/runtimeVariablesData", "4:12|9:2:50|11:Mira:-1"},
		{"principal/mainData/menuLockData", "x"}, // a troca apagaria o comentário
		{"principal/playerData/0/tempTeleportPlayerStartMethod", "Outro"},
		{"principal/playerData/00/playerID", "1"},
		{"principal/playerData/PlayerData/playerID", "1"},
		{"principal/playerData/0/playerLocX", "abc"}, // vazio, mas decimal
		{"cenas/0/activeLists", "x"},                 // xsi:nil="true"
		{"cenas/1/activeLists", "x"},                 // xsi:nil="1"
		{"cenas/0/allScriptData/0/data", "x"},
		{"cenas/0/allScriptData/0/data/_optionLabels", "a\x01"},
		{"cenas/0/allScriptData/0/data/lastOption", "1.5"},
		{"cenas/0/allScriptData/0/data/outro", "1"},
	} {
		check := f.Doc.(Tree).CheckNode(xmlPath(c[0]), c[1])
		set := setNode(f, c[1], xmlPath(c[0])...)
		if check == nil || set == nil {
			t.Errorf("%s aceitou %.20q: CheckNode=%v SetNode=%v", c[0], c[1], check, set)
		}
	}
	if acText(t, f) != text {
		t.Error("uma edição recusada mudou o arquivo")
	}
}

func TestACXMLUnusualContent(t *testing.T) {
	f := decodeAC(t, "a.save", `XML<SaveData><mainData>solto<x a="1">1</x><y/><x><![CDATA[<2> ]]>&amp;</x><p:z q='>'></p:z><w> </w><u nil="true">007</u>`+
		`<fadeTime>INF</fadeTime><colourR> 1 </colourR><colourG/></mainData>`+
		`<playerData><a/><b/></playerData><extra><i>1</i><i>2</i></extra></SaveData>||<ArrayOfSingleLevelData><SingleLevelData><allScriptData>`+
		`<ScriptData><data>&lt;a&gt;&lt;b&gt;1&lt;/b&gt;&lt;/a&gt;</data></ScriptData>`+
		`<ScriptData><data><![CDATA[<a><b>1</b></a>]]></data></ScriptData>`+
		`<ScriptData><data>&lt;a&gt;&lt;b&gt;</data></ScriptData>`+
		`<ScriptData><data>&lt;!DOCTYPE a&gt;&lt;a&gt;&lt;b/&gt;&lt;/a&gt;</data></ScriptData>`+
		`<ScriptData><data>&lt;a&gt;&lt;data&gt;&amp;lt;c&amp;gt;&amp;lt;d/&amp;gt;&amp;lt;/c&amp;gt;&lt;/data&gt;&lt;/a&gt;</data></ScriptData>`+
		`<ScriptData><data>&lt;a&gt;&lt;b/&gt;&lt;/a&gt;sobra</data></ScriptData>`+
		`<ScriptData><data>&lt;a&gt;<!-- c -->&lt;b/&gt;&lt;/a&gt;</data></ScriptData>`+
		`<ScriptData><data>&lt;int&gt;5&lt;/int&gt;</data></ScriptData>`+
		`</allScriptData></SingleLevelData></ArrayOfSingleLevelData>`)
	for _, c := range []struct{ path, kind, value string }{
		{"principal/mainData/x", "number", "1"},
		{"principal/mainData/x (2)", "string", "<2> &"},
		{"principal/mainData/p:z", "string", ""},
		{"principal/mainData/w", "string", ""}, // o jogo descarta os espaços
		{"principal/mainData/u", "string", "007"},
		{"principal/mainData/fadeTime", "number", "INF"},
		{"principal/mainData/colourR", "number", " 1 "},
		{"principal/mainData/colourG", "number", ""},
		{"principal/playerData", "object", ""},
		{"principal/extra", "array", ""},
		{"principal/extra/1", "number", "2"},
		{"cenas/0/allScriptData/0/data/b", "number", "1"},
		// Editados por partes, estes não voltariam com os mesmos bytes: ficam como texto.
		{"cenas/0/allScriptData/1/data", "string", "<a><b>1</b></a>"},
		{"cenas/0/allScriptData/2/data", "string", "<a><b>"},
		{"cenas/0/allScriptData/3/data", "string", "<!DOCTYPE a><a><b/></a>"},
		{"cenas/0/allScriptData/4/data/data", "string", "<c><d/></c>"},
		{"cenas/0/allScriptData/5/data", "string", "<a><b/></a>sobra"},
		{"cenas/0/allScriptData/6/data", "string", "<a><b/></a>"},
		{"cenas/0/allScriptData/7/data", "string", "<int>5</int>"},
	} {
		if n := nodeAt(t, f, xmlPath(c.path)...); n.Kind != c.kind || n.Value != c.value {
			t.Errorf("%s: %+v", c.path, n)
		}
	}
	mustSetNode(t, f, "ab", "principal", "mainData", "x (2)")
	mustSetNode(t, f, "v", "principal", "mainData", "p:z")
	mustSetNode(t, f, "k", "principal", "mainData", "y")
	for _, key := range []string{"fadeTime", "colourR", "colourG"} {
		mustSetNode(t, f, "1.5", "principal", "mainData", key)
	}
	if text := acText(t, f); !strings.HasPrefix(text, `XML<SaveData><mainData>solto<x a="1">1</x><y>k</y><x>ab</x><p:z q='>'>v</p:z><w> </w><u nil="true">007</u>`+
		`<fadeTime>1.5</fadeTime><colourR>1.5</colourR><colourG>1.5</colourG></mainData>`) {
		t.Errorf("gravado: %s", text)
	}
}

func TestACXMLDamagedOrHostile(t *testing.T) {
	sample := string(readSample(t, acXMLSample))
	main, scenes, _ := strings.Cut(sample, "||")
	bomb := `<!DOCTYPE SaveData [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;">]>`
	for name, c := range map[string]struct{ text, want string }{
		"DTD":                  {strings.Replace(sample, "<SaveData", bomb+"<SaveData", 1), "DTD"},
		"DTD nas cenas":        {main + "||" + strings.Replace(scenes, "<Array", `<!DOCTYPE a SYSTEM "file:///etc/passwd"><Array`, 1), "DTD"},
		"DTD dentro da raiz":   {"XML<SaveData><a/><!DOCTYPE a></SaveData>", "DTD"},
		"entidade":             {strings.Replace(sample, "Porto", "&b;", 1), "XML inválido"},
		"marca trocada":        {strings.Replace(sample, "</mainData>", "</MainData>", 1), "XML inválido"},
		"caractere proibido":   {strings.Replace(sample, "Porto", "&#1;", 1), "XML inválido"},
		"outra codificação":    {strings.Replace(sample, "utf-8", "iso-8859-1", 1), "UTF-8"},
		"texto fora da raiz":   {strings.Replace(sample, "<SaveData", "abc<SaveData", 1), "XML inválido"},
		"cortado":              {main[:len(main)-3], "termina antes do fim"},
		"sem os dados da cena": {main + "||", "cena 0"},
		"cena cortada":         {sample[:len(sample)-3], "cena 0"},
		"sobras":               {sample + "||" + scenes, "danificado"},
		"aninhamento":          {"XML<SaveData>" + strings.Repeat("<a>", 1<<20), "aninhamento"},
		"elementos":            {"XML<SaveData>" + strings.Repeat("<a/>", maxXMLElements) + "</SaveData>", "elementos demais"},
		"tamanho":              {"XML<SaveData><a>" + strings.Repeat("a", maxXMLSize) + "</a></SaveData>", "16 MB"},
	} {
		_, err := Decode("a.save", []byte(c.text), &gamedb.DB{})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "Adventure Creator") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for n := len("XML<"); n < len(sample); n++ {
		if n == len(main) {
			continue // sem as cenas, o arquivo continua bem formado
		}
		if d, err := Decode("a.save", []byte(sample[:n]), &gamedb.DB{}); err == nil {
			t.Fatalf("abriu com %d dos %d bytes como %s", n, len(sample), d.Engine())
		}
	}
}

func TestACXMLLeavesOtherFilesAlone(t *testing.T) {
	for _, text := range []string{
		`<?xml version="1.0"?><save><gold>1</gold></save>`, `<save/>||<save/>`, "<SaveData><mainData/></SaveData>",
		"<ArrayOfSingleLevelData/>||<ArrayOfSingleLevelData/>", "XML", "XML abc", "<!DOCTYPE html><html></html>",
		"<SaveData><a></SaveData>||<ArrayOfSingleLevelData/>", "XML<x/>", "XML<x/>||{}", "XML<x", "XML<!DOCTYPE x><x/>", "XML<?xml encoding='utf-16'?><x/>", "XML<a>\n[a]\nb=1\n",
	} {
		for ext, want := range map[string]error{".dat": errNotJSON, ".ini": errNotINI, ".sav": wolf.ErrNotSave, ".es3": errES3Unreadable} {
			if _, err := Decode("a"+ext, []byte(text), &gamedb.DB{}); err != want {
				t.Errorf("%q em %s: %v", text, ext, err)
			}
		}
	}
	// Parecem um save danificado do Adventure Creator, mas são chaves de um ConfigFile.
	for _, text := range []string{"XML<SaveData>=1\n[a]\nb=1", "XML<SaveData/>||{}=1\n[a]\nb=1"} {
		d, err := Decode("a.cfg", []byte(text), &gamedb.DB{})
		if err != nil || d.Engine() != "Godot" {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func FuzzACXML(f *testing.F) {
	raw, err := os.ReadFile(acXMLSample)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Add([]byte("XML\uFEFF<SaveData><a b='/>'/><a><!-- x -->1</a><data>&lt;a&gt;&lt;b/&gt;&lt;/a&gt;</data><c><![CDATA[ ]]></c></SaveData>"))
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := openAC(data, container{outer: "none"})
		if err != nil || d.Container() != "XML" {
			return
		}
		if out, _ := d.Bytes(); !bytes.Equal(out, data) {
			t.Fatal("sem edição, o arquivo mudou")
		}
		(&File{Doc: d}).Export()
		tree := d.(*acDoc).withoutLists()
		leaves := nrbfLeaves(t, tree, nil)
		for i, leaf := range leaves[:min(len(leaves), 12)] {
			for _, v := range []string{"1", "w & <x>", "  ", "a\r\n", "0:1|1:2", "\x01"} {
				check := tree.CheckNode(leaf.path, v)
				set := tree.SetNode(slices.Clone(leaf.path), v)
				if (check == nil) != (set == nil) || leaf.ReadOnly && set == nil && v != leaf.Value {
					t.Fatalf("%v %q: CheckNode=%v SetNode=%v", leaf.path, v, check, set)
				}
				out, _ := tree.Bytes()
				again, err := openAC(out, container{outer: "none"})
				if err != nil {
					t.Fatalf("trocar %v por %q deixou o arquivo ilegível: %v", leaf.path, v, err)
				}
				if set != nil || leaf.Kind == "bool" {
					continue
				}
				now := nrbfLeaves(t, again.(*acDoc).withoutLists(), nil)
				if len(now) != len(leaves) || strings.TrimSuffix(now[i].Value, ".0") != v {
					t.Fatalf("trocar %v por %q mudou a árvore: %+v", leaf.path, v, now)
				}
			}
		}
	})
}

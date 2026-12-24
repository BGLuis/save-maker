package save

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/BGLuis/save-maker/pkg/ojson"
)

// O XML não diz o tipo dos campos, e o jogo recusa o arquivo inteiro se um deles não
// puder ser lido. Um campo fora destas listas vale pelo que parece: true, false, um
// número ou um texto.
// https://adventurecreator.org/scripting-guide/annotated.html (1.86.6)
var (
	acXMLTexts = acNames(`_activeKeyIDs _counts _IDs _linkedIDs _materialIDs _optionChosens _optionIDs _optionLabels
		_optionLineIDs _optionLocks _optionStates _values activeAssetLists activeInputsData activeLists
		ambienceQueueData buttonStates clipAssetID clipID collectedDocumentData collectionData controllerID
		currentSceneName customTokenData enabledStates globalObjectivesData hotspotName idleAnim
		inventoryData invInstanceData label lastAmbienceQueueData lastMusicQueueData
		lastOpenDocumentPagesData layerWeightData leftHandIKState linkedVariables localVariablesData
		menuElementVisibilityData menuJournalData menuLockData menuVisibilityData musicQueueData newName
		oldAmbienceTimeSamples oldMusicTimeSamples openSubSceneNames openSubScenes parameterData pathData
		playerIdleAnim playerObjectivesData playerPathData playerPortraitGraphic playerRunAnim
		playerRunSound playerSortingLayer playerSpeechLabel playerSpriteDirection playerTalkAnim
		playerWalkAnim playerWalkSound portraitGraphic previousSceneName rightHandIKState runAnim runSound
		runSounds runtimeVariablesData saveFileNames sceneName sortingLayer speechLabel spokenLinesData
		spriteDirection spriteDirectionData stateData talkAnim timelineAssetID timersData trackObjectData
		variablesData walkAnim walkSound walkSounds`)

	acXMLDecimals = acNames(`colourA colourB colourG colourR currentTime deltaPositionX deltaPositionY fadeAlpha
		fadeStartTime fadeTime followDistance followDistanceMax followFrequency fpCameraPitch headTargetX
		headTargetY headTargetZ LocX LocY LocZ mainCameraLocX mainCameraLocY mainCameraLocZ mainCameraRotX
		mainCameraRotY mainCameraRotZ maxVolume musicVolume originalFadeTime originalRelativeChangeTime
		originalRelativeVolume otherVolume overlayRectHeight overlayRectWidth overlayRectX overlayRectY
		playerLocX playerLocY playerLocZ playerRotY playerRunSpeed playerSpriteScale playerWalkSpeed
		positionX positionY relativeChangeTime relativeVolume RotW RotX RotY RotZ runSpeed ScaleX ScaleY
		ScaleZ sfxVolume shakeDuration shakeIntensity smoothVolume speechVolume splitAmountMain
		splitAmountOther spriteScale targetRelativeVolume timeScale tintIntensity trackValue walkSpeed`)

	// O jogo só aceita os nomes de uma enumeração, que o arquivo não traz.
	acXMLEnums = acNames("tempTeleportPlayerStartMethod heldHand")

	acXMLLists = acNames(`playerData playerScriptData persistentScriptData allScriptData allTransformData
		allSceneItemSpawnData attachmentPointDatas ` + acXMLScenes)

	acXMLRoots = acNames("SaveData OptionsData " + acXMLScenes)
)

const acXMLScenes = "ArrayOfSingleLevelData"

func acNames(names string) map[string]bool {
	out := map[string]bool{}
	for name := range strings.FieldsSeq(names) {
		out[name] = true
	}
	return out
}

const (
	maxXMLSize     = 16 << 20
	maxXMLElements = 1 << 20
	maxXMLDepth    = 100
)

var (
	errXMLSize   = fmt.Errorf("uma parte do save em XML passa de %d MB", maxXMLSize>>20)
	errXMLDTD    = errors.New("o XML declara um DTD, que o jogo não grava")
	errACXMLRoot = errors.New("o XML não tem os dados do Adventure Creator")
)

// xmlDoc é uma parte gravada pelo XmlSerializer do .NET. O texto original é a única
// cópia dos dados, e uma edição troca só o conteúdo do elemento dela. Os atributos,
// os comentários e o texto solto entre elementos, que o jogo ignora, não aparecem na
// árvore e continuam no arquivo.
type xmlDoc struct {
	raw  []byte
	root *xmlElem
	end  int // onde a raiz termina
}

type xmlElem struct {
	name       string
	start, end int // o conteúdo, entre a marca de abertura e a de fechamento
	empty      bool
	null       bool
	split      bool // tem um comentário ou uma instrução, que a troca do texto apagaria
	text       string
	kids       []*xmlElem
	list       bool
	index      map[string]int
	nested     *xmlDoc // o XML guardado como texto no campo data de cada componente da cena
}

func openACXML(text []byte) (acContent, error) {
	left := maxXMLElements
	return parseACXML(text, false, &left)
}

// xmlSize acha o fim da raiz. Num XML inválido, a parte é tudo o que resta.
func xmlSize(data []byte) int {
	if len(data) == 0 || data[0] != '<' {
		return 0
	}
	left := maxXMLElements
	d, err := parseACXML(data, false, &left)
	if err != nil {
		return len(data)
	}
	return d.end
}

// parseACXML lê até o fim da raiz e desconta de left os elementos que encontrar.
func parseACXML(data []byte, nested bool, left *int) (*xmlDoc, error) {
	d := xml.NewDecoder(bytes.NewReader(data[:min(len(data), maxXMLSize)]))
	// O que vem antes da raiz só é um erro de um save se a raiz for a do jogo.
	var early error
	d.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) {
		early = errors.New("o XML declara uma codificação que não é UTF-8")
		return input, nil
	}
	var open []*xmlElem
	var text []byte
	solid := false
	for {
		from := int(d.InputOffset())
		// Token juntaria o endereço do namespace ao nome, que precisa voltar igual.
		token, err := d.RawToken()
		to := int(d.InputOffset())
		if err != nil {
			if len(open) == 0 {
				return nil, errACXMLRoot
			}
			if to == maxXMLSize && len(data) > maxXMLSize {
				return nil, errXMLSize
			}
			if err == io.EOF || to == len(data) {
				return nil, errors.New("o XML termina antes do fim")
			}
			return nil, invalidXML(to)
		}
		var top *xmlElem
		if len(open) > 0 {
			top = open[len(open)-1]
		}
		switch t := token.(type) {
		case xml.Directive:
			if early = errXMLDTD; top != nil {
				return nil, early
			}
		case xml.StartElement:
			e := &xmlElem{name: xmlName(t.Name), start: to, empty: data[to-2] == '/'}
			if top == nil && !nested && !acXMLRoots[e.name] {
				return nil, errACXMLRoot
			}
			if early != nil {
				return nil, early
			}
			if len(open) == maxXMLDepth {
				return nil, errors.New("o XML tem aninhamento excessivo")
			}
			if *left--; *left < 0 {
				return nil, errors.New("o XML tem elementos demais")
			}
			for _, a := range t.Attr {
				if a.Name.Space != "" && a.Name.Local == "nil" && (a.Value == "true" || a.Value == "1") {
					e.null = true
				}
			}
			if top != nil {
				top.kids = append(top.kids, e)
			}
			open = append(open, e)
			text, solid = text[:0], false
		case xml.EndElement:
			if top == nil || top.name != xmlName(t.Name) {
				return nil, invalidXML(to)
			}
			top.end = from
			uniform := !slices.ContainsFunc(top.kids, func(k *xmlElem) bool { return k.name != top.kids[0].name })
			top.list = uniform && (len(top.kids) > 1 || acXMLLists[top.name])
			if len(top.kids) > 0 {
				top.setKeys()
			} else if solid {
				top.text = string(text)
				if !nested && top.name == "data" && !top.split {
					top.nested = openNestedXML(top.text, data[top.start:top.end], left)
				}
			}
			if open = open[:len(open)-1]; len(open) == 0 {
				return &xmlDoc{raw: data, root: top, end: to}, nil
			}
		case xml.CharData:
			if top == nil {
				if len(bytes.Trim(t, acSpace)) > 0 {
					early = invalidXML(to)
				}
				continue
			}
			text = append(text, t...)
			// O leitor do .NET descarta um texto só de espaços, mas não um CDATA.
			solid = solid || !isXMLSpace(string(t)) || bytes.HasPrefix(data[from:], []byte("<![CDATA["))
		default:
			if top != nil {
				top.split = true
			}
		}
	}
}

func invalidXML(pos int) error { return fmt.Errorf("XML inválido na posição %d", pos) }

// openNestedXML abre o texto de um campo que guarda outro XML, ou devolve nil se ele
// não voltaria com os mesmos bytes, e então continua como texto.
func openNestedXML(text string, content []byte, left *int) *xmlDoc {
	if !strings.HasPrefix(strings.TrimLeft(text, acSpace), "<") || xmlEscaper.Replace(text) != string(content) {
		return nil
	}
	d, err := parseACXML([]byte(text), true, left)
	if err != nil || len(d.root.kids) == 0 || strings.Trim(text[d.end:], acSpace) != "" {
		return nil
	}
	return d
}

func xmlName(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

func isXMLSpace(text string) bool { return strings.Trim(text, " \t\r\n") == "" }

// setKeys numera os nomes repetidos. O nome de um elemento não pode ter espaço nem
// parêntese, e por isso "nome (2)" nunca é o de outro.
func (e *xmlElem) setKeys() {
	if e.list {
		return
	}
	e.index = make(map[string]int, len(e.kids))
	seen := map[string]int{}
	for i, k := range e.kids {
		key := k.name
		if seen[key]++; seen[key] > 1 {
			key = fmt.Sprintf("%s (%d)", key, seen[key])
		}
		e.index[key] = i
	}
}

func (e *xmlElem) child(key string) *xmlElem {
	i, ok := e.index[key]
	if e.list {
		n, err := strconv.Atoi(key)
		i, ok = n, err == nil && n >= 0 && n < len(e.kids) && strconv.Itoa(n) == key
	}
	if !ok {
		return nil
	}
	return e.kids[i]
}

func (e *xmlElem) node(key string) Node {
	n := Node{Key: key}
	if e.nested != nil {
		e = e.nested.root
		n.Type = e.name
	}
	switch {
	case e.list:
		n.Kind, n.Children = "array", len(e.kids)
		return n
	case len(e.kids) > 0:
		n.Kind, n.Children = "object", len(e.kids)
		return n
	case e.null:
		n.Kind, n.ReadOnly = "null", true
		return n
	}
	n.Value, n.ReadOnly = e.text, e.split || acXMLEnums[e.name]
	v, _ := convert(nil, e.text)
	number, isNumber := v.(ojson.Number)
	isNumber = isNumber && string(number) == e.text
	switch {
	case acXMLTexts[e.name]:
		n.Kind = "string"
	case e.text == "true" || e.text == "false":
		n.Kind = "bool"
	case acXMLDecimals[e.name]:
		n.Kind = "number"
		// O jogo grava 1 em um campo decimal, e o .0 mostra que ele não é um inteiro.
		if isNumber && !isDecimal(e.text) {
			n.Value += ".0"
		}
	case isNumber:
		n.Kind = "number"
	default:
		n.Kind = "string"
	}
	return n
}

// find devolve o elemento em path e, se ele estiver no XML guardado em um campo data,
// esse campo.
func (d *xmlDoc) find(path []string) (e, field *xmlElem, err error) {
	e = d.root
	for i, key := range path {
		if e = e.child(key); e == nil {
			return nil, nil, fmt.Errorf("caminho %q não existe", strings.Join(path, "."))
		}
		if e.nested != nil && i < len(path)-1 {
			field, e = e, e.nested.root
		}
	}
	return e, field, nil
}

func (d *xmlDoc) Children(path []string) ([]Node, error) {
	e, _, err := d.find(path)
	if err != nil {
		return nil, err
	}
	if e.nested != nil {
		e = e.nested.root
	}
	nodes := make([]Node, len(e.kids))
	if e.list {
		for i, k := range e.kids {
			nodes[i] = k.node(strconv.Itoa(i))
		}
		return nodes, nil
	}
	for key, i := range e.index {
		nodes[i] = e.kids[i].node(key)
	}
	return nodes, nil
}

func (d *xmlDoc) Bytes() ([]byte, error) { return d.raw, nil }

func (d *xmlDoc) CheckNode(path []string, value string) error {
	_, err := d.edited(path, value)
	return err
}

func (d *xmlDoc) SetNode(path []string, value string) error {
	raw, err := d.edited(path, value)
	if err != nil {
		return err
	}
	left := maxXMLElements
	next, err := parseACXML(raw, false, &left)
	if err != nil {
		return err
	}
	*d = *next
	return nil
}

// edited devolve o texto da parte com o valor em path trocado.
func (d *xmlDoc) edited(path []string, value string) ([]byte, error) {
	if len(path) == 0 {
		return nil, errors.New("a raiz não pode ser trocada")
	}
	e, field, err := d.find(path)
	if err != nil {
		return nil, err
	}
	n := e.node("")
	switch {
	case n.Kind == "object" || n.Kind == "array":
		return nil, errors.New("só valores simples podem ser trocados")
	case value == n.Value:
		return d.raw, nil
	case n.ReadOnly:
		return nil, ErrUnsupported
	case n.Kind == "bool":
		v, err := convert(true, value)
		if err != nil {
			return nil, err
		}
		value = fmt.Sprint(v)
	case n.Kind == "number":
		current := n.Value
		if acXMLDecimals[e.name] {
			current = "0.0"
		}
		if value, err = acNumber(value, current); err != nil {
			return nil, err
		}
		// Sem parte decimal, o jogo grava 2, e não 2.0.
		if acXMLDecimals[e.name] {
			value = strings.TrimSuffix(value, ".0")
		}
	default:
		if value, err = xmlText(value); err != nil {
			return nil, err
		}
	}
	raw := d.raw
	if field != nil {
		e, value = field, xmlEscaper.Replace(string(e.replace(field.nested.raw, value)))
	}
	if raw = e.replace(raw, value); len(raw) > maxXMLSize {
		return nil, errXMLSize
	}
	return raw, nil
}

// replace troca o conteúdo do elemento em raw por content, já com os escapes.
func (e *xmlElem) replace(raw []byte, content string) []byte {
	if !e.empty {
		return slices.Concat(raw[:e.start], []byte(content), raw[e.end:])
	}
	if content == "" {
		return raw
	}
	tag := bytes.TrimRight(raw[:e.start-len("/>")], " \t\r\n")
	return slices.Concat(tag, []byte(">"+content+"</"+e.name+">"), raw[e.start:])
}

// O XML troca por \n um \r que não esteja escrito como referência.
var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")

func xmlText(value string) (string, error) {
	if !utf8.ValidString(value) {
		return "", errors.New("o texto não é UTF-8 válido")
	}
	for _, r := range value {
		if r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
			return "", fmt.Errorf("o XML não aceita o caractere %U", r)
		}
	}
	if value == "" || !isXMLSpace(value) {
		return xmlEscaper.Replace(value), nil
	}
	// O jogo leria como vazio um texto só de espaços fora de um CDATA, e dentro dele o
	// XML troca \r por \n.
	if strings.Contains(value, "\r") {
		return "", errors.New("o XML não guarda um texto só de espaços com um retorno de carro")
	}
	return "<![CDATA[" + value + "]]>", nil
}

package ini

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

// line é a regra de valor mais simples: tudo até o fim da linha.
func line(data []byte) func(int) (int, error) {
	return func(start int) (int, error) {
		end := lineEnd(data, start)
		return start + len(bytes.TrimRight(data[start:end], " \r")), nil
	}
}

func TestParseFindsValuesInPlace(t *testing.T) {
	data := []byte("; topo\r\nsolta=0\r\n\r\n[ a \\] b ]  ; nota\n  x = 1 2 \n\"k=\\\"\"=v\n[c]\ny=")
	entries, err := Parse(data, ";", line(data))
	if err != nil {
		t.Fatal(err)
	}
	var got [][3]string
	for _, e := range entries {
		got = append(got, [3]string{e.Section, e.Key, string(data[e.Start:e.End])})
	}
	want := [][3]string{{"", "solta", "0"}, {`a \] b`, "x", "1 2"}, {`a \] b`, `"k=\""`, "v"}, {"c", "y", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Para o Godot, # não é um comentário; para o GameMaker, é, mas também pode estar
// no nome de uma chave.
func TestCommentCharactersDependOnTheEngine(t *testing.T) {
	data := []byte("# nota\n[a]\nitem#1=x # nota\n")
	value := func(start int) (int, error) { return start + 1, nil }
	if e, err := Parse(data, ";#", value); err != nil || len(e) != 1 || e[0].Key != "item#1" {
		t.Errorf("%v %v", e, err)
	}
	if _, err := Parse(data, ";", value); err == nil {
		t.Error("# foi aceito como comentário")
	}
}

func TestParseRefusesWhatIsNotINI(t *testing.T) {
	for _, text := range []string{"texto corrido", "[aberta\na=1", "[]\na=1", "=1", "a\n=1", "a;b=1", "\"a=1", "\"a\" b\"=1", "[a] b\n"} {
		if e, err := Parse([]byte(text), ";", line([]byte(text))); err == nil {
			t.Errorf("%q abriu: %v", text, e)
		}
	}
	want := errors.New("valor ruim")
	_, err := Parse([]byte("[a]\nb=1\n"), ";", func(int) (int, error) { return 0, want })
	if !errors.Is(err, want) || err.Error() != "linha 2: valor ruim" {
		t.Error(err)
	}
}

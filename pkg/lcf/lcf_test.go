package lcf

import (
	"bytes"
	"testing"
)

func TestInts(t *testing.T) {
	for v, want := range map[int][]byte{
		0:     {0},
		127:   {0x7F},
		128:   {0x81, 0x00},
		1220:  {0x89, 0x44},
		16384: {0x81, 0x80, 0x00},
		-1:    {0x8F, 0xFF, 0xFF, 0xFF, 0x7F},
	} {
		got := AppendInt(nil, v)
		if !bytes.Equal(got, want) {
			t.Errorf("%d: got %x want %x", v, got, want)
		}
		back, n, err := ReadInt(got)
		if err != nil || back != v || n != len(want) {
			t.Errorf("%d: leitura deu %d (%d bytes, %v)", v, back, n, err)
		}
	}
}

func TestSetKeepsFieldsSorted(t *testing.T) {
	s := Struct{{1, []byte{1}}, {5, []byte{5}}}
	s.SetInt(3, 128)
	s.SetInt(5, 9)
	want := []byte{1, 1, 1, 3, 2, 0x81, 0, 5, 1, 9}
	if !bytes.Equal(s.Bytes(), want) {
		t.Fatalf("got %x want %x", s.Bytes(), want)
	}
}

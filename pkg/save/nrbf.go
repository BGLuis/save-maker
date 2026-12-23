package save

import (
	"github.com/BGLuis/save-maker/pkg/nrbf"
)

// nrbfDoc é um save do BinaryFormatter, usado em jogos da Unity e do .NET.
type nrbfDoc struct {
	TreeOnly
	file *nrbf.File
	box  container
}

func openNRBF(data []byte, box container) (Document, error) {
	d := &nrbfDoc{box: box}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *nrbfDoc) Engine() string            { return "Unity/.NET (BinaryFormatter)" }
func (d *nrbfDoc) Container() string         { return d.box.describe("NRBF") }
func (d *nrbfDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.file.Bytes()), nil }
func (d *nrbfDoc) snapshot() ([]byte, error) { return d.file.Bytes(), nil }

func (d *nrbfDoc) restore(data []byte) error {
	f, err := nrbf.Parse(data)
	if err != nil {
		return err
	}
	d.file = f
	return nil
}

func (d *nrbfDoc) Children(path []string) ([]Node, error) {
	children, err := d.file.Children(path)
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, len(children))
	for i, c := range children {
		nodes[i] = Node{Key: c.Key, Kind: c.Kind, Value: c.Value, Children: c.Children, ReadOnly: c.ReadOnly}
	}
	return nodes, nil
}

func (d *nrbfDoc) SetNode(path []string, value string) error { return d.file.Set(path, value) }

func (d *nrbfDoc) CheckNode(path []string, value string) error { return d.file.Check(path, value) }

package save

import "github.com/BGLuis/save-maker/pkg/godot"

// godotDoc é um save do Godot 4, em ConfigFile ou gravado por store_var.
type godotDoc struct {
	TreeOnly
	box  container
	file *godot.File
}

func openGodot(data []byte, box container) (Document, error) {
	f, err := godot.Parse(data)
	if err != nil {
		return nil, err
	}
	return &godotDoc{box: box, file: f}, nil
}

func (d *godotDoc) Engine() string            { return "Godot" }
func (d *godotDoc) Bytes() ([]byte, error)    { return d.box.wrap(d.file.Bytes()), nil }
func (d *godotDoc) snapshot() ([]byte, error) { return d.file.Bytes(), nil }

func (d *godotDoc) Container() string {
	if d.file.Binary {
		return d.box.describe("Variant binário")
	}
	return d.box.describe("ConfigFile")
}

func (d *godotDoc) restore(data []byte) error {
	f, err := godot.Parse(data)
	if err != nil {
		return err
	}
	d.file = f
	return nil
}

func (d *godotDoc) Children(path []string) ([]Node, error) {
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

func (d *godotDoc) SetNode(path []string, value string) error { return d.file.Set(path, value) }

func (d *godotDoc) CheckNode(path []string, value string) error { return d.file.Check(path, value) }

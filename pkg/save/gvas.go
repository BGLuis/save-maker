package save

import "github.com/BGLuis/save-maker/pkg/gvas"

// gvasDoc é um save da Unreal Engine 4 ou 5.
type gvasDoc struct {
	TreeOnly
	box  container
	pal  *palworld // o contêiner do Palworld, se houver
	file *gvas.File
}

func openGVAS(data []byte, box container) (Document, error) {
	d := &gvasDoc{box: box}
	if err := d.restore(data); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *gvasDoc) Engine() string            { return "Unreal Engine " + d.file.Version() }
func (d *gvasDoc) snapshot() ([]byte, error) { return d.file.Bytes(), nil }

func (d *gvasDoc) Container() string {
	if d.pal != nil {
		return d.box.describe(d.pal.mark(d.file) + " + GVAS")
	}
	return d.box.describe("GVAS")
}

func (d *gvasDoc) Bytes() ([]byte, error) {
	if d.pal != nil {
		return d.box.wrap(d.pal.wrap(d.file)), nil
	}
	return d.box.wrap(d.file.Bytes()), nil
}

func (d *gvasDoc) restore(data []byte) error {
	f, err := gvas.Parse(data)
	if err != nil {
		return err
	}
	d.file = f
	return nil
}

func (d *gvasDoc) Children(path []string) ([]Node, error) {
	children, err := d.file.Children(path)
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, len(children))
	for i, c := range children {
		nodes[i] = Node{Key: c.Key, Kind: c.Kind, Type: c.Type, Value: c.Value, Children: c.Children, ReadOnly: c.ReadOnly}
	}
	return nodes, nil
}

func (d *gvasDoc) SetNode(path []string, value string) error { return d.file.Set(path, value) }

func (d *gvasDoc) CheckNode(path []string, value string) error { return d.file.Check(path, value) }

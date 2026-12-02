// Package yamlstore edits YAML files in place without destroying them.
//
// Contract files are human artefacts: they carry the schema header comment,
// inline notes and deliberate key ordering. Rewriting them from a decoded struct
// would silently delete all of that, so every mutation goes through the YAML
// node tree instead.
package yamlstore

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Doc is a loaded YAML document that can be mutated and saved.
type Doc struct {
	path string
	node *yaml.Node
}

// Change is one field assignment inside a sequence element.
type Change struct {
	Key   string
	Value any
}

// Load reads a YAML document, preserving comments and key order.
func Load(path string) (*Doc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) == 0 {
		return nil, fmt.Errorf("%s: document is empty", path)
	}
	return &Doc{path: path, node: &node}, nil
}

// Bytes encodes the document.
func (d *Doc) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(d.node); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Save writes the document back to its source path.
func (d *Doc) Save() error {
	data, err := d.Bytes()
	if err != nil {
		return err
	}
	info, err := os.Stat(d.path)
	if err != nil {
		return err
	}
	return os.WriteFile(d.path, data, info.Mode().Perm())
}

// Set assigns a top-level key, keeping any comment attached to the key.
func (d *Doc) Set(key string, value any) error {
	m, err := d.mapping()
	if err != nil {
		return err
	}
	return setInMapping(m, key, value)
}

// Delete removes a top-level key.
func (d *Doc) Delete(key string) error {
	m, err := d.mapping()
	if err != nil {
		return err
	}
	deleteInMapping(m, key)
	return nil
}

// SetInSequence updates fields of the sequence element whose matchKey equals
// matchValue. Missing fields are appended to that element.
func (d *Doc) SetInSequence(seqKey, matchKey, matchValue string, changes ...Change) error {
	item, err := d.sequenceItem(seqKey, matchKey, matchValue)
	if err != nil {
		return err
	}
	for _, ch := range changes {
		if err := setInMapping(item, ch.Key, ch.Value); err != nil {
			return err
		}
	}
	return nil
}

// AppendToSequence appends a value to a top-level sequence, creating it when
// absent.
func (d *Doc) AppendToSequence(seqKey string, value any) error {
	m, err := d.mapping()
	if err != nil {
		return err
	}
	node, err := encode(value)
	if err != nil {
		return err
	}

	idx := findKey(m, seqKey)
	if idx < 0 {
		k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seqKey}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		seq.Content = append(seq.Content, node)
		m.Content = append(m.Content, k, seq)
		return nil
	}

	seq := m.Content[idx]
	if seq.Kind == yaml.ScalarNode && seq.Tag == "!!null" {
		seq.Kind = yaml.SequenceNode
		seq.Tag = "!!seq"
	}
	if seq.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s is not a sequence", seqKey)
	}
	seq.Content = append(seq.Content, node)
	return nil
}

func (d *Doc) mapping() (*yaml.Node, error) {
	root := d.node
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			return nil, errors.New("empty document")
		}
		root = root.Content[0]
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("document root is not a mapping")
	}
	return root, nil
}

func (d *Doc) sequenceItem(seqKey, matchKey, matchValue string) (*yaml.Node, error) {
	m, err := d.mapping()
	if err != nil {
		return nil, err
	}
	idx := findKey(m, seqKey)
	if idx < 0 {
		return nil, fmt.Errorf("no %s sequence", seqKey)
	}
	seq := m.Content[idx]
	if seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s is not a sequence", seqKey)
	}
	for _, item := range seq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if v, ok := mappingString(item, matchKey); ok && v == matchValue {
			return item, nil
		}
	}
	return nil, fmt.Errorf("no %s with %s %q", seqKey, matchKey, matchValue)
}

func findKey(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i + 1
		}
	}
	return -1
}

func mappingString(m *yaml.Node, key string) (string, bool) {
	idx := findKey(m, key)
	if idx < 0 {
		return "", false
	}
	return m.Content[idx].Value, true
}

func setInMapping(m *yaml.Node, key string, value any) error {
	node, err := encode(value)
	if err != nil {
		return err
	}
	idx := findKey(m, key)
	if idx < 0 {
		k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
		m.Content = append(m.Content, k, node)
		return nil
	}
	// Preserve comments that were attached to the replaced value.
	node.HeadComment = m.Content[idx].HeadComment
	node.FootComment = m.Content[idx].FootComment
	node.LineComment = m.Content[idx].LineComment
	m.Content[idx] = node
	return nil
}

func deleteInMapping(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func encode(value any) (*yaml.Node, error) {
	node := &yaml.Node{}
	if err := node.Encode(value); err != nil {
		return nil, err
	}
	return node, nil
}

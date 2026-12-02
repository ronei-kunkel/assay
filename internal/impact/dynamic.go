package impact

import (
	"encoding/json"
	"os"
)

// DynamicGraph is the recorded runtime graph: which test packages executed
// which packages. It closes the gap the compiler cannot see (reflection, init
// side effects, plugin wiring).
//
// It is bound to a tree fingerprint, because an old runtime graph describes old
// behaviour.
type DynamicGraph struct {
	Tree        string              `json:"tree"`
	Dirty       bool                `json:"dirty"`
	Changes     string              `json:"changes_digest"`
	GeneratedAt string              `json:"generated_at"`
	Edges       map[string][]string `json:"edges"`
}

// Current reports whether the graph still describes this tree.
func (d *DynamicGraph) Current(tree string, dirty bool, changes string) bool {
	return d.Tree == tree && d.Dirty == dirty && d.Changes == changes
}

// LoadDynamic reads a recorded runtime graph.
func LoadDynamic(path string) (*DynamicGraph, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d DynamicGraph
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// SaveDynamic writes a runtime graph.
func SaveDynamic(path string, d *DynamicGraph) error {
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

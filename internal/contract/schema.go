// Package contract exposes the embedded JSON Schema for editor integration.
package contract

import (
	_ "embed"
	"os"
	"path/filepath"
)

//go:embed schema/v1alpha1.json
var schemaJSON []byte

// SchemaJSON returns the JSON Schema for the current contract version.
func SchemaJSON() []byte {
	return schemaJSON
}

// WriteSchema writes the schema to path, creating parent directories.
func WriteSchema(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, schemaJSON, 0o644)
}

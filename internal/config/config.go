// Package config loads and writes repository-level assay configuration.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// APIVersion is the config document version.
	APIVersion = "assay.dev/v1alpha1"
	// Kind is the config document kind.
	Kind = "Config"
	// Dir is the repository directory that holds assay state.
	Dir = ".assay"
	// File is the config file, relative to the repository root.
	File = ".assay/config.yaml"
)

// Config is the repository's assay configuration.
type Config struct {
	APIVersion string    `yaml:"apiVersion" json:"apiVersion"`
	Kind       string    `yaml:"kind" json:"kind"`
	Contracts  string    `yaml:"contracts" json:"contracts"`
	Languages  []string  `yaml:"languages" json:"languages"`
	Binding    Binding   `yaml:"binding" json:"binding"`
	Approval   Approval  `yaml:"approval" json:"approval"`
	Selection  Selection `yaml:"selection" json:"selection"`
}

// Selection controls which paths cannot affect tests. It is an efficiency list,
// never an authority list: .go files are always attributed regardless of what
// is configured here.
type Selection struct {
	Ignore []string `yaml:"ignore" json:"ignore"`
}

// Approval controls the evidence required of a human signature.
type Approval struct {
	// ReviewSecondsPerItem is the minimum plausible reading time per semantic
	// item. Zero disables the rubber-stamp heuristic.
	ReviewSecondsPerItem int `yaml:"review_seconds_per_item" json:"review_seconds_per_item"`
	// ReviewFloorSeconds is the minimum window regardless of item count.
	ReviewFloorSeconds int `yaml:"review_floor_seconds" json:"review_floor_seconds"`
}

// Binding controls the obligation/test drift check.
type Binding struct {
	// Enforce turns both drift directions (declared-but-unbound and
	// bound-but-undeclared) into errors.
	Enforce bool `yaml:"enforce" json:"enforce"`
	// Scanners lists the language scanners to run.
	Scanners []string `yaml:"scanners" json:"scanners"`
}

// Default returns the configuration used when no file exists.
func Default() *Config {
	return &Config{
		APIVersion: APIVersion,
		Kind:       Kind,
		Contracts:  "changes",
		Languages:  nil,
		Binding:    Binding{Enforce: true, Scanners: []string{"go"}},
		Approval:   Approval{ReviewSecondsPerItem: 10, ReviewFloorSeconds: 30},
		Selection:  Selection{Ignore: DefaultIgnore()},
	}
}

// DefaultIgnore lists paths that provably cannot affect a Go test binary.
func DefaultIgnore() []string {
	return []string{
		"docs/",
		"changes/",
		".github/",
		".assay/",
		".git/",
		".gitignore",
		".gitattributes",
		".editorconfig",
		"CODEOWNERS",
		"LICENSE",
		"LICENSE.*",
		"*.md",
		"*.png",
		"*.jpg",
		"*.jpeg",
		"*.gif",
		"*.svg",
	}
}

// Load reads <root>/.assay/config.yaml. A missing file is not an error: it
// returns the defaults.
func Load(root string) (*Config, error) {
	path := filepath.Join(root, File)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return nil, err
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	cfg := Default()
	// Decode over the defaults so omitted keys keep their default.
	cfg.Binding.Scanners = nil
	if err := dec.Decode(cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return Default(), nil
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Contracts == "" {
		cfg.Contracts = Default().Contracts
	}
	if len(cfg.Binding.Scanners) == 0 {
		cfg.Binding.Scanners = Default().Binding.Scanners
	}
	if len(cfg.Selection.Ignore) == 0 {
		cfg.Selection.Ignore = DefaultIgnore()
	}
	return cfg, nil
}

// Save writes the configuration, creating parent directories.
func Save(root string, cfg *Config) error {
	path := filepath.Join(root, File)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	header := "# assay repository configuration\n"
	return os.WriteFile(path, append([]byte(header), buf.Bytes()...), 0o644)
}

// SupportsBindingCheck reports whether at least one configured scanner is
// known to this binary.
func (c *Config) SupportsBindingCheck() bool {
	for _, s := range c.Binding.Scanners {
		if strings.EqualFold(s, "go") {
			return true
		}
	}
	return false
}

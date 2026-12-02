package contract

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// Load reads and strictly decodes a contract from disk.
//
// Strict decoding is non-negotiable: an unknown field is almost always a
// typo'd key, and a typo'd key means a declaration that silently does nothing.
func Load(path string) (*Contract, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Decode strictly decodes a contract from bytes.
func Decode(data []byte) (*Contract, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	var c Contract
	if err := dec.Decode(&c); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("document is empty")
		}
		return nil, err
	}

	// Reject a second YAML document: one file, one contract.
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, errors.New("unexpected second YAML document")
	} else if !errors.Is(err, io.EOF) {
		return nil, err
	}

	return &c, nil
}

// Marshal encodes a contract as YAML with two-space indentation.
func Marshal(c *Contract) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

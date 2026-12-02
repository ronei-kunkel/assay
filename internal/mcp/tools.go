package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Tool is the wire shape of a tool description.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type toolSpec struct {
	name        string
	description string
	schema      json.RawMessage
	args        func(json.RawMessage) ([]string, error)
}

func tools() []Tool {
	specs := toolSpecs()
	out := make([]Tool, 0, len(specs))
	for _, s := range specs {
		out = append(out, Tool{Name: s.name, Description: s.description, InputSchema: s.schema})
	}
	return out
}

func findTool(name string) (toolSpec, bool) {
	for _, s := range toolSpecs() {
		if s.name == name {
			return s, true
		}
	}
	return toolSpec{}, false
}

// toolSpecs is the whole read-only surface. There is intentionally no tool for
// approve, decide, raise, state, waive or verify: those are human actions or
// expensive runs, and an agent must not be able to skip them.
func toolSpecs() []toolSpec {
	return []toolSpec{
		{
			name:        "next",
			description: "The legal actions for the current contract, with ready-to-run commands and the reason for every blocked action.",
			schema:      schema(`"contract":{"type":"string","description":"Contract path. Omit when the repository has exactly one."}`),
			args:        nextArgs,
		},
		{
			name:        "validate",
			description: "Validate every contract: structure, semantics and obligation/test bindings.",
			schema:      schema(""),
			args: func(json.RawMessage) ([]string, error) {
				return []string{"contract", "validate", "--all", "--json"}, nil
			},
		},
		{
			name:        "select",
			description: "Fail-closed test selection for the changeset. Running it never changes the repository.",
			schema:      schema(`"base":{"type":"string","description":"Git ref the working tree is compared against. Defaults to HEAD."}`),
			args:        func(raw json.RawMessage) ([]string, error) { return withBase(raw, "select") },
		},
		{
			name:        "test",
			description: "Run the selected tests for the contract that authorises the changeset.",
			schema:      schema(`"base":{"type":"string","description":"Git ref the working tree is compared against. Defaults to HEAD."}`),
			args:        func(raw json.RawMessage) ([]string, error) { return withBase(raw, "test") },
		},
		{
			name:        "contracts",
			description: "List contracts, optionally filtered by state.",
			schema:      schema(`"state":{"type":"string","description":"Comma-separated state filter, e.g. approved,implementing."}`),
			args:        contractsArgs,
		},
		{
			name:        "gate",
			description: "Judge every contract that claims readiness against its evidence. Draft contracts are pending, not blocked.",
			schema:      schema(""),
			args: func(json.RawMessage) ([]string, error) {
				return []string{"gate", "--all", "--json"}, nil
			},
		},
	}
}

func schema(props string) json.RawMessage {
	body := `{"type":"object","properties":{` + props + `},"additionalProperties":false}`
	return json.RawMessage(body)
}

func nextArgs(raw json.RawMessage) ([]string, error) {
	var a struct {
		Contract string `json:"contract"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	args := []string{"next"}
	if a.Contract != "" {
		if err := safePath(a.Contract); err != nil {
			return nil, err
		}
		args = append(args, a.Contract)
	}
	return append(args, "--json"), nil
}

func withBase(raw json.RawMessage, command string) ([]string, error) {
	var a struct {
		Base string `json:"base"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	base := a.Base
	if base == "" {
		base = "HEAD"
	}
	if err := safePath(base); err != nil {
		return nil, err
	}
	return []string{command, "--base", base, "--json"}, nil
}

var stateRE = regexp.MustCompile(`^[a-z_,]+$`)

func contractsArgs(raw json.RawMessage) ([]string, error) {
	var a struct {
		State string `json:"state"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	args := []string{"contracts", "--json"}
	if a.State != "" {
		if !stateRE.MatchString(a.State) {
			return nil, fmt.Errorf("state must match %s", stateRE)
		}
		args = append(args, "--state", a.State)
	}
	return args, nil
}

func decodeArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// safePath rejects values that could be read as flags. Arguments are always
// passed as argv, never through a shell, but a leading dash would still be
// parsed as a flag by the CLI.
func safePath(v string) error {
	if strings.HasPrefix(v, "-") {
		return fmt.Errorf("value %q must not start with '-'", v)
	}
	if strings.ContainsAny(v, "\n\r\x00") {
		return fmt.Errorf("value must be a single line")
	}
	return nil
}

// Package scaffold renders new change contracts.
package scaffold

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/ronei-kunkel/assay/internal/contract"
)

// Params describes a contract being scaffolded.
type Params struct {
	ID         string
	Title      string
	Tier       contract.Tier
	Problem    string
	SchemaPath string // relative from the contract file to .assay/schema.json
	Author     string
	CreatedAt  string
}

const skeleton = `# yaml-language-server: $schema={{ .SchemaPath }}
apiVersion: {{ .APIVersion }}
kind: {{ .Kind }}
id: {{ .ID }}
title: {{ q .Title }}
state: {{ .State }}
meta:
  created_at: {{ .CreatedAt }}
{{- if .Author }}
  author: {{ q .Author }}
{{- end }}
risk:
  tier: {{ .Tier }}
  dimensions: []
intent:
  problem: {{ q .Problem }}
  expected_behavior:
    - "TODO: state the observable behaviour a reviewer can judge"
  non_goals:
    - "TODO: state what explicitly does not change"
surfaces:
  components: []
invariants:
  - id: I1
    criticality: must
    statement: "TODO: state a proposition that must never stop being true"
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "TODO: state a concrete scenario that demonstrates I1"
`

// Render produces the YAML skeleton for a new contract.
func Render(p Params) ([]byte, error) {
	if p.Tier == "" {
		p.Tier = contract.TierLow
	}
	if strings.TrimSpace(p.Problem) == "" {
		p.Problem = "TODO: describe the problem this change solves"
	}
	if strings.TrimSpace(p.SchemaPath) == "" {
		p.SchemaPath = "../.assay/schema.json"
	}

	tmpl, err := template.New("contract").Funcs(template.FuncMap{"q": yamlString}).Parse(skeleton)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	err = tmpl.Execute(&buf, map[string]any{
		"APIVersion": contract.APIVersion,
		"Kind":       contract.Kind,
		"State":      contract.StateDraft,
		"ID":         p.ID,
		"Title":      p.Title,
		"Tier":       p.Tier,
		"Problem":    p.Problem,
		"SchemaPath": p.SchemaPath,
		"Author":     p.Author,
		"CreatedAt":  p.CreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SchemaPathFor returns the path of the schema relative to the contract file
// located at contractPath, rooted at repoRoot.
func SchemaPathFor(repoRoot, contractPath string) string {
	rel, err := filepath.Rel(filepath.Dir(contractPath), filepath.Join(repoRoot, contract.SchemaRelPath))
	if err != nil {
		return "../" + contract.SchemaRelPath
	}
	return filepath.ToSlash(rel)
}

// yamlString renders s as a double-quoted YAML scalar.
func yamlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// ValidateID reports whether id is safe to use as a file name.
func ValidateID(id string) error {
	if id == "" {
		return fmt.Errorf("id is required")
	}
	if strings.ContainsAny(id, `/\:*?"<>| `) {
		return fmt.Errorf("id must not contain path separators, spaces or quotes")
	}
	return nil
}

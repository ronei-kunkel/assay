// Package policy turns a tier into the evidence a changeset must produce.
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
)

// Constants for the policy document.
const (
	APIVersion = "assay.dev/v1alpha1"
	Kind       = "Policy"
	File       = ".assay/policy.yaml"
)

// Policy is the repository's tier table.
type Policy struct {
	APIVersion string          `yaml:"apiVersion" json:"apiVersion"`
	Kind       string          `yaml:"kind" json:"kind"`
	Tiers      map[string]Tier `yaml:"tiers" json:"tiers"`
}

// Tier is what one tier demands from the evidence.
type Tier struct {
	CoverageMin    *float64 `yaml:"coverage_min,omitempty" json:"coverage_min,omitempty"`
	MutationMin    *float64 `yaml:"mutation_min,omitempty" json:"mutation_min,omitempty"`
	RequireChecks  []string `yaml:"require_checks,omitempty" json:"require_checks,omitempty"`
	RequireWaivers bool     `yaml:"require_waivers,omitempty" json:"require_waivers,omitempty"`
	ForbidWidened  bool     `yaml:"forbid_widened,omitempty" json:"forbid_widened,omitempty"`
}

func f(v float64) *float64 { return &v }

// Default is the built-in policy used when no file exists.
//
// The numbers are deliberately conservative: they encode what this project is
// willing to defend, not what was easy to pass.
func Default() *Policy {
	return &Policy{
		APIVersion: APIVersion,
		Kind:       Kind,
		Tiers: map[string]Tier{
			"low": {
				CoverageMin: f(0),
			},
			"medium": {
				CoverageMin:   f(0.70),
				MutationMin:   f(0.70),
				RequireChecks: []string{"go vet"},
			},
			"high": {
				CoverageMin:    f(0.80),
				MutationMin:    f(0.90),
				RequireChecks:  []string{"go vet", "gofmt"},
				RequireWaivers: true,
				ForbidWidened:  true,
			},
		},
	}
}

// DefaultFor returns defaults that match the repository's languages. A Go
// repository gets Go checks; a TypeScript repository does not get checks it
// cannot run, and starts with no mutation requirement because no TypeScript
// mutator exists yet.
func DefaultFor(languages []string) *Policy {
	hasGo, hasTS := false, false
	for _, l := range languages {
		switch strings.ToLower(strings.TrimSpace(l)) {
		case "go":
			hasGo = true
		case "typescript", "ts", "javascript", "js":
			hasTS = true
		}
	}
	if hasGo || !hasTS {
		return Default()
	}
	return &Policy{
		APIVersion: APIVersion,
		Kind:       Kind,
		Tiers: map[string]Tier{
			"low": {
				CoverageMin: f(0),
			},
			"medium": {
				CoverageMin: f(0.70),
				MutationMin: f(0.70),
			},
			"high": {
				CoverageMin:    f(0.80),
				MutationMin:    f(0.90),
				RequireWaivers: true,
				ForbidWidened:  true,
			},
		},
	}
}

// Load reads .assay/policy.yaml, falling back to the defaults.
func Load(root string) (*Policy, error) {
	path := filepath.Join(root, File)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return nil, err
	}
	var p Policy
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if p.APIVersion != APIVersion || p.Kind != Kind {
		return nil, fmt.Errorf("%s: want %s %s", path, APIVersion, Kind)
	}
	if len(p.Tiers) == 0 {
		return nil, fmt.Errorf("%s: no tiers defined", path)
	}
	return &p, nil
}

// Save writes the policy.
func Save(root string, p *Policy) error {
	path := filepath.Join(root, File)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# assay tier policy: what evidence each risk tier must produce\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(p); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// Digest identifies the policy content, so a bundle records what it was judged
// against.
func (p *Policy) Digest() string {
	data, err := json.Marshal(p)
	if err != nil {
		panic("assay: policy is not marshalable: " + err.Error())
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// For returns the requirements of a tier.
func (p *Policy) For(t contract.Tier) (Tier, bool) {
	tier, ok := p.Tiers[string(t)]
	return tier, ok
}

// Finding is one reason a gate passes or blocks.
type Finding struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Evaluate applies a tier to a bundle and a contract. It returns every finding,
// not just the first, so a reviewer sees the whole picture at once.
func Evaluate(req Tier, b *evidence.Bundle, c *contract.Contract) []Finding {
	var out []Finding
	add := func(level, code, format string, args ...any) {
		out = append(out, Finding{Level: level, Code: code, Message: fmt.Sprintf(format, args...)})
	}

	if b == nil {
		add("error", "E_NO_EVIDENCE", "no evidence bundle")
		return out
	}

	if !b.Tests.Passed {
		add("error", "E_TESTS_FAILED", "the selected test run did not pass")
	}

	if req.CoverageMin != nil && b.Coverage.ChangedLines < *req.CoverageMin {
		add("error", "E_COVERAGE", "changed-line coverage %.0f%% is below the required %.0f%%",
			b.Coverage.ChangedLines*100, *req.CoverageMin*100)
	}

	if req.MutationMin != nil {
		switch {
		case b.Mutation == nil:
			add("error", "E_MUTATION_MISSING", "this tier requires a mutation score, but none was measured")
		case b.Mutation.Valid() == 0:
			add("error", "E_MUTATION_EMPTY", "no valid mutant was executed, so the score is undefined")
		case b.Mutation.Score < *req.MutationMin:
			add("error", "E_MUTATION_SCORE", "mutation score %.0f%% is below the required %.0f%% (%d/%d killed)",
				b.Mutation.Score*100, *req.MutationMin*100, b.Mutation.Killed, b.Mutation.Valid())
		}
	}

	for _, name := range req.RequireChecks {
		rec, ok := findCheck(b.Checks, name)
		switch {
		case !ok:
			add("error", "E_CHECK_MISSING", "required check %q did not run", name)
		case rec.Status != "pass":
			add("error", "E_CHECK_FAILED", "required check %q reported %s", name, rec.Status)
		}
	}

	if req.RequireWaivers {
		waived := map[string]bool{}
		for _, w := range c.Waivers {
			waived[w.Location] = true
		}
		for _, s := range b.Survivors() {
			loc := fmt.Sprintf("%s:%d", s.Mutant.File, s.Mutant.Line)
			if !waived[loc] {
				add("error", "E_UNWAIVED_SURVIVOR",
					"mutant survived at %s (%s) and no waiver accepts it", loc, s.Mutant.Operator)
			}
		}
	}

	if req.ForbidWidened && b.Selection != nil && b.Selection.Widened {
		add("error", "E_WIDENED", "the selection widened to the whole module, so the evidence does not scope the change")
	}

	if !c.ApprovalIsCurrent() {
		add("error", "E_APPROVAL_STALE", "the contract no longer matches the human approval it carries")
	}

	// A waiver for a location that no longer survives is dead weight and hides
	// that the change moved.
	survivorLocations := map[string]bool{}
	for _, s := range b.Survivors() {
		survivorLocations[fmt.Sprintf("%s:%d", s.Mutant.File, s.Mutant.Line)] = true
	}
	for _, w := range c.Waivers {
		if !survivorLocations[w.Location] {
			add("warning", "W_UNUSED_WAIVER", "waiver %s at %s no longer matches a survivor", w.ID, w.Location)
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level == "error"
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// Pass reports whether the findings contain no error.
func Pass(findings []Finding) bool {
	for _, f := range findings {
		if f.Level == "error" {
			return false
		}
	}
	return true
}

func findCheck(checks []evidence.CheckRecord, name string) (evidence.CheckRecord, bool) {
	for _, c := range checks {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return evidence.CheckRecord{}, false
}

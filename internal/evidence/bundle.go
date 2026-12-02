package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
)

// SchemaVersion is the bundle format version.
const SchemaVersion = "assay.dev/evidence/v1alpha1"

// ContractRef binds the bundle to the meaning it supports.
//
// Only the semantic digest is bound: mechanical fields (state, verification)
// legitimately change after evidence is produced, and binding to file bytes
// would make every state transition invalidate its own proof.
type ContractRef struct {
	ID             string `json:"id"`
	SemanticDigest string `json:"semantic_digest"`
	Path           string `json:"path,omitempty"`
}

// ToolRef records what produced the bundle.
type ToolRef struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
}

// PolicyRef records the policy the evidence was judged against.
type PolicyRef struct {
	Tier   contract.Tier `json:"tier"`
	Digest string        `json:"digest"`
}

// Tests records the selected test run.
type Tests struct {
	Packages []string `json:"packages"`
	Passed   bool     `json:"passed"`
	Output   string   `json:"output,omitempty"`
}

// CoverageSummary is the share of changed lines the tests executed.
type CoverageSummary struct {
	ChangedLines float64 `json:"changed_lines"`
	Covered      int     `json:"covered_lines"`
	Total        int     `json:"total_lines"`
}

// CheckRecord is one static check that actually ran.
type CheckRecord struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Findings int    `json:"findings,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// Bundle is the evidence artifact. It is self-contained: everything needed to
// re-evaluate the verdict is inside it.
type Bundle struct {
	SchemaVersion string           `json:"schemaVersion"`
	Contract      ContractRef      `json:"contract"`
	Fingerprint   Fingerprint      `json:"fingerprint"`
	Base          string           `json:"base"`
	Tool          ToolRef          `json:"tool"`
	Policy        PolicyRef        `json:"policy"`
	Selection     *impact.Report   `json:"selection"`
	Tests         Tests            `json:"tests"`
	Coverage      CoverageSummary  `json:"coverage"`
	Mutation      *mutation.Report `json:"mutation,omitempty"`
	Checks        []CheckRecord    `json:"checks"`
	CreatedAt     string           `json:"created_at"`
	Digest        string           `json:"digest"`
}

// Seal computes the bundle digest over its canonical JSON form.
func (b *Bundle) Seal() error {
	b.Digest = ""
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	b.Digest = "sha256:" + hex.EncodeToString(sum[:])
	return nil
}

// Verify recomputes the digest and compares it with the recorded one.
func (b *Bundle) Verify() error {
	recorded := b.Digest
	if recorded == "" {
		return fmt.Errorf("bundle has no digest")
	}
	if err := b.Seal(); err != nil {
		return err
	}
	computed := b.Digest
	b.Digest = recorded
	if recorded != computed {
		return fmt.Errorf("bundle digest mismatch: recorded %s, computed %s", recorded, computed)
	}
	return nil
}

// Write saves the bundle, creating parent directories.
func Write(path string, b *Bundle) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// Load reads a bundle from disk.
func Load(path string) (*Bundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b Bundle
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &b, nil
}

// Survivors returns the surviving mutants, if mutation ran.
func (b *Bundle) Survivors() []mutation.Result {
	if b.Mutation == nil {
		return nil
	}
	return b.Mutation.Survivors()
}

// Timestamp is the time the bundle was created.
func (b *Bundle) Timestamp() string {
	if b.CreatedAt != "" {
		return b.CreatedAt
	}
	return time.Time{}.Format(time.RFC3339)
}

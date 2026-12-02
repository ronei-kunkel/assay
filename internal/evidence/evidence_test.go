package evidence_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ronei-kunkel/assay/internal/evidence"
)

// assay:obligation M5-O1
func TestBundleSealAndVerify(t *testing.T) {
	b := &evidence.Bundle{
		SchemaVersion: evidence.SchemaVersion,
		Contract:      evidence.ContractRef{ID: "chg-x", SemanticDigest: "sha256:abc"},
		Base:          "HEAD",
		CreatedAt:     "2026-01-01T00:00:00Z",
	}
	if err := b.Seal(); err != nil {
		t.Fatal(err)
	}
	if err := b.Verify(); err != nil {
		t.Fatalf("a fresh bundle failed verification: %v", err)
	}

	b.Contract.ID = "chg-y"
	if err := b.Verify(); err == nil {
		t.Fatal("a tampered bundle verified")
	}
}

func writeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// assay:obligation M5-O2
func TestFingerprintTracksTreeState(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "one\n")
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")

	fpClean, err := evidence.ComputeFingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fpClean.Dirty {
		t.Fatal("clean tree reported as dirty")
	}
	if fpClean.Tree == "git:none" {
		t.Fatal("existing repository reported no tree")
	}

	writeFile(t, dir, "a.txt", "two\n")
	fpModified, _ := evidence.ComputeFingerprint(dir)
	if fpClean.Equal(fpModified) {
		t.Fatal("an edited tracked file did not change the fingerprint")
	}
	if !fpModified.Dirty {
		t.Fatal("a dirty tree was reported clean")
	}

	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "second")
	fpCommitted, _ := evidence.ComputeFingerprint(dir)
	if fpCommitted.Dirty {
		t.Fatal("committed tree reported as dirty")
	}
	if fpCommitted.Tree == fpClean.Tree {
		t.Fatal("a new commit did not change the tree")
	}

	writeFile(t, dir, "b.txt", "new\n")
	fpUntracked, _ := evidence.ComputeFingerprint(dir)
	if !fpUntracked.Dirty || fpCommitted.Equal(fpUntracked) {
		t.Fatal("an untracked file did not change the fingerprint")
	}

	// Tool output and the contract must not change the code fingerprint: a
	// verification run writes them and would otherwise make itself stale.
	writeFile(t, dir, ".assay/evidence/x.json", "{}\n")
	writeFile(t, dir, "changes/chg.yaml", "id: x\n")
	fpTools, _ := evidence.ComputeFingerprint(dir, "changes/chg.yaml")
	if !fpUntracked.Equal(fpTools) {
		t.Fatalf("tool output changed the fingerprint:\n%+v\n%+v", fpUntracked, fpTools)
	}
}

func TestChangedCoverage(t *testing.T) {
	profile := evidence.ParseCoverage([]byte(`mode: set
example.com/m/pkg/p.go:4.10,6.2 2 1
example.com/m/pkg/p.go:8.10,10.2 1 0
`))

	covered, total := evidence.ChangedCoverage(profile, "example.com/m", map[string]map[int]bool{
		"pkg/p.go": {4: true, 8: true, 11: true},
		"pkg/q.go": {2: true}, // never measured: must count as uncovered
	})
	if covered != 1 || total != 4 {
		t.Fatalf("covered=%d total=%d, want 1/4", covered, total)
	}
	if r := evidence.Ratio(1, 4); r != 0.25 {
		t.Fatalf("ratio %v", r)
	}
	if r := evidence.Ratio(0, 0); r != 0 {
		t.Fatalf("an empty denominator must not look perfect, got %v", r)
	}
}

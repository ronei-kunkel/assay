package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/agent"
)

// assay:obligation M11-O5
func TestInitAgentAndDrift(t *testing.T) {
	root := repoRoot(t)

	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")

	code, out, errOut := run(t, dir, "init", "--agent", "opencode")
	if code != 0 {
		t.Fatalf("init --agent failed (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, `"type": "local"`) {
		t.Fatalf("the MCP snippet was not printed:\n%s", out)
	}

	installed, err := os.ReadFile(filepath.Join(dir, ".opencode", "skills", "assay", "SKILL.md"))
	if err != nil {
		t.Fatalf("skill not installed: %v", err)
	}
	if string(installed) != agent.Skill() {
		t.Fatal("installed skill differs from the binary")
	}

	// The committed skill in this repository must not drift from the binary.
	committed, err := os.ReadFile(filepath.Join(root, ".opencode", "skills", "assay", "SKILL.md"))
	if err != nil {
		t.Fatalf("committed skill is missing: %v", err)
	}
	if string(committed) != agent.Skill() {
		t.Fatal(".opencode/skills/assay/SKILL.md is stale; run `assay skill --out .opencode/skills/assay/SKILL.md`")
	}

	// A foreign file is not replaced without --force.
	if err := os.WriteFile(filepath.Join(dir, ".opencode", "skills", "assay", "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = run(t, dir, "init", "--force", "--agent", "opencode")
	_ = code
	if strings.Contains(errOut, "refusing") {
		t.Fatal("--force must allow replacing a foreign skill")
	}
}

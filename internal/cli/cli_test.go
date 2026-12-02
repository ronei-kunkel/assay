package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/cli"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".assay")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no .assay directory found above the test")
		}
		dir = parent
	}
}

// run executes a command in dir. t.Chdir is process-wide, so these tests must
// never be parallel.
func run(t *testing.T, dir string, args ...string) (int, string, string) {
	t.Helper()
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	code := cli.Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// assay:obligation O8
func TestRepositoryPassesOwnGate(t *testing.T) {
	root := repoRoot(t)
	code, out, errOut := run(t, root, "contract", "validate", "--all", "--strict")
	if code != 0 {
		t.Fatalf("repository fails its own gate (exit %d)\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "ok ·") {
		t.Fatalf("unexpected gate output:\n%s", out)
	}
}

const e2eContract = `apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: chg-e2e
title: "end to end"
state: draft
risk:
  tier: low
intent:
  problem: "prove the cli round trip"
  expected_behavior:
    - "validation passes"
  non_goals:
    - "nothing else"
invariants:
  - id: I1
    criticality: must
    statement: "the thing stays true"
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "call it once"
`

const e2eTest = `package pkg

import "testing"

// assay:obligation O1
func TestThing(t *testing.T) {}
`

func TestInitNewValidateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/e2e\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, out, errOut := run(t, dir, "init"); code != 0 {
		t.Fatalf("init failed (%d):\n%s\n%s", code, out, errOut)
	}
	for _, rel := range []string{".assay/config.yaml", ".assay/schema.json", "changes"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("init did not create %s: %v", rel, err)
		}
	}

	code, out, errOut := run(t, dir, "contract", "new", "--id", "chg-e2e", "--title", "end to end")
	if code != cli.ExitFindings {
		t.Fatalf("a scaffold full of TODOs must fail validation, got exit %d:\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "E_PLACEHOLDER") {
		t.Fatalf("scaffold validation did not report placeholders:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "changes", "chg-e2e.yaml")); err != nil {
		t.Fatalf("scaffold was not written: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "changes", "chg-e2e.yaml"), []byte(e2eContract), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "x_test.go"), []byte(e2eTest), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut = run(t, dir, "contract", "validate", "--all", "--strict")
	if code != 0 {
		t.Fatalf("completed contract failed validation (%d):\n%s\n%s", code, out, errOut)
	}

	// Removing the only binding must be caught in the other drift direction.
	if err := os.Remove(filepath.Join(dir, "pkg", "x_test.go")); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run(t, dir, "contract", "validate", "--all")
	if code != cli.ExitFindings {
		t.Fatalf("unbound obligation was not caught, exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "E_OBLIGATION_UNBOUND") {
		t.Fatalf("expected E_OBLIGATION_UNBOUND:\n%s", out)
	}
}

func TestValidateJSONOutput(t *testing.T) {
	root := repoRoot(t)
	code, out, errOut := run(t, root, "contract", "validate", "--all", "--json")
	if code != 0 {
		t.Fatalf("json validation failed (%d): %s", code, errOut)
	}
	if !strings.Contains(out, `"ok": true`) {
		t.Fatalf("expected ok=true in JSON output:\n%s", out)
	}
}

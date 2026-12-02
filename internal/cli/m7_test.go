package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/cli"
)

func gitPush(t *testing.T, dir, bin string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "push", "origin", "HEAD:main")
	cmd.Env = append(os.Environ(), "ASSAY_BIN="+bin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func buildAssayBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "assay")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/ronei-kunkel/assay/cmd/assay")
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build assay: %v\n%s", err, out)
	}
	return bin
}

func approvedContractDoc(id string) string {
	return `apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: ` + id + `
title: "authorised change"
state: draft
risk:
  tier: low
intent:
  problem: "callers need a value"
  expected_behavior:
    - "Value() is 1"
  non_goals:
    - "nothing else"
invariants:
  - id: I1
    criticality: must
    statement: "Value is always 1"
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "Value() is 1"
`
}

func writeApprovedContract(t *testing.T, dir, id string) string {
	t.Helper()
	write := writeTree(t, dir)
	rel := "changes/" + id + ".yaml"
	write(rel, approvedContractDoc(id))

	if code, out, errOut := run(t, dir, "contract", "ai-attest", rel, "--actor", "test/ai"); code != 0 {
		t.Fatalf("attest: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "approve", rel, "--actor", "ronei", "--all-must"); code != 0 {
		t.Fatalf("approve: %s %s", out, errOut)
	}
	return filepath.Join(dir, filepath.FromSlash(rel))
}

// assay:obligation M7-O1
func TestTestRequiresContract(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {}\n")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 2 }\n")

	code, _, errOut := run(t, dir, "test", "--base", "HEAD")
	if code != cli.ExitFindings {
		t.Fatalf("test ran without a contract (exit %d)", code)
	}
	if !strings.Contains(errOut, "no contract authorises this change") {
		t.Fatalf("refusal did not explain the missing contract:\n%s", errOut)
	}
}

// assay:obligation M7-O2
func TestTestDocumentationOnlyNeedsNoContract(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("README.md", "one\n")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	write("README.md", "two\n")

	code, out, errOut := run(t, dir, "test", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("a documentation change failed (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "documentation-only") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

// assay:obligation M7-O3
func TestTestRunsSelectionAndPropagatesFailure(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\n// assay:obligation O1\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")

	if code, out, errOut := run(t, dir, "init"); code != 0 {
		t.Fatalf("init: %s %s", out, errOut)
	}
	writeApprovedContract(t, dir, "chg-test")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	// Break the behaviour the test asserts.
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 2 }\n")

	code, out, errOut := run(t, dir, "test", "--base", "HEAD")
	if code != cli.ExitFindings {
		t.Fatalf("a failing test did not fail the command (exit %d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "FAILED") && !strings.Contains(out, "FAIL") {
		t.Fatalf("failure was not reported:\n%s", out)
	}

	// Fix it: the same command must pass.
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	if code, out, errOut := run(t, dir, "test", "--base", "HEAD"); code != 0 {
		t.Fatalf("fixed change still failed (%d):\n%s\n%s", code, out, errOut)
	}
}

// assay:obligation M7-O6
func TestBaseResolvesMergeBase(t *testing.T) {
	dir := t.TempDir()
	server := filepath.Join(dir, "server.git")
	gitDo(t, dir, "init", "--bare", "-q", server)

	work := filepath.Join(dir, "work")
	gitDo(t, dir, "clone", "-q", server, work)
	write := writeTree(t, work)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	gitDo(t, work, "checkout", "-q", "-b", "main")
	gitDo(t, work, "add", "-A")
	gitDo(t, work, "commit", "-q", "-m", "base")
	gitDo(t, work, "push", "-q", "origin", "main")

	first := strings.TrimSpace(gitOutput(t, work, "rev-parse", "HEAD"))

	write("other.txt", "x\n")
	gitDo(t, work, "add", "-A")
	gitDo(t, work, "commit", "-q", "-m", "second")

	code, out, errOut := run(t, work, "base")
	if code != 0 {
		t.Fatalf("base failed (%d): %s", code, errOut)
	}
	if strings.TrimSpace(out) != first {
		t.Fatalf("base = %q, want %q", strings.TrimSpace(out), first)
	}

	// Without a remote the command must fail loudly, never guess.
	lonely := t.TempDir()
	writeLonely := writeTree(t, lonely)
	writeLonely("go.mod", "module example.com/x\n\ngo 1.26\n")
	gitDo(t, lonely, "init", "-q", "-b", "main")
	gitDo(t, lonely, "add", "-A")
	gitDo(t, lonely, "commit", "-q", "-m", "only")

	code, _, errOut = run(t, lonely, "base")
	if code == 0 {
		t.Fatal("base succeeded without a remote")
	}
	if !strings.Contains(errOut, "git fetch") {
		t.Fatalf("refusal did not tell the user how to fix it:\n%s", errOut)
	}
}

// assay:obligation M7-O7
func TestVerifyDistinguishesChoreFromUntestedCode(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\n// assay:obligation O1\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")

	if code, out, errOut := run(t, dir, "init"); code != 0 {
		t.Fatalf("init: %s %s", out, errOut)
	}
	writeApprovedContract(t, dir, "chg-test")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	// A chore: no attributable code, so empty evidence is legitimate.
	write(".github/workflows/ci.yml", "name: ci\n")
	code, out, errOut := run(t, dir, "verify", "changes/chg-test.yaml", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("a chore failed verification (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "PASS") {
		t.Fatalf("chore verdict was not pass:\n%s", out)
	}
	if err := os.Remove(filepath.Join(dir, ".github/workflows/ci.yml")); err != nil {
		t.Fatal(err)
	}

	// Code in a package with no tests is not a chore.
	write("untested/u.go", "package untested\n\nfunc U() int { return 1 }\n")
	code, _, errOut = run(t, dir, "verify", "changes/chg-test.yaml", "--base", "HEAD")
	if code != cli.ExitFindings {
		t.Fatalf("untested code verified (exit %d)", code)
	}
	if !strings.Contains(errOut, "E_NO_TEST_SELECTED") {
		t.Fatalf("refusal did not name the rule:\n%s", errOut)
	}
}

// assay:obligation M7-O8
func TestInitInstallsPrePushHook(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	gitDo(t, dir, "init", "-q", "-b", "main")

	if code, out, errOut := run(t, dir, "init", "--hooks"); code != 0 {
		t.Fatalf("init --hooks: %s %s", out, errOut)
	}

	hook := filepath.Join(dir, ".git", "hooks", "pre-push")
	info, err := os.Stat(hook)
	if err != nil {
		t.Fatalf("hook not installed: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("hook is not executable: %v", info.Mode())
	}
	data, _ := os.ReadFile(hook)
	if !strings.Contains(string(data), "# assay-managed hook") {
		t.Fatalf("hook has no marker:\n%s", data)
	}
	if !strings.Contains(string(data), "assay\" base --remote origin") &&
		!strings.Contains(string(data), "base --remote origin") {
		t.Fatalf("hook does not resolve the base:\n%s", data)
	}

	// Idempotent: running again rewrites the same content.
	if code, _, errOut := run(t, dir, "init", "--force", "--hooks"); code != 0 {
		t.Fatalf("second init --hooks: %s", errOut)
	}
	again, _ := os.ReadFile(hook)
	if string(again) != string(data) {
		t.Fatal("reinstalling changed the hook")
	}

	// A foreign hook is never overwritten.
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := run(t, dir, "init", "--force", "--hooks")
	if code == 0 {
		t.Fatal("a foreign hook was overwritten")
	}
	if !strings.Contains(errOut, "refusing to overwrite") {
		t.Fatalf("refusal was not explicit:\n%s", errOut)
	}
	foreign, _ := os.ReadFile(hook)
	if !strings.Contains(string(foreign), "echo mine") {
		t.Fatal("the foreign hook was modified")
	}
}

// assay:obligation M7-O10
func TestInstructionsCarryTheRules(t *testing.T) {
	root := repoRoot(t)
	code, out, errOut := run(t, t.TempDir(), "instructions")
	if code != 0 {
		t.Fatalf("instructions failed (%d): %s", code, errOut)
	}
	for _, want := range []string{
		"assay next --json",
		"Never write or modify code before the contract is `approved`",
		"Never edit `approval` or `verification` by hand",
		"assay:obligation",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("instructions are missing %q", want)
		}
	}

	doc, err := os.ReadFile(filepath.Join(root, "docs", "harness.md"))
	if err != nil {
		t.Fatalf("docs/harness.md is missing: %v", err)
	}
	if string(doc) != cli.Instructions() {
		t.Fatal("docs/harness.md is stale; run `assay instructions --out docs/harness.md`")
	}
}

// assay:obligation M7-O9
func TestPreReceiveHookRejectsAndAccepts(t *testing.T) {
	bin := buildAssayBinary(t)
	root := t.TempDir()
	server := filepath.Join(root, "server.git")
	gitDo(t, root, "init", "--bare", "-q", server)

	hook, err := os.ReadFile(filepath.Join(repoRoot(t), "examples", "git", "pre-receive"))
	if err != nil {
		t.Fatalf("read example hook: %v", err)
	}
	hookPath := filepath.Join(server, "hooks", "pre-receive")
	if err := os.WriteFile(hookPath, hook, 0o755); err != nil {
		t.Fatal(err)
	}

	work := filepath.Join(root, "work")
	gitDo(t, root, "clone", "-q", server, work)
	write := writeTree(t, work)
	write("go.mod", "module example.com/x\n\ngo 1.26\n")
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\n// assay:obligation O1\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	gitDo(t, work, "checkout", "-q", "-b", "main")

	if code, out, errOut := run(t, work, "init"); code != 0 {
		t.Fatalf("init: %s %s", out, errOut)
	}
	gitDo(t, work, "add", "-A")
	gitDo(t, work, "commit", "-q", "-m", "code without a contract")

	out, err := gitPush(t, work, bin)
	if err == nil {
		t.Fatalf("the server accepted a push without a contract:\n%s", out)
	}
	if !strings.Contains(out, "no contract authorises this change") {
		t.Fatalf("rejection did not explain the rule:\n%s", out)
	}

	// Declare, approve, and push again.
	writeApprovedContract(t, work, "chg-0001-value")
	gitDo(t, work, "add", "-A")
	gitDo(t, work, "commit", "-q", "-m", "declare and implement")

	out, err = gitPush(t, work, bin)
	if err != nil {
		t.Fatalf("the server rejected an approved change:\n%s", out)
	}
	if !strings.Contains(out, "PASS") {
		t.Fatalf("the server did not report the gate result:\n%s", out)
	}
}

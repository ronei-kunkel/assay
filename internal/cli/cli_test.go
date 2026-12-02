package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/cli"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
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

// assay:obligation M1-O8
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

const flowContract = `apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: chg-flow
title: "cooperative approval"
state: draft
risk:
  tier: low
intent:
  problem: "review needs a human decision"
  expected_behavior:
    - "approval requires every decision answered"
  non_goals:
    - "nothing else"
invariants:
  - id: I1
    criticality: must
    statement: "the invariant holds"
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "call it once"
decisions:
  - id: D1
    question: "Which way?"
    options: ["left", "right"]
    raised_by: ai
    raised_at: "2026-01-01T00:00:00Z"
`

const flowConfig = `apiVersion: assay.dev/v1alpha1
kind: Config
contracts: changes
languages: [go]
binding:
  enforce: true
  scanners: [go]
approval:
  review_seconds_per_item: 0
  review_floor_seconds: 0
`

const flowTest = `package pkg

import "testing"

// assay:obligation O1
func TestThing(t *testing.T) {}
`

func TestRepoSchemaIsCurrent(t *testing.T) {
	root := repoRoot(t)
	onDisk, err := os.ReadFile(filepath.Join(root, ".assay", "schema.json"))
	if err != nil {
		t.Fatalf("read repo schema: %v", err)
	}
	if !bytes.Equal(onDisk, contract.SchemaJSON()) {
		t.Fatal(".assay/schema.json is stale; run `assay schema --out .assay/schema.json`")
	}
}

// assay:obligation M2-O1, M2-O2
func TestCooperativeApprovalFlow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/flow\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run(t, dir, "init"); code != 0 {
		t.Fatalf("init: %s %s", out, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(".assay/config.yaml")), []byte(flowConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "x_test.go"), []byte(flowTest), 0o644); err != nil {
		t.Fatal(err)
	}
	contractPath := filepath.Join(dir, "changes", "chg-flow.yaml")
	if err := os.WriteFile(contractPath, []byte(flowContract), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, out, errOut := run(t, dir, "contract", "validate", "changes/chg-flow.yaml", "--strict"); code != 0 {
		t.Fatalf("contract invalid: %s\n%s", out, errOut)
	}

	if code, out, errOut := run(t, dir, "contract", "ai-attest", "changes/chg-flow.yaml", "--actor", "test/ai@rev"); code != 0 {
		t.Fatalf("ai-attest: %s\n%s", out, errOut)
	}

	code, out, errOut := run(t, dir, "contract", "approve", "changes/chg-flow.yaml", "--actor", "ronei", "--all-must")
	if code != cli.ExitFindings {
		t.Fatalf("approved with an open decision (exit %d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "still open") {
		t.Fatalf("refusal did not explain the open decision:\n%s", errOut)
	}

	if code, out, errOut := run(t, dir, "contract", "decide", "changes/chg-flow.yaml", "--id", "D1", "--choose", "left", "--by", "ronei"); code != 0 {
		t.Fatalf("decide: %s\n%s", out, errOut)
	}

	if code, out, errOut := run(t, dir, "contract", "approve", "changes/chg-flow.yaml", "--actor", "ronei", "--all-must"); code != 0 {
		t.Fatalf("approve: %s\n%s", out, errOut)
	}

	c, err := contract.Load(contractPath)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != contract.StateApproved {
		t.Fatalf("state is %q, want approved", c.State)
	}
	if c.Approval == nil || c.Approval.AI == nil || c.Approval.Human == nil {
		t.Fatalf("approval block is incomplete: %+v", c.Approval)
	}
	if c.Approval.Human.Actor != "ronei" {
		t.Fatalf("actor is %q", c.Approval.Human.Actor)
	}
	if got, want := c.Approval.Human.Digest, contract.SemanticDigest(c); got != want {
		t.Fatalf("digest is not bound to the semantic content:\n got %s\nwant %s", got, want)
	}
	if len(c.Decisions) != 1 || c.Decisions[0].Chosen != "left" {
		t.Fatalf("decision was not persisted: %+v", c.Decisions)
	}

	// The signature must not survive a semantic edit.
	raw, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), "review needs a human decision", "a different problem", 1)
	if err := os.WriteFile(contractPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run(t, dir, "contract", "validate", "changes/chg-flow.yaml")
	if code != cli.ExitFindings || !strings.Contains(out, "E_APPROVAL_STALE") {
		t.Fatalf("editing intent did not invalidate the signature (exit %d):\n%s", code, out)
	}
}

func gitDo(t *testing.T, dir string, args ...string) {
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

func writeTree(t *testing.T, dir string) func(rel, body string) {
	t.Helper()
	return func(rel, body string) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// assay:obligation M3-O5
func TestSelectEndToEnd(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)

	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("money/money.go", "package money\n\nfunc Add(a, b int) int { return a + b }\n")
	write("money/money_test.go", "package money\n\nimport \"testing\"\n\nfunc TestMoney(t *testing.T) {}\n")
	write("refund/refund.go", "package refund\n\nimport \"example.com/m/money\"\n\nfunc Refund() int { return money.Add(1, 1) }\n")
	write("refund/refund_test.go", "package refund\n\nimport \"testing\"\n\nfunc TestRefund(t *testing.T) {}\n")
	write("api/api.go", "package api\n\nimport \"example.com/m/refund\"\n\nfunc API() int { return refund.Refund() }\n")
	write("api/api_test.go", "package api\n\nimport \"testing\"\n\nfunc TestAPI(t *testing.T) {}\n")
	write("util/util.go", "package util\n\nfunc Noop() {}\n")
	write("util/util_test.go", "package util\n\nimport \"testing\"\n\nfunc TestUtil(t *testing.T) {}\n")

	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	write("money/money.go", "package money\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Half(x int) int { return x / 2 }\n")

	code, out, errOut := run(t, dir, "select", "--base", "HEAD", "--json")
	if code != 0 {
		t.Fatalf("select failed (%d):\n%s\n%s", code, out, errOut)
	}
	var rep impact.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("select output is not JSON: %v\n%s", err, out)
	}

	if rep.Widened {
		t.Fatalf("unexpected widening: %v", rep.WidenReasons)
	}
	if len(rep.ChangedPackages) != 1 || rep.ChangedPackages[0] != "example.com/m/money" {
		t.Fatalf("changed packages: %v", rep.ChangedPackages)
	}
	var selected, skipped []string
	for _, s := range rep.Selected {
		selected = append(selected, s.Package)
	}
	for _, s := range rep.Skipped {
		skipped = append(skipped, s.Package)
	}
	if strings.Join(selected, ",") != "example.com/m/api,example.com/m/money,example.com/m/refund" {
		t.Fatalf("selected: %v", selected)
	}
	if strings.Join(skipped, ",") != "example.com/m/util" {
		t.Fatalf("skipped: %v", skipped)
	}
	if rep.TestCount() != 3 {
		t.Fatalf("test count: %d", rep.TestCount())
	}

	_, regexOut, _ := run(t, dir, "select", "--base", "HEAD", "--run-regex")
	for _, want := range []string{"TestMoney", "TestRefund", "TestAPI"} {
		if !strings.Contains(regexOut, want) {
			t.Fatalf("run regex is missing %s: %s", want, regexOut)
		}
	}

	// A file the graph cannot attribute must widen to the full suite.
	write("Makefile", "all:\n\t@true\n")
	code, out, _ = run(t, dir, "select", "--base", "HEAD", "--json")
	if code != 0 {
		t.Fatalf("select with an untracked file failed (%d):\n%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Widened || len(rep.Selected) != 4 {
		t.Fatalf("untracked Makefile did not widen: widened=%v selected=%d", rep.Widened, len(rep.Selected))
	}
}
func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func mutationRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("money/money.go", "package money\n\nfunc Add(a, b int) int { return a + b }\n")
	write("money/money_test.go", "package money\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")
	return dir
}

// assay:obligation M4-O2, M4-O6
func TestMutationEndToEnd(t *testing.T) {
	dir := mutationRepo(t)
	write := writeTree(t, dir)

	write("money/money.go", `package money

func Add(a, b int) int { return a + b }

func Scale(x int) int { return x * 2 }

func Untested(x int) int { return x * 3 }
`)
	write("money/money_test.go", `package money

import "testing"

func TestAdd(t *testing.T) {
	if Add(2, 3) != 5 {
		t.Fatal("bad")
	}
}

func TestScale(t *testing.T) {
	if Scale(3) != 6 {
		t.Fatal("bad")
	}
}
`)

	before := gitOutput(t, dir, "status", "--porcelain")

	code, out, errOut := run(t, dir, "mutate", "--base", "HEAD", "--json")
	if code != 0 {
		t.Fatalf("mutate failed (%d):\n%s\n%s", code, out, errOut)
	}
	var rep mutation.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("mutate output is not JSON: %v\n%s", err, out)
	}

	// Only the added lines are mutated: the unchanged Add body is not in scope.
	if rep.Generated != 4 {
		t.Fatalf("generated %d mutants, want 4: %+v", rep.Generated, rep.Results)
	}
	if rep.Killed != 2 || rep.Survived != 2 {
		t.Fatalf("killed=%d survived=%d, want 2/2: %+v", rep.Killed, rep.Survived, rep.Results)
	}
	if rep.Score != 0.5 {
		t.Fatalf("score %v, want 0.5", rep.Score)
	}

	var survivorOps []string
	for _, s := range rep.Survivors() {
		survivorOps = append(survivorOps, s.Mutant.File+" "+s.Mutant.Operator)
	}
	joined := strings.Join(survivorOps, "|")
	if !strings.Contains(joined, "money/money.go * → /") {
		t.Fatalf("survivor list is incomplete: %v", survivorOps)
	}

	// The overlay must never touch the working tree.
	if after := gitOutput(t, dir, "status", "--porcelain"); after != before {
		t.Fatalf("mutation dirtied the worktree:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// The cap must be declared, not silently applied.
	code, out, _ = run(t, dir, "mutate", "--base", "HEAD", "--json", "--max-mutants", "1")
	if code != 0 {
		t.Fatalf("capped mutate failed (%d):\n%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Truncated || rep.Generated != 4 || len(rep.Results) != 1 {
		t.Fatalf("cap not reported: truncated=%v generated=%d results=%d",
			rep.Truncated, rep.Generated, len(rep.Results))
	}
}

// assay:obligation M4-O7
func TestBaselineFailureAbortsMutation(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("money/money.go", "package money\n\nfunc Add(a, b int) int { return a + b }\n")
	write("money/money_test.go", "package money\n\nimport \"testing\"\n\nfunc TestRed(t *testing.T) { t.Fatal(\"already broken\") }\n")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	write("money/money.go", "package money\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Scale(x int) int { return x * 2 }\n")

	code, out, errOut := run(t, dir, "mutate", "--base", "HEAD")
	if code != cli.ExitFindings {
		t.Fatalf("a red baseline must abort, exit %d:\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "baseline") {
		t.Fatalf("refusal did not name the baseline:\n%s", errOut)
	}
}

const evidenceContract = `apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: chg-evidence
title: "evidence end to end"
state: draft
risk:
  tier: low
intent:
  problem: "a change that needs evidence"
  expected_behavior:
    - "double returns twice the input"
  non_goals:
    - "nothing else"
invariants:
  - id: I1
    criticality: must
    statement: "double is twice the input"
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "double(2) is 4"
`

const initialSource = `package pkg

func Add(a, b int) int { return a + b }
`

const changedSource = `package pkg

func Add(a, b int) int { return a + b }

func Double(x int) int { return x * 2 }
`

const changedTests = `package pkg

import "testing"

func TestAdd(t *testing.T) {
	if Add(1, 2) != 3 {
		t.Fatal("bad")
	}
}

// assay:obligation O1
func TestDouble(t *testing.T) {
	if Double(2) != 4 {
		t.Fatal("bad")
	}
}
`

// assay:obligation M5-O3, M5-O8
func TestVerificationFlowEndToEnd(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("pkg/p.go", initialSource)
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	write("pkg/p.go", changedSource)
	write("pkg/p_test.go", changedTests)
	write("changes/chg-evidence.yaml", evidenceContract)

	if code, out, errOut := run(t, dir, "contract", "validate", "--all", "--strict"); code != 0 {
		t.Fatalf("contract invalid: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "ai-attest", "changes/chg-evidence.yaml", "--actor", "test/ai"); code != 0 {
		t.Fatalf("attest: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "approve", "changes/chg-evidence.yaml", "--actor", "ronei", "--all-must"); code != 0 {
		t.Fatalf("approve: %s %s", out, errOut)
	}

	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "change")

	code, out, errOut := run(t, dir, "verify", "changes/chg-evidence.yaml", "--base", "HEAD~1")
	if code != 0 {
		t.Fatalf("verify failed (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "PASS") {
		t.Fatalf("verdict was not pass:\n%s", out)
	}

	c, err := contract.Load(filepath.Join(dir, "changes", "chg-evidence.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Verification.Verdict != contract.VerdictPass {
		t.Fatalf("verdict %q not recorded", c.Verification.Verdict)
	}
	if c.Verification.Evidence == nil || c.Verification.Evidence.Digest == "" {
		t.Fatal("evidence digest not recorded in the contract")
	}
	if c.Verification.Coverage == nil || c.Verification.Coverage.ChangedLines <= 0 {
		t.Fatalf("coverage not recorded: %+v", c.Verification.Coverage)
	}

	if code, out, _ := run(t, dir, "gate", "--all"); code != 0 || !strings.Contains(out, "PASS") {
		t.Fatalf("gate did not pass (%d):\n%s", code, out)
	}

	// The code moved after verification: the evidence is stale.
	write("pkg/p.go", changedSource+"\nfunc Triple(x int) int { return x * 3 }\n")
	code, out, _ = run(t, dir, "gate", "--all")
	if code != cli.ExitFindings || !strings.Contains(out, "E_EVIDENCE_STALE") {
		t.Fatalf("stale evidence did not block (%d):\n%s", code, out)
	}
	write("pkg/p.go", changedSource)
	if code, out, _ := run(t, dir, "gate", "--all"); code != 0 {
		t.Fatalf("restoring the tree did not restore the gate (%d):\n%s", code, out)
	}

	if code, out, errOut := run(t, dir, "contract", "state", "changes/chg-evidence.yaml", "--to", "implementing"); code != 0 {
		t.Fatalf("state implementing: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "state", "changes/chg-evidence.yaml", "--to", "verified"); code != 0 {
		t.Fatalf("state verified: %s %s", out, errOut)
	}

	// Tampering with the bundle must be detected, not trusted.
	bundleRel := filepath.Join(".assay", "evidence", "chg-evidence.json")
	raw, err := os.ReadFile(filepath.Join(dir, bundleRel))
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), `"passed": true`, `"passed": false`, 1)
	if tampered == string(raw) {
		t.Fatal("tamper did not change the bundle")
	}
	if err := os.WriteFile(filepath.Join(dir, bundleRel), []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, out, _ := run(t, dir, "evidence", "verify", bundleRel); code != cli.ExitFindings {
		t.Fatalf("a tampered bundle verified:\n%s", out)
	}
	if code, out, _ := run(t, dir, "gate", "--all"); code != cli.ExitFindings || !strings.Contains(out, "E_BUNDLE_TAMPERED") {
		t.Fatalf("gate ignored a tampered bundle (%d):\n%s", code, out)
	}
}

// assay:obligation M5-O9
func TestGatePendingIsNotBlocked(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("pkg/p.go", initialSource)
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {}\n")
	write("changes/chg-evidence.yaml", evidenceContract)
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "draft")

	code, out, errOut := run(t, dir, "gate", "--all")
	if code != 0 {
		t.Fatalf("a draft contract blocked the gate (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "pending") {
		t.Fatalf("draft was not reported as pending:\n%s", out)
	}
}

type nextStepDoc struct {
	Action  string `json:"action"`
	Command string `json:"command"`
	Reason  string `json:"reason"`
}

type nextDoc struct {
	State    string        `json:"state"`
	Summary  string        `json:"summary"`
	Allowed  []nextStepDoc `json:"allowed"`
	Required []nextStepDoc `json:"required"`
	Blocked  []nextStepDoc `json:"blocked"`
}

func nextOf(t *testing.T, dir string, args ...string) nextDoc {
	t.Helper()
	code, out, errOut := run(t, dir, args...)
	if code != 0 {
		t.Fatalf("next failed (%d):\n%s\n%s", code, out, errOut)
	}
	var doc nextDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("next output is not JSON: %v\n%s", err, out)
	}
	return doc
}

func hasAction(list []nextStepDoc, action string) bool {
	for _, s := range list {
		if s.Action == action {
			return true
		}
	}
	return false
}

const nextContract = `apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: chg-next
title: "state machine api"
state: draft
risk:
  tier: low
intent:
  problem: "an agent needs to know the next legal step"
  expected_behavior:
    - "value returns one"
  non_goals:
    - "nothing else"
invariants:
  - id: I1
    criticality: must
    statement: "value is one"
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "value() is 1"
`

// assay:obligation M6-O1, M6-O2, M6-O3
func TestNextStateMachine(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	write("pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\n// assay:obligation O1\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	write("changes/chg-next.yaml", nextContract)

	draft := nextOf(t, dir, "next", "changes/chg-next.yaml", "--json")
	if draft.State != "draft" {
		t.Fatalf("state %q", draft.State)
	}
	if !hasAction(draft.Required, "ai-attest") {
		t.Fatalf("a draft does not require attestation: %+v", draft.Required)
	}
	if hasAction(draft.Allowed, "approve") || hasAction(draft.Allowed, "implement") {
		t.Fatalf("a draft offers illegal actions: %+v", draft.Allowed)
	}
	if !hasAction(draft.Blocked, "implement") {
		t.Fatalf("a draft does not block implementation: %+v", draft.Blocked)
	}

	if code, out, errOut := run(t, dir, "contract", "ai-attest", "changes/chg-next.yaml", "--actor", "test/ai"); code != 0 {
		t.Fatalf("attest: %s %s", out, errOut)
	}
	review := nextOf(t, dir, "next", "changes/chg-next.yaml", "--json")
	if review.State != "in_review" {
		t.Fatalf("state %q", review.State)
	}
	if !hasAction(review.Required, "approve") {
		t.Fatalf("in review without a required approval: %+v", review.Required)
	}
	if !hasAction(review.Blocked, "implement") {
		t.Fatalf("in review does not block implementation: %+v", review.Blocked)
	}

	if code, out, errOut := run(t, dir, "contract", "approve", "changes/chg-next.yaml", "--actor", "ronei", "--all-must"); code != 0 {
		t.Fatalf("approve: %s %s", out, errOut)
	}
	approved := nextOf(t, dir, "next", "changes/chg-next.yaml", "--json")
	if approved.State != "approved" {
		t.Fatalf("state %q", approved.State)
	}
	if !hasAction(approved.Allowed, "state:implementing") {
		t.Fatalf("approved does not offer implementing: %+v", approved.Allowed)
	}
	if !hasAction(approved.Blocked, "state:verified") {
		t.Fatalf("approved does not block a direct jump to verified: %+v", approved.Blocked)
	}

	if code, out, errOut := run(t, dir, "contract", "state", "changes/chg-next.yaml", "--to", "implementing"); code != 0 {
		t.Fatalf("implementing: %s %s", out, errOut)
	}
	implementing := nextOf(t, dir, "next", "changes/chg-next.yaml", "--json")
	if implementing.State != "implementing" {
		t.Fatalf("state %q", implementing.State)
	}
	if !hasAction(implementing.Required, "verify") {
		t.Fatalf("implementing without verification does not require it: %+v", implementing.Required)
	}
	if hasAction(implementing.Allowed, "state:verified") {
		t.Fatalf("verified offered without evidence: %+v", implementing.Allowed)
	}
}

// assay:obligation M6-O5, M6-O6
func TestDynamicGraphRefreshAndStaleness(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)
	write("go.mod", "module example.com/m\n\ngo 1.26\n")
	write("core/core.go", "package core\n\nfunc Value() int { return 1 }\n")
	write("core/core_test.go", "package core\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	write("app/app.go", "package app\n\nimport \"example.com/m/core\"\n\nfunc Run() int { return core.Value() }\n")
	write("app/app_test.go", "package app\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {\n\tif Run() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	code, out, errOut := run(t, dir, "graph", "refresh")
	if code != 0 {
		t.Fatalf("graph refresh failed (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "dynamic edges") {
		t.Fatalf("refresh did not report edges:\n%s", out)
	}

	dg, err := impact.LoadDynamic(filepath.Join(dir, ".assay", "dynamic-graph.json"))
	if err != nil {
		t.Fatalf("dynamic graph not written: %v", err)
	}
	found := false
	for _, testPkg := range dg.Edges["example.com/m/core"] {
		if testPkg == "example.com/m/app" {
			found = true
		}
	}
	if !found {
		t.Fatalf("core was not recorded as exercised by app: %+v", dg.Edges)
	}

	fp, err := evidence.ComputeFingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !dg.Current(fp.Tree, fp.Dirty, fp.Changes) {
		t.Fatal("freshly written graph is already stale")
	}

	// Moving the code must make the recorded graph stale, and select must say so.
	write("core/core.go", "package core\n\nfunc Value() int { return 2 }\n")
	code, out, errOut = run(t, dir, "select", "--base", "HEAD", "--json")
	if code != 0 {
		t.Fatalf("select failed on a stale graph (%d):\n%s", code, out)
	}
	if !strings.Contains(errOut, "stale") {
		t.Fatalf("a stale dynamic graph was used silently:\n%s", errOut)
	}
}

// TestNoSourceFileIsIgnored protects against the failure mode where a local
// build passes and CI fails because .gitignore silently excluded a source file.
func TestNoSourceFileIsIgnored(t *testing.T) {
	root := repoRoot(t)
	out, err := exec.Command("git", "-C", root, "ls-files", "--others", "--ignored", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch strings.ToLower(filepath.Ext(line)) {
		case ".go", ".py", ".ts", ".tsx", ".js", ".rs", ".java", ".rb", ".php":
			t.Fatalf("%s is ignored by .gitignore but is source code; it will be missing in CI", line)
		}
	}
}

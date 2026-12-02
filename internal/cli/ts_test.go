package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/cli"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/impact"
)

// assay:obligation M8-O5
func TestTypeScriptAdapterEndToEnd(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)

	write("package.json", `{"name":"demo","devDependencies":{"vitest":"^1.0.0"}}`)
	write("tsconfig.json", `{"compilerOptions":{"strict":true}}`)
	write("src/money.ts", "export function add(a: number, b: number): number { return a + b }\n")
	write("src/refund.ts", "import { add } from './money'\nexport function refund(): number { return add(1, 1) }\n")
	write("src/refund.test.ts", "import { refund } from './refund'\n// assay:obligation O1\ntest('refund is two', () => { expect(refund()).toBe(2) })\n")
	write("node_modules/.bin/vitest", "#!/bin/sh\necho \"$@\" > .assay/runner.args\nif [ -f .assay/fail.marker ]; then exit 1; fi\nexit 0\n")
	if err := os.Chmod(filepath.Join(dir, "node_modules", ".bin", "vitest"), 0o755); err != nil {
		t.Fatal(err)
	}

	if code, out, errOut := run(t, dir, "init"); code != 0 {
		t.Fatalf("init: %s %s", out, errOut)
	}

	// The repository is detected as TypeScript, so the TS adapter is used.
	cfg, err := os.ReadFile(filepath.Join(dir, ".assay", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), "typescript") {
		t.Fatalf("init did not detect typescript:\n%s", cfg)
	}

	write("changes/chg-ts.yaml", approvedContractDoc("chg-ts"))
	if code, out, errOut := run(t, dir, "contract", "ai-attest", "changes/chg-ts.yaml", "--actor", "test/ai"); code != 0 {
		t.Fatalf("attest: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "approve", "changes/chg-ts.yaml", "--actor", "ronei", "--all-must"); code != 0 {
		t.Fatalf("approve: %s %s", out, errOut)
	}

	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")

	write("src/money.ts", "export function add(a: number, b: number): number { return a + b }\nexport function sub(a: number, b: number): number { return a - b }\n")

	code, out, errOut := run(t, dir, "test", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("test failed (%d):\n%s\n%s", code, out, errOut)
	}
	args, err := os.ReadFile(filepath.Join(dir, ".assay", "runner.args"))
	if err != nil {
		t.Fatalf("the runner was not invoked: %v", err)
	}
	if strings.TrimSpace(string(args)) != "run src/refund.test.ts" {
		t.Fatalf("runner args: %q", string(args))
	}

	// A failing runner must fail the command.
	write(".assay/fail.marker", "")
	if code, _, _ := run(t, dir, "test", "--base", "HEAD"); code == 0 {
		t.Fatal("runner failure was ignored")
	}
	if err := os.Remove(filepath.Join(dir, ".assay", "fail.marker")); err != nil {
		t.Fatal(err)
	}

	// Selection goes through the same graph.
	code, out, errOut = run(t, dir, "select", "--base", "HEAD", "--json")
	if code != 0 {
		t.Fatalf("select failed (%d): %s", code, errOut)
	}
	var rep impact.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("select output: %v\n%s", err, out)
	}
	var selected []string
	for _, s := range rep.Selected {
		selected = append(selected, s.Package)
	}
	if strings.Join(selected, ",") != "src/refund.test.ts" {
		t.Fatalf("selected %v", selected)
	}

	// Mutation is honestly unsupported for TypeScript.
	code, _, errOut = run(t, dir, "mutate", "--base", "HEAD")
	if code == 0 {
		t.Fatal("mutate succeeded on a language without a mutator")
	}
	if !strings.Contains(errOut, "not implemented") {
		t.Fatalf("refusal did not explain itself:\n%s", errOut)
	}

	// Evidence at tier low is tests-only: no coverage, no mutation, and it says so.
	code, out, errOut = run(t, dir, "verify", "changes/chg-ts.yaml", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("verify failed (%d):\n%s\n%s", code, out, errOut)
	}
	c, err := contract.Load(filepath.Join(dir, "changes", "chg-ts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Verification.Verdict != contract.VerdictPass {
		t.Fatalf("verdict %q", c.Verification.Verdict)
	}
	if c.Verification.Evidence == nil || c.Verification.Evidence.Digest == "" {
		t.Fatal("no evidence digest recorded")
	}
	if c.Verification.Coverage == nil || c.Verification.Coverage.ChangedLines != 0 {
		t.Fatalf("coverage is not zero: %+v", c.Verification.Coverage)
	}
	if c.Verification.Mutation != nil {
		t.Fatalf("mutation recorded without a mutator: %+v", c.Verification.Mutation)
	}

	// The tier that requires mutation must refuse, rather than pass silently.
	c.Risk.Tier = contract.TierMedium
	c.Approval.Human.Digest = contract.SemanticDigest(c)
	raw, err := os.ReadFile(filepath.Join(dir, "changes", "chg-ts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), "tier: low", "tier: medium", 1)
	if err := os.WriteFile(filepath.Join(dir, "changes", "chg-ts.yaml"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	// Re-approve because changing the tier changes the meaning.
	if code, out, errOut := run(t, dir, "contract", "state", "changes/chg-ts.yaml", "--to", "in_review"); code != 0 {
		t.Fatalf("reopen: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "ai-attest", "changes/chg-ts.yaml", "--actor", "test/ai"); code != 0 {
		t.Fatalf("re-attest: %s %s", out, errOut)
	}
	if code, out, errOut := run(t, dir, "contract", "approve", "changes/chg-ts.yaml", "--actor", "ronei", "--all-must"); code != 0 {
		t.Fatalf("re-approve: %s %s", out, errOut)
	}
	code, out, errOut = run(t, dir, "verify", "changes/chg-ts.yaml", "--base", "HEAD")
	if code == 0 {
		t.Fatal("medium tier passed without mutation evidence")
	}
	combined := out + errOut
	if !strings.Contains(combined, "E_MUTATION_MISSING") {
		t.Fatalf("medium refusal did not name the missing measurement:\n%s", combined)
	}

	_ = cli.ExitOK
}

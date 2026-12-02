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
	"github.com/ronei-kunkel/assay/internal/mutation"
)

// assay:obligation M8-O5, M9-O3, M9-O4, M9-O5
func TestTypeScriptAdapterEndToEnd(t *testing.T) {
	dir := t.TempDir()
	write := writeTree(t, dir)

	write("package.json", `{"name":"demo","devDependencies":{"vitest":"^1.0.0"}}`)
	write("tsconfig.json", `{"compilerOptions":{"strict":true}}`)
	write("src/money.ts", "export function add(a: number, b: number): number { return a + b }\n")
	write("src/refund.ts", "import { add } from './money'\nexport function refund(): number { return add(1, 1) }\n")
	write("src/refund.test.ts", "import { refund } from './refund'\n// assay:obligation O1\ntest('refund is two', () => { expect(refund()).toBe(2) })\n")
	write("node_modules/.bin/vitest", fakeRunner)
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

	// The runner decides pass/fail from the source, so a mutant can be killed.
	write("src/money.ts", "export function add(a: number, b: number): number { return a + b }\nexport function sub(a: number, b: number): number { return a + b }\n")
	if code, _, _ := run(t, dir, "test", "--base", "HEAD"); code == 0 {
		t.Fatal("runner failure was ignored")
	}
	write("src/money.ts", "export function add(a: number, b: number): number { return a + b }\nexport function sub(a: number, b: number): number { return a - b }\n")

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

	// Mutation now works: a mutant that breaks `a - b` is killed.
	before, err := os.ReadFile(filepath.Join(dir, "src", "money.ts"))
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, dir, "mutate", "--base", "HEAD", "--json")
	if code != 0 {
		t.Fatalf("mutate failed (%d):\n%s\n%s", code, out, errOut)
	}
	var mut mutation.Report
	if err := json.Unmarshal([]byte(out), &mut); err != nil {
		t.Fatalf("mutate output: %v\n%s", err, out)
	}
	if mut.Generated == 0 || mut.Killed == 0 {
		t.Fatalf("no mutant was killed: %+v", mut)
	}
	after, err := os.ReadFile(filepath.Join(dir, "src", "money.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("mutation modified the working tree")
	}

	// Evidence at tier low records real coverage and no mutation requirement.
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
	if c.Verification.Coverage == nil || c.Verification.Coverage.ChangedLines == 0 {
		t.Fatalf("coverage was not measured: %+v", c.Verification.Coverage)
	}

	// Medium requires coverage and mutation; both are now real.
	raw, err := os.ReadFile(filepath.Join(dir, "changes", "chg-ts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), "tier: low", "tier: medium", 1)
	if err := os.WriteFile(filepath.Join(dir, "changes", "chg-ts.yaml"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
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
	if code != 0 {
		t.Fatalf("medium tier failed with real coverage and mutation (%d):\n%s\n%s", code, out, errOut)
	}
	c, err = contract.Load(filepath.Join(dir, "changes", "chg-ts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Verification.Mutation == nil || c.Verification.Mutation.Score == 0 {
		t.Fatalf("mutation was not recorded: %+v", c.Verification.Mutation)
	}

	_ = cli.ExitOK
}

const fakeRunner = `#!/bin/sh
echo "$@" > .assay/runner.args
dir=""
for a in "$@"; do
	case "$a" in
	--coverage.reportsDirectory=*|--coverageDirectory=*) dir="${a#*=}" ;;
	esac
done
if [ -n "$dir" ]; then
	mkdir -p "$dir"
	cat > "$dir/coverage-final.json" <<JSON
{ "$PWD/src/money.ts": { "path": "$PWD/src/money.ts",
  "statementMap": {"0":{"start":{"line":1},"end":{"line":1}},"1":{"start":{"line":2},"end":{"line":2}}},
  "s": {"0":1,"1":1} } }
JSON
fi
if grep -q 'a - b' src/money.ts; then exit 0; fi
exit 1
`

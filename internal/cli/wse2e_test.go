package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/cli"
)

func workspaceFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := writeTree(t, dir)

	write("backend/go.mod", "module example.com/backend\n\ngo 1.26\n")
	write("backend/pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n")
	write("backend/pkg/p_test.go", "package pkg\n\nimport \"testing\"\n\n// assay:obligation O1\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")

	write("frontend/package.json", `{"name":"frontend","devDependencies":{"vitest":"^1.0.0"}}`)
	write("frontend/src/a.ts", "export function value(): number { return 1 }\n")
	write("frontend/src/a.test.ts", "import { value } from './a'\n// assay:obligation O1\ntest('value is one', () => { expect(value()).toBe(1) })\n")
	write("frontend/node_modules/.bin/vitest", "#!/bin/sh\nif grep -q BROKEN src/a.ts; then exit 1; fi\nexit 0\n")
	if err := os.Chmod(filepath.Join(dir, "frontend", "node_modules", ".bin", "vitest"), 0o755); err != nil {
		t.Fatal(err)
	}

	gitDo(t, dir, "init", "-q", "-b", "main")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "base")
	return dir
}

// assay:obligation M10-O3, M10-O4, M10-O5
func TestWorkspaceEndToEnd(t *testing.T) {
	dir := workspaceFixture(t)

	code, out, errOut := run(t, dir, "workspace", "init")
	if code != 0 {
		t.Fatalf("workspace init failed (%d):\n%s\n%s", code, out, errOut)
	}
	for _, rel := range []string{
		"assay.workspace.yaml",
		"backend/.assay/config.yaml",
		"frontend/.assay/config.yaml",
		"backend/changes",
		"frontend/changes",
	} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("workspace init did not create %s: %v", rel, err)
		}
	}
	manifest, _ := os.ReadFile(filepath.Join(dir, "assay.workspace.yaml"))
	if !strings.Contains(string(manifest), "root: backend") || !strings.Contains(string(manifest), "language: typescript") {
		t.Fatalf("manifest is incomplete:\n%s", manifest)
	}

	write := writeTree(t, dir)
	write("backend/changes/chg-be.yaml", approvedContractDoc("chg-be"))
	write("frontend/changes/chg-fe.yaml", approvedContractDoc("chg-fe"))

	// Contract commands route to the module that owns the path.
	for _, c := range []string{"backend/changes/chg-be.yaml", "frontend/changes/chg-fe.yaml"} {
		if code, out, errOut := run(t, dir, "contract", "ai-attest", c, "--actor", "test/ai"); code != 0 {
			t.Fatalf("attest %s: %s %s", c, out, errOut)
		}
		if code, out, errOut := run(t, dir, "contract", "approve", c, "--actor", "ronei", "--all-must"); code != 0 {
			t.Fatalf("approve %s: %s %s", c, out, errOut)
		}
	}
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "approve")

	// next routes to the module that owns the contract path.
	if code, out, errOut := run(t, dir, "next", "backend/changes/chg-be.yaml", "--json"); code != 0 {
		t.Fatalf("next route: %s %s", out, errOut)
	} else if !strings.Contains(out, `"state": "approved"`) {
		t.Fatalf("next did not resolve the module contract:\n%s", out)
	}

	// Change both modules.
	write("backend/pkg/p.go", "package pkg\n\nfunc Value() int { return 1 }\n\nfunc Other() int { return 2 }\n")
	write("frontend/src/a.ts", "export function value(): number { return 1 }\nexport function other(): number { return 2 }\n")

	code, out, errOut = run(t, dir, "test", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("workspace test failed (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "backend") || !strings.Contains(out, "frontend") {
		t.Fatalf("both modules must run:\n%s", out)
	}

	// Approved contracts without evidence block the workspace.
	code, out, _ = run(t, dir, "gate", "--all")
	if code != cli.ExitFindings {
		t.Fatalf("gate passed without evidence (exit %d):\n%s", code, out)
	}
	if !strings.Contains(out, "E_NO_EVIDENCE") {
		t.Fatalf("gate did not name the missing evidence:\n%s", out)
	}

	// Verify every approved contract across modules, then the gate passes.
	code, out, errOut = run(t, dir, "verify", "--all", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("workspace verify failed (%d):\n%s\n%s", code, out, errOut)
	}
	code, out, _ = run(t, dir, "gate", "--all")
	if code != 0 {
		t.Fatalf("gate failed after verification (%d):\n%s", code, out)
	}

	// One failing module fails the workspace, even if the other passes.
	write("frontend/src/a.ts", "export function value(): number { return 1 } // BROKEN\n")
	code, _, _ = run(t, dir, "test", "--base", "HEAD")
	if code == 0 {
		t.Fatal("a failing frontend did not fail the workspace")
	}
	write("frontend/src/a.ts", "export function value(): number { return 1 }\nexport function other(): number { return 2 }\n")

	// A root-level change implicates every module and widens the suite.
	write("Makefile", "all:\n")
	code, out, errOut = run(t, dir, "test", "--base", "HEAD")
	if code != 0 {
		t.Fatalf("root change failed (%d):\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "workspace-level change") {
		t.Fatalf("root change was not reported:\n%s", out)
	}

	// Contracts aggregate across modules.
	_, out, _ = run(t, dir, "contracts", "--paths")
	if !strings.Contains(out, "backend/changes/chg-be.yaml") || !strings.Contains(out, "frontend/changes/chg-fe.yaml") {
		t.Fatalf("contracts did not aggregate:\n%s", out)
	}
}

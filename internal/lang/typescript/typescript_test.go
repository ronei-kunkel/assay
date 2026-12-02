package typescript_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/lang/typescript"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"demo"}`)
	write(t, root, "src/money.ts", "export function add(a: number, b: number): number { return a + b }\n")
	write(t, root, "src/refund.ts", "import { add } from './money'\nexport function refund(): number { return add(1, 1) }\n")
	write(t, root, "src/refund.test.ts", "import { refund } from './refund'\n// assay:obligation O1\ntest('refund is two', () => { expect(refund()).toBe(2) })\n")
	write(t, root, "src/util.ts", "export const x = 1\n")
	write(t, root, "src/util.test.ts", "test('util', () => {})\n")
	write(t, root, "node_modules/dep/index.ts", "export const y = 2\n")
	return root
}

// assay:obligation M8-O1
func TestGraphIsFileLevelAndSelectsImporters(t *testing.T) {
	root := fixture(t)
	adapter := typescript.New()

	g, err := adapter.Graph(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Packages["node_modules/dep/index.ts"]; ok {
		t.Fatal("node_modules was scanned")
	}
	money := g.Packages["src/money.ts"]
	if money == nil {
		t.Fatalf("src/money.ts is not a node; nodes: %v", keys(g.Packages))
	}
	if len(money.Imports) != 0 {
		t.Fatalf("money has imports: %v", money.Imports)
	}
	refund := g.Packages["src/refund.ts"]
	if len(refund.Imports) != 1 || refund.Imports[0] != "src/money.ts" {
		t.Fatalf("refund imports: %v", refund.Imports)
	}

	rep := impact.Select(g, []string{filepath.Join(root, "src/money.ts")})
	var selected []string
	for _, s := range rep.Selected {
		selected = append(selected, s.Package)
	}
	if strings.Join(selected, ",") != "src/refund.test.ts" {
		t.Fatalf("selected %v, want only src/refund.test.ts", selected)
	}
	// The witness chain crosses the non-test module.
	if len(rep.Selected[0].Path) != 3 {
		t.Fatalf("witness path: %v", rep.Selected[0].Path)
	}

	var skipped []string
	for _, s := range rep.Skipped {
		skipped = append(skipped, s.Package)
	}
	if strings.Join(skipped, ",") != "src/util.test.ts" {
		t.Fatalf("skipped %v", skipped)
	}
}

func TestUnattributableFileWidens(t *testing.T) {
	root := fixture(t)
	g, err := typescript.New().Graph(root)
	if err != nil {
		t.Fatal(err)
	}
	// package.json is not a source node: the graph cannot attribute it.
	rep := impact.Select(g, []string{filepath.Join(root, "package.json")})
	if !rep.Widened {
		t.Fatal("package.json did not widen the selection")
	}
	if len(rep.Selected) != 2 {
		t.Fatalf("widening must select every test file, got %d", len(rep.Selected))
	}
}

// assay:obligation M8-O2
func TestBindingsFromAnnotations(t *testing.T) {
	root := fixture(t)
	bindings, warnings := typescript.New().Bindings(root)
	if len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}
	if len(bindings) != 1 {
		t.Fatalf("want 1 binding, got %+v", bindings)
	}
	b := bindings[0]
	if b.Obligation != "O1" || b.File != "src/refund.test.ts" {
		t.Fatalf("binding: %+v", b)
	}
	if !strings.HasSuffix(b.Test, "::refund is two") {
		t.Fatalf("test name: %q", b.Test)
	}
}

// assay:obligation M8-O3
func TestRunnerDetection(t *testing.T) {
	root := fixture(t)
	sel := &impact.Report{Selected: []impact.Selection{{Package: "src/refund.test.ts"}}}

	if _, _, err := typescript.New().TestCommand(root, sel); err == nil {
		t.Fatal("a missing runner must be an error")
	}

	write(t, root, "node_modules/.bin/vitest", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(root, "node_modules", ".bin", "vitest"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin, args, err := typescript.New().TestCommand(root, sel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(bin, filepath.Join("node_modules", ".bin", "vitest")) {
		t.Fatalf("bin: %s", bin)
	}
	if strings.Join(args, " ") != "run src/refund.test.ts" {
		t.Fatalf("args: %v", args)
	}

	// jest takes files directly.
	if err := os.Remove(filepath.Join(root, "node_modules", ".bin", "vitest")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "node_modules/.bin/jest", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(root, "node_modules", ".bin", "jest"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, args, err = typescript.New().TestCommand(root, sel)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(args, " ") != "src/refund.test.ts" {
		t.Fatalf("jest args: %v", args)
	}
}

func TestCapabilities(t *testing.T) {
	ts := typescript.New()
	if ts.SupportsMutation() || ts.SupportsCoverage() {
		t.Fatal("the TypeScript adapter must not claim capabilities it does not have")
	}
	if ts.Name() != "typescript" {
		t.Fatalf("name: %s", ts.Name())
	}
}

func keys(m map[string]*impact.Package) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

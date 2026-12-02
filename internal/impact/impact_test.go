package impact_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/impact"
)

// fixture builds money ← refund ← api, plus an unrelated util.
//
//	api ──imports──▶ refund ──imports──▶ money
//	util (independent)
func fixture() *impact.Graph {
	return impact.NewGraph("/repo", "example.com/m", []*impact.Package{
		{ImportPath: "example.com/m/money", Dir: "/repo/money", TestFiles: []string{"money_test.go"}},
		{ImportPath: "example.com/m/refund", Dir: "/repo/refund", Imports: []string{"example.com/m/money"}, TestFiles: []string{"refund_test.go"}},
		{ImportPath: "example.com/m/api", Dir: "/repo/api", Imports: []string{"example.com/m/refund"}, TestFiles: []string{"api_test.go"}},
		{ImportPath: "example.com/m/util", Dir: "/repo/util", TestFiles: []string{"util_test.go"}},
	})
}

func selectedNames(r *impact.Report) []string {
	out := make([]string, 0, len(r.Selected))
	for _, s := range r.Selected {
		out = append(out, s.Package)
	}
	return out
}

func skippedNames(r *impact.Report) []string {
	out := make([]string, 0, len(r.Skipped))
	for _, s := range r.Skipped {
		out = append(out, s.Package)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// assay:obligation M3-O1
func TestReverseClosureSelectsImporters(t *testing.T) {
	rep := impact.Select(fixture(), []string{"/repo/money/money.go"})

	want := []string{"example.com/m/api", "example.com/m/money", "example.com/m/refund"}
	if got := selectedNames(rep); !equal(got, want) {
		t.Fatalf("selected %v, want %v", got, want)
	}
	if got := skippedNames(rep); !equal(got, []string{"example.com/m/util"}) {
		t.Fatalf("skipped %v, want only util", got)
	}
	if rep.Widened {
		t.Fatalf("unexpected widening: %v", rep.WidenReasons)
	}
	if !equal(rep.ChangedPackages, []string{"example.com/m/money"}) {
		t.Fatalf("changed packages %v", rep.ChangedPackages)
	}
}

// assay:obligation M3-O4
func TestWitnessPath(t *testing.T) {
	rep := impact.Select(fixture(), []string{"/repo/money/money.go"})

	var api *impact.Selection
	for i := range rep.Selected {
		if rep.Selected[i].Package == "example.com/m/api" {
			api = &rep.Selected[i]
		}
	}
	if api == nil {
		t.Fatal("api was not selected")
	}
	want := []string{"example.com/m/money", "example.com/m/refund", "example.com/m/api"}
	if !equal(api.Path, want) {
		t.Fatalf("witness path %v, want %v", api.Path, want)
	}
	if !strings.Contains(api.Reason, "→") {
		t.Fatalf("reason does not read as a chain: %q", api.Reason)
	}

	// A directly changed package has no chain to explain.
	for _, s := range rep.Selected {
		if s.Package == "example.com/m/money" && (s.Reason != "changed" || len(s.Path) != 0) {
			t.Fatalf("direct selection should be reported as changed, got %q %v", s.Reason, s.Path)
		}
	}
}

// assay:obligation M3-O2
func TestUnrecognizedFileWidens(t *testing.T) {
	rep := impact.Select(fixture(), []string{"/repo/Makefile"})
	if !rep.Widened {
		t.Fatal("an unattributable file must widen the selection")
	}
	if len(rep.Selected) != 4 || len(rep.Skipped) != 0 {
		t.Fatalf("widening must select every test package, got %d selected / %d skipped",
			len(rep.Selected), len(rep.Skipped))
	}
	if !strings.Contains(rep.WidenReasons[0], "Makefile") {
		t.Fatalf("widen reason does not name the file: %v", rep.WidenReasons)
	}

	// Ignorable paths must not widen anything.
	quiet := impact.Select(fixture(), []string{"/repo/README.md", "/repo/changes/chg-1.yaml"})
	if quiet.Widened {
		t.Fatalf("docs and contracts must not widen: %v", quiet.WidenReasons)
	}
	if len(quiet.Selected) != 0 {
		t.Fatalf("no package changed, yet %v was selected", selectedNames(quiet))
	}
}

// assay:obligation M3-O3
func TestModuleManifestWidens(t *testing.T) {
	rep := impact.Select(fixture(), []string{"/repo/go.mod"})
	if !rep.Widened {
		t.Fatal("a go.mod change must widen the selection")
	}
	if len(rep.Selected) != 4 {
		t.Fatalf("expected the full suite, got %d", len(rep.Selected))
	}
}

// assay:obligation M3-O6
func TestUntestedChangedPackageIsReported(t *testing.T) {
	g := impact.NewGraph("/repo", "example.com/m", []*impact.Package{
		{ImportPath: "example.com/m/legacy", Dir: "/repo/legacy"},
		{ImportPath: "example.com/m/app", Dir: "/repo/app", Imports: []string{"example.com/m/legacy"}, TestFiles: []string{"app_test.go"}},
	})
	rep := impact.Select(g, []string{"/repo/legacy/legacy.go"})
	if !equal(rep.Untested, []string{"example.com/m/legacy"}) {
		t.Fatalf("untested changed package not reported: %v", rep.Untested)
	}
	if got := selectedNames(rep); !equal(got, []string{"example.com/m/app"}) {
		t.Fatalf("selected %v", got)
	}
}

// assay:obligation M3-O5
func TestSelectionReportIsReadable(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("money/money_test.go", "package money\n\nimport \"testing\"\n\nfunc TestMoney(t *testing.T) {}\n")
	write("refund/refund_test.go", "package refund\n\nimport \"testing\"\n\nfunc TestRefund(t *testing.T) {}\n")
	write("api/api_test.go", "package api\n\nimport \"testing\"\n\nfunc TestAPI(t *testing.T) {}\n")
	write("util/util_test.go", "package util\n\nimport \"testing\"\n\nfunc TestUtil(t *testing.T) {}\n")

	g := impact.NewGraph(dir, "example.com/m", []*impact.Package{
		{ImportPath: "example.com/m/money", Dir: filepath.Join(dir, "money"), TestFiles: []string{"money_test.go"}},
		{ImportPath: "example.com/m/refund", Dir: filepath.Join(dir, "refund"), Imports: []string{"example.com/m/money"}, TestFiles: []string{"refund_test.go"}},
		{ImportPath: "example.com/m/api", Dir: filepath.Join(dir, "api"), Imports: []string{"example.com/m/refund"}, TestFiles: []string{"api_test.go"}},
		{ImportPath: "example.com/m/util", Dir: filepath.Join(dir, "util"), TestFiles: []string{"util_test.go"}},
	})

	rep := impact.Select(g, []string{filepath.Join(dir, "money", "money.go")})
	rep.Base = "origin/main"

	md := rep.Markdown()
	for _, want := range []string{
		"Test selection",
		"`example.com/m/money` → `example.com/m/refund`",
		"example.com/m/util",
		"3 of 4 test package(s) selected",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown is missing %q:\n%s", want, md)
		}
	}

	re := rep.RunRegex()
	if !strings.HasPrefix(re, "^(") || !strings.HasSuffix(re, ")$") {
		t.Fatalf("unexpected run regex: %q", re)
	}
	for _, want := range []string{"TestMoney", "TestRefund", "TestAPI"} {
		if !strings.Contains(re, want) {
			t.Fatalf("run regex is missing %s: %s", want, re)
		}
	}
	if strings.Contains(re, "TestUtil") {
		t.Fatalf("run regex includes a skipped package's test: %s", re)
	}
}

func TestSelectionIsDeterministic(t *testing.T) {
	a := impact.Select(fixture(), []string{"/repo/money/money.go"}).Markdown()
	b := impact.Select(fixture(), []string{"/repo/money/money.go"}).Markdown()
	if a != b {
		t.Fatal("selection output is not deterministic")
	}
}

func TestEmptySelectionIsJSONFriendly(t *testing.T) {
	rep := impact.Select(fixture(), []string{"/repo/README.md"})
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	// A consumer must be able to call len() on these without a nil check.
	for _, key := range []string{"selected", "changed_files", "changed_packages"} {
		if _, ok := decoded[key].([]any); !ok {
			t.Fatalf("%q should be a JSON array, got %T in %s", key, decoded[key], data)
		}
	}
}

// assay:obligation M6-O4
func TestDynamicEdgesSelectWithoutImports(t *testing.T) {
	g := impact.NewGraph("/repo", "example.com/m", []*impact.Package{
		{ImportPath: "example.com/m/core", Dir: "/repo/core"},
		{ImportPath: "example.com/m/harness", Dir: "/repo/harness", TestFiles: []string{"h_test.go"}},
	})

	// Nothing imports core, so a static graph selects nothing.
	if rep := impact.Select(g, []string{"/repo/core/core.go"}); len(rep.Selected) != 0 {
		t.Fatalf("static-only selection included %v", selectedNames(rep))
	}

	// The harness exercised core at runtime without importing it.
	g.SetDynamic(map[string][]string{"example.com/m/core": {"example.com/m/harness"}})

	rep := impact.Select(g, []string{"/repo/core/core.go"})
	if len(rep.Selected) != 1 || rep.Selected[0].Package != "example.com/m/harness" {
		t.Fatalf("dynamic edge did not select the harness: %v", selectedNames(rep))
	}
	if rep.Selected[0].Via != "dynamic" {
		t.Fatalf("selection is not marked dynamic: %q", rep.Selected[0].Via)
	}
	if !strings.Contains(rep.Markdown(), "_runtime_") {
		t.Fatalf("markdown does not mark a runtime edge:\n%s", rep.Markdown())
	}
}

// assay:obligation M6-O5
func TestDynamicGraphCurrent(t *testing.T) {
	d := &impact.DynamicGraph{Tree: "git:a", Dirty: false, Changes: "sha256:x"}
	if !d.Current("git:a", false, "sha256:x") {
		t.Fatal("matching fingerprint reported stale")
	}
	for _, stale := range []struct {
		tree    string
		dirty   bool
		changes string
	}{
		{"git:b", false, "sha256:x"},
		{"git:a", true, "sha256:x"},
		{"git:a", false, "sha256:y"},
	} {
		if d.Current(stale.tree, stale.dirty, stale.changes) {
			t.Fatalf("a changed fingerprint was accepted: %+v", stale)
		}
	}
}

// assay:obligation M7-O4
func TestNeedsContract(t *testing.T) {
	root := "/repo"
	cases := map[string]bool{
		"README.md":                false,
		"docs/design.md":           false,
		"changes/chg-1.yaml":       false,
		"LICENSE":                  false,
		"pkg/x.go":                 true,
		".gitignore":               true,
		".github/workflows/ci.yml": true,
		".assay/policy.yaml":       true,
		"Makefile":                 true,
	}
	for rel, want := range cases {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if got := impact.NeedsContract(root, []string{abs}); got != want {
			t.Fatalf("%s: needsContract=%v, want %v", rel, got, want)
		}
	}
}

// assay:obligation M7-O5
func TestIgnoreIsConfigurableAndNeverHidesGo(t *testing.T) {
	g := fixture()

	// The default ignore covers VCS metadata: no widening.
	if rep := impact.Select(g, []string{"/repo/.gitignore"}); rep.Widened {
		t.Fatalf("default ignore did not cover .gitignore: %v", rep.WidenReasons)
	}

	// An unattributable file widens...
	if rep := impact.Select(g, []string{"/repo/Makefile"}); !rep.Widened {
		t.Fatal("Makefile did not widen")
	}

	// ...unless the repository explicitly ignores it.
	if rep := impact.Select(g, []string{"/repo/Makefile"}, impact.WithIgnore([]string{"Makefile"})); rep.Widened {
		t.Fatal("a configured ignore did not apply")
	}

	// Source is never ignorable, even when a pattern matches it.
	rep := impact.Select(g, []string{"/repo/money/money.go"}, impact.WithIgnore([]string{"*.go", "money/"}))
	if rep.Widened {
		t.Fatalf("source change widened instead of being attributed: %v", rep.WidenReasons)
	}
	if len(rep.ChangedPackages) != 1 || rep.ChangedPackages[0] != "example.com/m/money" {
		t.Fatalf("source change was not attributed: %v", rep.ChangedPackages)
	}
}

package typescript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/mutation"
)

// assay:obligation M9-O1
func TestGenerateOperatorsAndSkips(t *testing.T) {
	src := `const a = x === y
const b = x !== y
const c = n + 1
const d = ok && other
const e = true
const f = "hello"
// comment with === and +
const g = arr.map(v => v + 1)
const h = n ** 2
`
	mutants := generate("a.ts", []byte(src), mutation.Scope{All: true})

	operators := map[string]bool{}
	for _, m := range mutants {
		operators[m.Operator] = true
	}
	for _, want := range []string{
		"=== → !==", "!== → ===", "+ → -", "&& → ||", "true → false", "string → empty",
	} {
		if !operators[want] {
			t.Fatalf("missing operator %q in %v", want, operatorList(mutants))
		}
	}

	// The comment line must not be mutated.
	for _, m := range mutants {
		if m.Line == 7 {
			t.Fatalf("commented code was mutated: %+v", m)
		}
	}

	// `=>` and `**` are skipped, so they do not produce `<`/`>` or `*` mutants.
	for _, m := range mutants {
		if m.Line == 9 && m.Operator == "> → >=" {
			t.Fatalf("arrow was mutated: %+v", m)
		}
		if m.Line == 10 && strings.HasPrefix(m.Operator, "* →") {
			t.Fatalf("exponentiation was mutated: %+v", m)
		}
	}

	// Scope is respected.
	scoped := generate("a.ts", []byte(src), mutation.Scope{Lines: map[int]bool{1: true}})
	if len(scoped) != 1 || scoped[0].Line != 1 {
		t.Fatalf("scope produced %+v", scoped)
	}

	// Applying a mutant changes exactly the operator.
	applied := string(mutants[0].Apply([]byte(src)))
	if strings.Contains(applied, "x === y") && mutants[0].Operator == "=== → !==" {
		t.Fatal("mutant did not apply")
	}
}

// assay:obligation M9-O2
func TestParseIstanbul(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "coverage-final.json")
	body := `{"/repo/src/a.ts":{"path":"/repo/src/a.ts","statementMap":{"0":{"start":{"line":2,"column":0},"end":{"line":3,"column":10}},"1":{"start":{"line":5,"column":0},"end":{"line":5,"column":10}}},"s":{"0":1,"1":0}}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	covered, err := parseIstanbul(path, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	set := covered["src/a.ts"]
	if !set[2] || !set[3] {
		t.Fatalf("executed statement lines missing: %v", set)
	}
	if set[5] {
		t.Fatalf("unexecuted statement counted as covered: %v", set)
	}

	if _, err := parseIstanbul(filepath.Join(root, "missing.json"), "/repo"); err == nil {
		t.Fatal("a missing report must be an error at the parser level")
	}
}

func operatorList(ms []mutation.Mutant) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Operator)
	}
	return out
}

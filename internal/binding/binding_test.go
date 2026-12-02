package binding_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ronei-kunkel/assay/internal/binding"
)

// assay:obligation M1-O10
func TestGoScannerFindsAnnotations(t *testing.T) {
	dir := t.TempDir()

	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("pkg/a_test.go", `package pkg

import "testing"

// assay:obligation O1, O2
func TestBoth(t *testing.T) {}

// assay:obligation O3
func helperFreeFunction() {}

func TestUnbound(t *testing.T) {}

// assay:obligation O4
func notATestButAnnotated() {}
`)

	// A production file must never contribute bindings.
	write("pkg/a.go", `package pkg

// assay:obligation O5
func Production() {}
`)

	// testdata is skipped on purpose.
	write("testdata/x_test.go", `package testdata

// assay:obligation O6
func TestIgnored(t *testing.T) {}
`)

	res, err := binding.ScanGo(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	got := map[string][]string{}
	for _, b := range res.Bindings {
		got[b.Obligation] = append(got[b.Obligation], b.Test)
		if b.Line <= 0 {
			t.Fatalf("binding %+v has no line", b)
		}
		if b.File != "pkg/a_test.go" {
			t.Fatalf("binding %+v has unexpected file", b)
		}
	}

	want := map[string]string{
		"O1": "pkg.TestBoth",
		"O2": "pkg.TestBoth",
		"O3": "pkg.helperFreeFunction",
		"O4": "pkg.notATestButAnnotated",
	}
	for id, test := range want {
		if len(got[id]) != 1 || got[id][0] != test {
			t.Fatalf("obligation %s: want [%s], got %v", id, test, got[id])
		}
	}
	for _, absent := range []string{"O5", "O6"} {
		if len(got[absent]) != 0 {
			t.Fatalf("obligation %s must not be discovered, got %v", absent, got[absent])
		}
	}
	if len(res.Bindings) != 4 {
		t.Fatalf("want 4 bindings, got %d: %+v", len(res.Bindings), res.Bindings)
	}
}

func TestGoScannerToleratesParseErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken_test.go"), []byte("package x\nfunc Test("), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := binding.ScanGo(dir)
	if err != nil {
		t.Fatalf("scan must not fail on unparsable files: %v", err)
	}
	if len(res.ParseErrors) == 0 {
		t.Fatal("expected a parse error to be reported")
	}
}

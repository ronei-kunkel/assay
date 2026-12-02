package lang_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/lang"
)

func touch(t *testing.T, root, name string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assay:obligation M8-O4
func TestAdapterSelection(t *testing.T) {
	goRepo := t.TempDir()
	touch(t, goRepo, "go.mod")
	if got := lang.For(goRepo, config.Default()).Name(); got != "go" {
		t.Fatalf("go repository selected %q", got)
	}

	tsRepo := t.TempDir()
	touch(t, tsRepo, "package.json")
	if got := lang.For(tsRepo, config.Default()).Name(); got != "typescript" {
		t.Fatalf("typescript repository selected %q", got)
	}

	// Configuration wins over detection: a polyglot repo picks explicitly.
	cfg := config.Default()
	cfg.Languages = []string{"typescript"}
	touch(t, goRepo, "package.json")
	if got := lang.For(goRepo, cfg).Name(); got != "typescript" {
		t.Fatalf("configured language ignored: %q", got)
	}
}

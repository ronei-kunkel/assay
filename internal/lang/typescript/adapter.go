package typescript

import (
	"os"
	"path/filepath"

	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
)

// TypeScript knows how to select and run TypeScript/JavaScript tests.
type TypeScript struct{}

// New returns the TypeScript adapter.
func New() TypeScript { return TypeScript{} }

// Name implements lang.Adapter.
func (TypeScript) Name() string { return "typescript" }

// TestCommand implements lang.Adapter.
func (TypeScript) TestCommand(root string, selection *impact.Report) (string, []string, error) {
	bin, runner := runnerBin(root)
	if bin == "" {
		return "", nil, errNoRunner
	}
	files := selectedFiles(selection)
	if len(files) == 0 {
		return "", nil, errNoSelection
	}

	if runner == "vitest" {
		return bin, append([]string{"run"}, files...), nil
	}
	return bin, files, nil
}

// Checks implements lang.Adapter. TypeScript has no static check wired yet:
// claiming one that did not run would be a lie.
func (TypeScript) Checks(string, *impact.Report) []evidence.CheckRecord { return nil }

// SupportsCoverage implements lang.Adapter.
func (TypeScript) SupportsCoverage() bool { return true }

// SupportsMutation implements lang.Adapter.
func (TypeScript) SupportsMutation() bool { return true }

func runnerBin(root string) (bin, name string) {
	for _, candidate := range []string{"vitest", "jest"} {
		path := filepath.Join(root, "node_modules", ".bin", candidate)
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path, candidate
		}
	}
	return "", ""
}

// Package lang selects the language adapter for a repository.
package lang

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/lang/golang"
	"github.com/ronei-kunkel/assay/internal/lang/typescript"
	"github.com/ronei-kunkel/assay/internal/mutation"
)

// Adapter isolates everything that knows about a language.
type Adapter interface {
	// Name is the language identifier used in configuration.
	Name() string

	// Graph builds the dependency graph used for fail-closed selection.
	Graph(root string) (*impact.Graph, error)

	// Bindings finds the tests annotated with assay:obligation.
	Bindings(root string) (bindings []contract.TestBinding, warnings []string)

	// TestCommand returns the command that runs the selected tests.
	TestCommand(root string, selection *impact.Report) (bin string, args []string, err error)

	// Checks returns the static checks this language supports for a selection.
	Checks(root string, selection *impact.Report) []evidence.CheckRecord

	// SupportsCoverage and SupportsMutation report what the adapter can measure.
	SupportsCoverage() bool
	SupportsMutation() bool
}

// Coverer runs the selected tests with coverage and returns the executed lines
// per repository-relative file.
type Coverer interface {
	Coverage(root string, selection *impact.Report, outDir string) (covered map[string]map[int]bool, output string, passed bool, err error)
}

// Mutator generates and executes mutants for the language.
type Mutator interface {
	// Baseline verifies that the unmutated suite passes.
	Baseline(root string, selection *impact.Report, timeout time.Duration) error

	GenerateMutants(root string, targets map[string]mutation.Scope) (mutants []mutation.Mutant, sources map[string][]byte, generated int, err error)
	RunMutants(root string, mutants []mutation.Mutant, sources map[string][]byte, selection *impact.Report, timeout time.Duration) ([]mutation.Result, error)
}

// For picks the adapter from configuration, then from repository markers.
func For(root string, cfg *config.Config) Adapter {
	if cfg != nil {
		for _, l := range cfg.Languages {
			switch strings.ToLower(strings.TrimSpace(l)) {
			case "typescript", "ts", "javascript", "js":
				return typescript.New()
			case "go":
				return golang.New()
			}
		}
	}

	if exists(filepath.Join(root, "go.mod")) {
		return golang.New()
	}
	if exists(filepath.Join(root, "package.json")) {
		return typescript.New()
	}
	return golang.New()
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

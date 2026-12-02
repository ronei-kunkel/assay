// Package golang is the Go adapter.
package golang

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/binding"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
)

// Go knows how to select and check Go modules.
type Go struct{}

// New returns the Go adapter.
func New() Go { return Go{} }

// Name implements lang.Adapter.
func (Go) Name() string { return "go" }

// Graph implements lang.Adapter.
func (Go) Graph(root string) (*impact.Graph, error) { return impact.LoadGraph(root) }

// Bindings implements lang.Adapter.
func (Go) Bindings(root string) ([]contract.TestBinding, []string) {
	res, err := binding.ScanGo(root)
	if err != nil {
		return nil, []string{err.Error()}
	}
	return res.Bindings, res.ParseErrors
}

// TestCommand implements lang.Adapter.
func (Go) TestCommand(root string, selection *impact.Report) (string, []string, error) {
	var pkgs []string
	for _, s := range selection.Selected {
		pkgs = append(pkgs, s.Package)
	}
	if len(pkgs) == 0 {
		return "", nil, errors.New("no test package selected")
	}
	return "go", append([]string{"test", "-count=1"}, pkgs...), nil
}

// Checks implements lang.Adapter.
func (Go) Checks(root string, selection *impact.Report) []evidence.CheckRecord {
	var pkgs []string
	for _, s := range selection.Selected {
		pkgs = append(pkgs, s.Package)
	}
	var files []string
	for _, f := range selection.ChangedFiles {
		if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
			continue
		}
		if rel, err := filepath.Rel(root, f); err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
	}

	var out []evidence.CheckRecord
	if len(pkgs) > 0 {
		out = append(out, runCheck(root, "go vet", "go", append([]string{"vet"}, pkgs...)...))
	}
	if len(files) > 0 {
		out = append(out, runCheck(root, "gofmt", "gofmt", append([]string{"-l"}, files...)...))
	}
	return out
}

// SupportsCoverage implements lang.Adapter.
func (Go) SupportsCoverage() bool { return true }

// SupportsMutation implements lang.Adapter.
func (Go) SupportsMutation() bool { return true }

func runCheck(root, name, tool string, args ...string) evidence.CheckRecord {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	findings := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			findings++
		}
	}

	rec := evidence.CheckRecord{Name: name, Status: "pass", Findings: findings}
	if err != nil || findings > 0 {
		rec.Status = "fail"
		rec.Detail = truncate(text, 500)
	}
	return rec
}

func truncate(s string, max int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

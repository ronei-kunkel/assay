// Package golang is the Go adapter.
package golang

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/binding"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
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

// Coverage implements lang.Coverer.
func (Go) Coverage(root string, selection *impact.Report, outDir string) (map[string]map[int]bool, string, bool, error) {
	covered := map[string]map[int]bool{}
	pkgs := selectedPackages(selection)
	if len(pkgs) == 0 {
		return covered, "", true, nil
	}

	profile := filepath.Join(outDir, "coverage.out")
	out, passed := runGoTest(root, pkgs, profile)
	data, err := os.ReadFile(profile)
	if err != nil {
		return covered, out, passed, nil
	}
	for key, lines := range evidence.ParseCoverage(data) {
		rel := key
		if selection.Module != "" && strings.HasPrefix(key, selection.Module+"/") {
			rel = strings.TrimPrefix(key, selection.Module+"/")
		}
		covered[rel] = lines
	}
	return covered, out, passed, nil
}

// Baseline implements lang.Mutator.
func (Go) Baseline(root string, selection *impact.Report, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	return (mutation.Runner{
		RootDir:  root,
		Packages: selectedPackages(selection),
		Timeout:  timeout,
	}).Baseline(ctx)
}

// GenerateMutants implements lang.Mutator.
func (Go) GenerateMutants(root string, targets map[string]mutation.Scope) ([]mutation.Mutant, map[string][]byte, int, error) {
	rels := make([]string, 0, len(targets))
	for rel := range targets {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	sources := make(map[string][]byte, len(rels))
	var mutants []mutation.Mutant
	generated := 0
	for _, rel := range rels {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, nil, 0, err
		}
		sources[rel] = src
		found, err := mutation.Generate(rel, src, targets[rel])
		if err != nil {
			return nil, nil, 0, err
		}
		generated += len(found)
		mutants = append(mutants, found...)
	}

	sort.SliceStable(mutants, func(i, j int) bool {
		if mutants[i].File != mutants[j].File {
			return mutants[i].File < mutants[j].File
		}
		if mutants[i].Line != mutants[j].Line {
			return mutants[i].Line < mutants[j].Line
		}
		return mutants[i].Operator < mutants[j].Operator
	})
	return mutants, sources, generated, nil
}

// RunMutants implements lang.Mutator.
func (Go) RunMutants(root string, mutants []mutation.Mutant, sources map[string][]byte, selection *impact.Report, timeout time.Duration) ([]mutation.Result, error) {
	runner := mutation.Runner{
		RootDir:  root,
		Packages: selectedPackages(selection),
		Timeout:  timeout,
	}
	return runner.Run(mutants, sources)
}

func selectedPackages(selection *impact.Report) []string {
	out := make([]string, 0, len(selection.Selected))
	for _, s := range selection.Selected {
		out = append(out, s.Package)
	}
	return out
}

func runGoTest(root string, pkgs []string, profile string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	args := append([]string{"test", "-count=1", "-coverprofile=" + profile}, pkgs...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

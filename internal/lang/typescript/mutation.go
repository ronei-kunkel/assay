package typescript

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
)

var (
	errNoRunner    = errors.New("no test runner found: install vitest or jest in node_modules")
	errNoSelection = errors.New("no test file selected")
)

// Baseline implements lang.Mutator.
func (TypeScript) Baseline(root string, selection *impact.Report, timeout time.Duration) error {
	bin, args, err := TypeScript{}.TestCommand(root, selection)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
		return fmt.Errorf("baseline test run is failing: %s", line)
	}
	return nil
}

// GenerateMutants implements lang.Mutator.
func (TypeScript) GenerateMutants(root string, targets map[string]mutation.Scope) ([]mutation.Mutant, map[string][]byte, int, error) {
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
		found := generate(rel, src, targets[rel])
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
//
// The project is copied to a temporary directory so the working tree is never
// modified: a killed process can only leave a discarded copy behind. node_modules
// is symlinked, not copied.
func (TypeScript) RunMutants(root string, mutants []mutation.Mutant, sources map[string][]byte, selection *impact.Report, timeout time.Duration) ([]mutation.Result, error) {
	work, err := os.MkdirTemp("", "assay-ts-mutation-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	if err := copyProject(root, work); err != nil {
		return nil, err
	}
	if err := linkNodeModules(root, work); err != nil {
		return nil, err
	}

	bin, args, err := TypeScript{}.TestCommand(work, selection)
	if err != nil {
		return nil, err
	}

	results := make([]mutation.Result, 0, len(mutants))
	for _, m := range mutants {
		src, ok := sources[m.File]
		if !ok {
			return nil, fmt.Errorf("no source loaded for %s", m.File)
		}
		target := filepath.Join(work, filepath.FromSlash(m.File))
		if err := os.WriteFile(target, m.Apply(src), 0o644); err != nil {
			return nil, err
		}

		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		cmd := newCommand(bin, args, work)
		out, runErr := cmd.CombinedOutput()
		timedOut := ctx.Err() == context.DeadlineExceeded
		cancel()

		// Restore before the next mutant, and even if the run failed.
		_ = os.WriteFile(target, src, 0o644)

		outcome := mutation.ClassifyRun(runErr != nil, timedOut, string(out))
		results = append(results, mutation.Result{
			Mutant:   m,
			Outcome:  outcome,
			Detail:   mutation.Detail(outcome, string(out)),
			Duration: time.Since(started),
		})
	}
	return results, nil
}

var copySkipDirs = map[string]bool{
	"node_modules": true, ".git": true, ".assay": true, "dist": true,
	"build": true, "coverage": true, ".next": true, "out": true, "vendor": true,
}

func copyProject(root, work string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if copySkipDirs[d.Name()] {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(work, rel), 0o755)
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		return os.WriteFile(filepath.Join(work, rel), data, info.Mode().Perm())
	})
}

func linkNodeModules(root, work string) error {
	src := filepath.Join(root, "node_modules")
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return nil // no node_modules: TestCommand will fail with a clear message
	}
	return os.Symlink(src, filepath.Join(work, "node_modules"))
}

func newCommand(bin string, args []string, dir string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	return cmd
}

func selectedFiles(selection *impact.Report) []string {
	out := make([]string, 0, len(selection.Selected))
	for _, s := range selection.Selected {
		out = append(out, s.Package)
	}
	return out
}

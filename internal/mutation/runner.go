package mutation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Result is the outcome of running the tests against one mutant.
type Result struct {
	Mutant   Mutant        `json:"mutant"`
	Outcome  Outcome       `json:"outcome"`
	Detail   string        `json:"detail,omitempty"`
	Duration time.Duration `json:"duration_ms"`
}

// Runner executes the selected tests against each mutant using `go test
// -overlay`, so the working tree is never modified.
type Runner struct {
	RootDir  string
	Packages []string
	Timeout  time.Duration
}

// Baseline verifies that the unmutated suite passes. Without a green baseline
// every mutant looks killed, which would be a lie.
func (r Runner) Baseline(ctx context.Context) error {
	args := append([]string{"test", "-count=1"}, r.Packages...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = r.RootDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &BaselineError{Output: string(out)}
	}
	return nil
}

// Run executes every mutant in order and returns one result per mutant.
func (r Runner) Run(mutants []Mutant, sources map[string][]byte) ([]Result, error) {
	tmp, err := os.MkdirTemp("", "assay-mutation-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	results := make([]Result, 0, len(mutants))
	for i, m := range mutants {
		src, ok := sources[m.File]
		if !ok {
			return nil, fmt.Errorf("no source loaded for %s", m.File)
		}

		mutantPath := filepath.Join(tmp, fmt.Sprintf("m%04d.go", i))
		if err := os.WriteFile(mutantPath, m.Apply(src), 0o644); err != nil {
			return nil, err
		}

		overlay := map[string]any{
			"Replace": map[string]string{
				filepath.Join(r.RootDir, filepath.FromSlash(m.File)): mutantPath,
			},
		}
		data, err := json.Marshal(overlay)
		if err != nil {
			return nil, err
		}
		overlayPath := filepath.Join(tmp, fmt.Sprintf("o%04d.json", i))
		if err := os.WriteFile(overlayPath, data, 0o644); err != nil {
			return nil, err
		}

		started := time.Now()
		out, failed, timedOut := r.runOne(overlayPath)
		elapsed := time.Since(started)

		outcome := ClassifyRun(failed, timedOut, out)
		results = append(results, Result{
			Mutant:   m,
			Outcome:  outcome,
			Detail:   Detail(outcome, out),
			Duration: elapsed,
		})
	}
	return results, nil
}

// runOne runs the selected packages against one overlay. It returns the combined
// output, whether the run failed, and whether it exceeded the timeout.
//
// The error value of exec is intentionally reduced to a boolean: a failing test
// is the signal we want, and the output distinguishes a test failure from a
// compile failure.
func (r Runner) runOne(overlayPath string) (string, bool, bool) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := append([]string{"test", "-count=1", "-overlay=" + overlayPath}, r.Packages...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = r.RootDir
	out, err := cmd.CombinedOutput()

	return string(out), err != nil, ctx.Err() == context.DeadlineExceeded
}

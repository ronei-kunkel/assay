package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
)

func (a *app) cmdMutate(args []string) int {
	fs := flag.NewFlagSet("mutate", flag.ContinueOnError)
	fs.SetOutput(a.err)
	base := fs.String("base", "HEAD", "git ref the working tree is compared against")
	maxMutants := fs.Int("max-mutants", 30, "cap on the number of mutants executed")
	timeout := fs.Duration("timeout", 60*time.Second, "per-mutant timeout")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	asMarkdown := fs.Bool("md", false, "emit a markdown report")
	failUnder := fs.Float64("fail-under", -1, "exit 1 when the score is below this fraction (0..1)")
	dir := fs.String("dir", "", "module directory (default: repository root)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	root := a.root
	if *dir != "" {
		p := *dir
		if !filepath.IsAbs(p) {
			cwd, _ := os.Getwd()
			p = filepath.Join(cwd, p)
		}
		root = filepath.Clean(p)
	}

	changed, err := gitChangedFiles(root, *base)
	if err != nil {
		fmt.Fprintf(a.err, "assay mutate: %v\n", err)
		return ExitFindings
	}

	graph, err := impact.LoadGraph(root)
	if err != nil {
		fmt.Fprintf(a.err, "assay mutate: %v\n", err)
		return ExitFindings
	}
	selection := impact.Select(graph, changed)

	var packages []string
	for _, s := range selection.Selected {
		packages = append(packages, s.Package)
	}
	if len(packages) == 0 {
		fmt.Fprintf(a.err, "assay mutate: no test package is selected, so mutation has nothing to measure\n")
		return ExitFindings
	}

	type target struct {
		rel   string
		abs   string
		scope mutation.Scope
	}
	var targets []target
	for _, abs := range changed {
		if !strings.HasSuffix(abs, ".go") || strings.HasSuffix(abs, "_test.go") {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue // deleted: nothing left to mutate
		}
		rel := relTo(root, abs)
		scope, err := changedScope(root, *base, rel)
		if err != nil {
			fmt.Fprintf(a.err, "assay mutate: %v\n", err)
			return ExitFindings
		}
		targets = append(targets, target{rel: rel, abs: abs, scope: scope})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].rel < targets[j].rel })

	if len(targets) == 0 {
		fmt.Fprintln(a.out, "no mutable Go files in the changeset")
		return ExitOK
	}

	sources := map[string][]byte{}
	var mutants []mutation.Mutant
	generated := 0
	for _, t := range targets {
		src, err := os.ReadFile(t.abs)
		if err != nil {
			fmt.Fprintf(a.err, "assay mutate: %v\n", err)
			return ExitFindings
		}
		sources[t.rel] = src

		found, err := mutation.Generate(t.rel, src, t.scope)
		if err != nil {
			fmt.Fprintf(a.err, "assay mutate: %v\n", err)
			return ExitFindings
		}
		generated += len(found)
		mutants = append(mutants, found...)
	}

	if len(mutants) == 0 {
		fmt.Fprintln(a.out, "no mutable expression on the changed lines")
		return ExitOK
	}

	truncated := false
	if *maxMutants > 0 && len(mutants) > *maxMutants {
		mutants = mutants[:*maxMutants]
		truncated = true
	}

	runner := mutation.Runner{RootDir: root, Packages: packages, Timeout: *timeout}
	baselineCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	err = runner.Baseline(baselineCtx)
	cancel()
	if err != nil {
		fmt.Fprintf(a.err, "assay mutate: %v\n", err)
		fmt.Fprintln(a.err, "a mutation score computed on a red baseline is meaningless; fix the suite first")
		return ExitFindings
	}

	results, err := runner.Run(mutants, sources)
	if err != nil {
		fmt.Fprintf(a.err, "assay mutate: %v\n", err)
		return ExitFindings
	}

	rep := mutation.NewReport(results)
	rep.Base = *base
	rep.Packages = packages
	rep.Generated = generated
	rep.MaxMutants = *maxMutants
	rep.Truncated = truncated

	switch {
	case *asJSON:
		data, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Fprintln(a.out, string(data))
	case *asMarkdown:
		fmt.Fprint(a.out, rep.Markdown())
	default:
		a.printMutation(rep)
	}

	if *failUnder >= 0 && rep.Score < *failUnder {
		fmt.Fprintf(a.err, "\nassay mutate: score %.1f%% is below the required %.1f%%\n",
			rep.Score*100, *failUnder*100)
		return ExitFindings
	}
	return ExitOK
}

func (a *app) printMutation(rep *mutation.Report) {
	fmt.Fprintf(a.out, "mutation · base %s · %d package(s)\n\n", rep.Base, len(rep.Packages))
	fmt.Fprintf(a.out, "  killed    %d\n", rep.Killed)
	fmt.Fprintf(a.out, "  survived  %d\n", rep.Survived)
	fmt.Fprintf(a.out, "  timeout   %d\n", rep.Timeout)
	fmt.Fprintf(a.out, "  invalid   %d\n", rep.Invalid)
	fmt.Fprintf(a.out, "  score     %.1f%% (%d/%d)\n", rep.Score*100, rep.Killed, rep.Valid())

	if rep.Truncated {
		fmt.Fprintf(a.out, "\n  ! capped at %d of %d generated mutants (--max-mutants)\n",
			rep.MaxMutants, rep.Generated)
	}

	if survivors := rep.Survivors(); len(survivors) > 0 {
		fmt.Fprintln(a.out, "\nsurvivors")
		for _, s := range survivors {
			fmt.Fprintf(a.out, "  ! %s:%d  %s\n", s.Mutant.File, s.Mutant.Line, s.Mutant.Operator)
			if s.Detail != "" {
				fmt.Fprintf(a.out, "      %s\n", s.Detail)
			}
		}
	}
}

// changedScope returns the new-side lines a file changed, or all lines for a
// file that did not exist at the base.
func changedScope(root, base, rel string) (mutation.Scope, error) {
	out, err := exec.Command("git", "-C", root, "diff", "-U0", "--no-color", "--no-renames", base, "--", rel).Output()
	if err != nil {
		return mutation.Scope{}, fmt.Errorf("git diff %s: %w", rel, err)
	}
	lines := mutation.ParseDiffHunks(string(out))
	if len(lines) == 0 {
		return mutation.Scope{All: true}, nil
	}
	return mutation.Scope{Lines: lines}, nil
}

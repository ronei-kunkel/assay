package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/impact"
)

func (a *app) cmdSelect(args []string) int {
	fs := flag.NewFlagSet("select", flag.ContinueOnError)
	fs.SetOutput(a.err)
	base := fs.String("base", "HEAD", "git ref the working tree is compared against")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	asMarkdown := fs.Bool("md", false, "emit a markdown selection report")
	runRegex := fs.Bool("run-regex", false, "print only a -run regex covering the selection")
	dir := fs.String("dir", "", "module directory (default: repository root)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if *dir == "" {
		if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
			if *runRegex {
				fmt.Fprint(a.err, "assay select: --run-regex is per module; use --dir <module>\n")
				return ExitUsage
			}
			return a.cmdSelectWorkspace(ws, *base, *asJSON, *asMarkdown)
		}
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
		fmt.Fprintf(a.err, "assay select: %v\n", err)
		return ExitFindings
	}

	graph, err := a.loadImpactGraph(root)
	if err != nil {
		fmt.Fprintf(a.err, "assay select: %v\n", err)
		return ExitFindings
	}

	rep := impact.Select(graph, changed, impact.WithIgnore(a.ignorePatterns()))
	rep.Base = *base

	switch {
	case *runRegex:
		fmt.Fprintln(a.out, rep.RunRegex())
		return ExitOK
	case *asJSON:
		data, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Fprintln(a.out, string(data))
		return ExitOK
	case *asMarkdown:
		fmt.Fprint(a.out, rep.Markdown())
		return ExitOK
	}

	a.printSelection(rep)
	return ExitOK
}

func (a *app) printSelection(rep *impact.Report) {
	fmt.Fprintf(a.out, "test selection · base %s · module %s\n\n", rep.Base, rep.Module)

	if len(rep.ChangedFiles) == 0 {
		fmt.Fprintln(a.out, "no changed files against the base")
		return
	}

	fmt.Fprintln(a.out, "changed")
	for _, f := range rep.ChangedFiles {
		fmt.Fprintf(a.out, "  · %s\n", relTo(rep.RootDir, f))
	}
	fmt.Fprintln(a.out)

	if rep.Widened {
		fmt.Fprintln(a.out, "WIDENED to the full module suite")
		for _, reason := range rep.WidenReasons {
			fmt.Fprintf(a.out, "  ! %s\n", reason)
		}
		fmt.Fprintln(a.out)
	}

	fmt.Fprintf(a.out, "selected %d of %d test package(s) · %d test function(s)\n",
		len(rep.Selected), len(rep.Selected)+len(rep.Skipped), rep.TestCount())
	width := 0
	for _, s := range rep.Selected {
		if len(s.Package) > width {
			width = len(s.Package)
		}
	}
	for _, s := range rep.Selected {
		fmt.Fprintf(a.out, "  ✓ %-*s  %s\n", width, s.Package, reasonOf(s))
	}

	if len(rep.Skipped) > 0 {
		fmt.Fprintln(a.out, "\nskipped (no path to the change)")
		for _, s := range rep.Skipped {
			fmt.Fprintf(a.out, "  · %s\n", s.Package)
		}
	}

	if len(rep.Untested) > 0 {
		fmt.Fprintln(a.out, "\nchanged packages with no tests")
		for _, p := range rep.Untested {
			fmt.Fprintf(a.out, "  ! %s\n", p)
		}
	}
}

func reasonOf(s impact.Selection) string {
	if len(s.Path) > 1 {
		return strings.Join(s.Path, " → ")
	}
	return s.Reason
}

// gitChangedFiles returns absolute paths changed between the working tree and
// base, including untracked files.
func gitChangedFiles(root, base string) ([]string, error) {
	// "root" means the whole tree: used for a first push, where there is no
	// parent commit to diff against.
	if base == RootBase {
		out, err := exec.Command("git", "-C", root, "ls-files", "--", ".").Output()
		if err != nil {
			return nil, fmt.Errorf("git ls-files: %w", err)
		}
		diff := out
		return absolutePaths(root, string(diff), "")
	}

	if _, err := exec.Command("git", "-C", root, "rev-parse", "--verify", "--quiet", base).Output(); err != nil {
		return nil, fmt.Errorf("%q is not a git ref in %s", base, root)
	}

	diff, err := exec.Command("git", "-C", root, "diff", "--name-only", "--no-renames", "--relative", base, "--", ".").Output()
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	untracked, err := exec.Command("git", "-C", root, "ls-files", "--others", "--exclude-standard", "--", ".").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}

	return absolutePaths(root, string(diff), string(untracked))
}

// RootBase is the pseudo-ref meaning "the whole tree".
const RootBase = "root"

// absolutePaths turns git's relative paths into absolute ones.
func absolutePaths(root, diff, untracked string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, blob := range []string{diff, untracked} {
		for _, line := range strings.Split(blob, "\n") {
			rel := strings.TrimSpace(line)
			if rel == "" || seen[rel] {
				continue
			}
			seen[rel] = true
			out = append(out, filepath.Join(root, filepath.FromSlash(rel)))
		}
	}
	return out, nil
}

// ignorePatterns reads the repository's selection ignore list.
func (a *app) ignorePatterns() []string {
	cfg, err := config.Load(a.root)
	if err != nil {
		return nil
	}
	return cfg.Selection.Ignore
}

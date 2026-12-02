package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/impact"
)

func (a *app) cmdTest(args []string) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(a.err)
	base := fs.String("base", "HEAD", "git ref the working tree is compared against")
	explicit := fs.String("contract", "", "contract that authorises this change")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	dir := fs.String("dir", "", "module directory (default: repository root)")
	timeout := fs.Duration("timeout", 10*time.Minute, "go test timeout")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if *dir == "" {
		if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
			return a.cmdTestWorkspace(ws, *base, *asJSON)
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
		fmt.Fprintf(a.err, "assay test: %v\n", err)
		return ExitFindings
	}

	if len(changed) == 0 {
		if *asJSON {
			fmt.Fprintln(a.out, `{"base": "`+*base+`", "nothing_to_run": true}`)
		} else {
			fmt.Fprintf(a.out, "no changes against %s; nothing to run\n", *base)
		}
		return ExitOK
	}

	// Pure documentation authorises no code, so it needs no declaration.
	if !impact.NeedsContract(root, changed) {
		if *asJSON {
			data, _ := json.MarshalIndent(map[string]any{
				"base": *base, "needs_contract": false, "nothing_to_run": true,
			}, "", "  ")
			fmt.Fprintln(a.out, string(data))
		} else {
			fmt.Fprintln(a.out, "documentation-only change; nothing to run")
		}
		return ExitOK
	}

	cfg, err := config.Load(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay test: %v\n", err)
		return ExitFindings
	}

	path, err := a.resolveForChange(root, changed, cfg, *explicit)
	if err != nil {
		fmt.Fprintf(a.err, "assay test: %v\n", err)
		return ExitFindings
	}
	c, err := contract.Load(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay test: %v\n", err)
		return ExitFindings
	}
	if !c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay test: contract %s is %s; approve it before running code:\n  assay next %s\n",
			c.ID, c.State, relTo(a.root, path))
		return ExitFindings
	}

	graph, err := a.loadImpactGraph(root)
	if err != nil {
		fmt.Fprintf(a.err, "assay test: %v\n", err)
		return ExitFindings
	}
	selection := impact.Select(graph, changed, impact.WithIgnore(cfg.Selection.Ignore))
	selection.Base = *base

	var packages []string
	for _, s := range selection.Selected {
		packages = append(packages, s.Package)
	}

	if len(packages) == 0 {
		if len(selection.ChangedPackages) > 0 {
			fmt.Fprintf(a.err, "assay test: E_NO_TEST_SELECTED — changed packages have no tests: %s\n",
				strings.Join(selection.ChangedPackages, ", "))
			return ExitFindings
		}
		if *asJSON {
			data, _ := json.MarshalIndent(map[string]any{
				"contract": c.ID, "base": *base, "selection": selection,
				"nothing_to_run": true,
			}, "", "  ")
			fmt.Fprintln(a.out, string(data))
		} else {
			fmt.Fprintf(a.out, "nothing to run · %s · base %s\n", c.ID, *base)
		}
		return ExitOK
	}

	if !*asJSON {
		a.printTestSelection(selection, c.ID, *base)
	}

	bin, args, cmdErr := adapterFor(root).TestCommand(root, selection)
	if cmdErr != nil {
		fmt.Fprintf(a.err, "assay test: %v\n", cmdErr)
		return ExitFindings
	}
	passed, output := runCommand(root, bin, args, *timeout, a.out, a.err, *asJSON)

	if *asJSON {
		data, _ := json.MarshalIndent(struct {
			Contract  string         `json:"contract"`
			Base      string         `json:"base"`
			Selection *impact.Report `json:"selection"`
			Tests     struct {
				Packages []string `json:"packages"`
				Passed   bool     `json:"passed"`
				Output   string   `json:"output,omitempty"`
			} `json:"tests"`
		}{Contract: c.ID, Base: *base, Selection: selection,
			Tests: struct {
				Packages []string `json:"packages"`
				Passed   bool     `json:"passed"`
				Output   string   `json:"output,omitempty"`
			}{Packages: packages, Passed: passed, Output: output}}, "", "  ")
		fmt.Fprintln(a.out, string(data))
		if !passed {
			return ExitFindings
		}
		return ExitOK
	}

	if passed {
		fmt.Fprintf(a.out, "\nok · %d test package(s)\n", len(packages))
		return ExitOK
	}
	fmt.Fprintf(a.out, "\nFAILED · %d test package(s)\n", len(packages))
	return ExitFindings
}

// resolveForChange finds the contract that authorises a changeset. There is no
// way to skip this: a non-documentation change without a contract fails.
func (a *app) resolveForChange(root string, changed []string, cfg *config.Config, explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		p := explicit
		if !filepath.IsAbs(p) {
			cwd, _ := os.Getwd()
			p = filepath.Join(cwd, p)
		}
		return filepath.Clean(p), nil
	}

	contractsDir := filepath.Join(root, cfg.Contracts)
	var changedContracts []string
	for _, abs := range changed {
		if isWithin(contractsDir, abs) && (strings.HasSuffix(abs, ".yaml") || strings.HasSuffix(abs, ".yml")) {
			changedContracts = append(changedContracts, abs)
		}
	}
	if len(changedContracts) == 1 {
		return changedContracts[0], nil
	}
	if len(changedContracts) > 1 {
		return "", fmt.Errorf("multiple contracts changed; pass --contract explicitly: %s",
			strings.Join(relAll(root, changedContracts), ", "))
	}

	paths, err := a.contractPaths(nil, true)
	if err == nil {
		var active []string
		for _, p := range paths {
			c, err := contract.Load(p)
			if err != nil {
				continue
			}
			if c.State.Active() {
				active = append(active, p)
			}
		}
		if len(active) == 1 {
			return active[0], nil
		}
		if len(active) > 1 {
			return "", fmt.Errorf("multiple active contracts; pass --contract explicitly: %s",
				strings.Join(relAll(root, active), ", "))
		}
	}

	return "", errors.New("no contract authorises this change; a change starts with a declaration:\n  assay contract new --id <id> --title \"...\"")
}

func (a *app) printTestSelection(sel *impact.Report, contractID, base string) {
	fmt.Fprintf(a.out, "assay test · %s · base %s\n\n", contractID, base)
	fmt.Fprintln(a.out, "changed")
	for _, f := range sel.ChangedFiles {
		fmt.Fprintf(a.out, "  · %s\n", relTo(sel.RootDir, f))
	}
	if sel.Widened {
		fmt.Fprintln(a.out, "\nWIDENED to the full module suite")
		for _, r := range sel.WidenReasons {
			fmt.Fprintf(a.out, "  ! %s\n", r)
		}
	}
	fmt.Fprintf(a.out, "\nselected %d of %d test package(s)\n", len(sel.Selected), len(sel.Selected)+len(sel.Skipped))
	for _, s := range sel.Selected {
		fmt.Fprintf(a.out, "  ✓ %-46s %s\n", s.Package, reasonOf(s))
	}
	fmt.Fprintln(a.out)
}

func runCommand(root, bin string, args []string, timeout time.Duration, out, errOut io.Writer, capture bool) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = root

	if capture {
		data, err := cmd.CombinedOutput()
		return err == nil, truncateOutput(string(data), 8000)
	}
	cmd.Stdout = out
	cmd.Stderr = errOut
	return cmd.Run() == nil, ""
}

func relAll(root string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, relTo(root, p))
	}
	return out
}

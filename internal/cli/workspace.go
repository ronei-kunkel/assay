package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/workspace"
)

// loadWorkspace returns the workspace manifest, if this root has one.
func (a *app) loadWorkspace() (*workspace.Workspace, error) {
	return workspace.Load(a.root)
}

func (a *app) moduleApp(ws *workspace.Workspace, m workspace.Module) *app {
	return &app{root: ws.Abs(a.root, m), out: a.out, err: a.err}
}

// appForPath returns a sub-application rooted at the module containing path.
// It returns nil when the path is not inside a module of the current workspace.
func (a *app) appForPath(abs string) *app {
	ws, err := a.loadWorkspace()
	if err != nil || ws == nil {
		return nil
	}
	rel, relErr := filepath.Rel(a.root, abs)
	if relErr != nil {
		return nil
	}
	m, ok := ws.ModuleFor(filepath.ToSlash(rel))
	if !ok {
		return nil
	}
	return a.moduleApp(ws, *m)
}

func (a *app) absPath(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	cwd, _ := os.Getwd()
	return filepath.Clean(filepath.Join(cwd, p))
}

func (a *app) cmdWorkspace(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.err, "assay workspace: expected `init`\n")
		return ExitUsage
	}
	switch args[0] {
	case "init":
		return a.cmdWorkspaceInit(args[1:])
	default:
		fmt.Fprintf(a.err, "assay workspace: unknown subcommand %q\n", args[0])
		return ExitUsage
	}
}

func (a *app) cmdWorkspaceInit(args []string) int {
	fs := flag.NewFlagSet("workspace init", flag.ContinueOnError)
	fs.SetOutput(a.err)
	force := fs.Bool("force", false, "overwrite existing per-module files")
	hooks := fs.Bool("hooks", false, "install the pre-push hook at the workspace root")
	agentName := fs.String("agent", "", "install the agent skill: opencode|claude|cursor|agents")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	mods, err := workspace.Discover(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay workspace init: %v\n", err)
		return ExitFindings
	}
	ws := &workspace.Workspace{APIVersion: workspace.APIVersion, Kind: workspace.Kind, Modules: mods}
	if err := ws.Validate(a.root); err != nil {
		fmt.Fprintf(a.err, "assay workspace init: %v\n", err)
		return ExitFindings
	}

	var b strings.Builder
	b.WriteString("# assay workspace: every module is its own assay root\n")
	fmt.Fprintf(&b, "apiVersion: %s\nkind: %s\nmodules:\n", workspace.APIVersion, workspace.Kind)
	for _, m := range mods {
		fmt.Fprintf(&b, "  - id: %s\n    root: %s\n    language: %s\n", m.ID, m.Root, m.Language)
	}
	path := filepath.Join(a.root, workspace.File)
	if _, err := os.Stat(path); err == nil && !*force {
		fmt.Fprintf(a.err, "assay workspace init: %s exists (use --force)\n", workspace.File)
		return ExitFindings
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		fmt.Fprintf(a.err, "assay workspace init: %v\n", err)
		return ExitFindings
	}

	for _, m := range mods {
		root := ws.Abs(a.root, m)
		if err := scaffoldRepo(root, contract.DefaultContractsDir, []string{m.Language}, *force); err != nil {
			fmt.Fprintf(a.err, "assay workspace init: %s: %v\n", m.ID, err)
			return ExitFindings
		}
	}

	fmt.Fprintf(a.out, "workspace initialized in %s\n\n", a.root)
	for _, m := range mods {
		fmt.Fprintf(a.out, "  %-16s %-14s %s\n", m.ID, m.Language, m.Root)
	}
	fmt.Fprintf(a.out, "\n  created  %s\n", workspace.File)

	if *agentName != "" {
		if code := a.installAgentSkill(*agentName, *force); code != ExitOK {
			return code
		}
	}

	if *hooks {
		hookPath, err := a.installPrePush()
		if err != nil {
			fmt.Fprintf(a.err, "assay workspace init: %v\n", err)
			return ExitFindings
		}
		fmt.Fprintf(a.out, "  installed %s\n", relTo(a.root, hookPath))
	}
	fmt.Fprintln(a.out, "\nnext: assay test --base \"$(assay base)\"")
	return ExitOK
}

// moduleRun is one module's result inside a workspace command.
type moduleRun struct {
	ID       string          `json:"id"`
	Root     string          `json:"root"`
	Language string          `json:"language"`
	OK       bool            `json:"ok"`
	Output   json.RawMessage `json:"output,omitempty"`
	Text     string          `json:"text,omitempty"`
}

func (a *app) runModules(ws *workspace.Workspace, mods []workspace.Module, asJSON bool, fn func(*app) int) (bool, []moduleRun, int) {
	allOK := true
	code := ExitOK
	runs := make([]moduleRun, 0, len(mods))

	for _, m := range mods {
		sub := a.moduleApp(ws, m)
		run := moduleRun{ID: m.ID, Root: m.Root, Language: m.Language}

		if asJSON {
			var buf bytes.Buffer
			sub.out = &buf
			c := fn(sub)
			run.OK = c == ExitOK
			if json.Valid(buf.Bytes()) {
				run.Output = json.RawMessage(buf.Bytes())
			} else {
				run.Text = buf.String()
			}
			if !run.OK && code == ExitOK {
				code = c
			}
		} else {
			fmt.Fprintf(a.out, "\n── %s (%s)\n", m.ID, m.Language)
			c := fn(sub)
			run.OK = c == ExitOK
			if !run.OK && code == ExitOK {
				code = c
			}
		}

		allOK = allOK && run.OK
		runs = append(runs, run)
	}
	return allOK, runs, code
}

func (a *app) printModulesJSON(ok bool, runs []moduleRun) {
	data, err := json.MarshalIndent(struct {
		OK      bool        `json:"ok"`
		Modules []moduleRun `json:"modules"`
	}{OK: ok, Modules: runs}, "", "  ")
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return
	}
	fmt.Fprintln(a.out, string(data))
}

// touchedModules maps a changeset to modules. A non-documentation file outside
// every module (a root Makefile, CI, docker-compose) implicates all of them.
func (a *app) touchedModules(ws *workspace.Workspace, base string) ([]workspace.Module, bool, error) {
	changed, err := gitChangedFiles(a.root, base)
	if err != nil {
		return nil, false, err
	}

	touched := map[string]bool{}
	rootChange := false
	for _, abs := range changed {
		rel, relErr := filepath.Rel(a.root, abs)
		if relErr != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		if m, ok := ws.ModuleFor(rel); ok {
			touched[m.ID] = true
			continue
		}
		if impact.IsDocumentationOnly(rel) {
			continue
		}
		rootChange = true
	}

	if rootChange {
		return ws.Modules, true, nil
	}

	var mods []workspace.Module
	for _, m := range ws.Modules {
		if touched[m.ID] {
			mods = append(mods, m)
		}
	}
	return mods, false, nil
}

func (a *app) cmdTestWorkspace(ws *workspace.Workspace, base string, asJSON bool) int {
	mods, rootChange, err := a.touchedModules(ws, base)
	if err != nil {
		fmt.Fprintf(a.err, "assay test: %v\n", err)
		return ExitFindings
	}
	if len(mods) == 0 {
		if asJSON {
			a.printModulesJSON(true, nil)
		} else {
			fmt.Fprintf(a.out, "no changes against %s; nothing to run\n", base)
		}
		return ExitOK
	}

	perBase := base
	if rootChange {
		perBase = RootBase
		if !asJSON {
			fmt.Fprintln(a.out, "workspace-level change: every module runs its full suite")
		}
	}

	allOK, runs, code := a.runModules(ws, mods, asJSON, func(sub *app) int {
		args := []string{"--base", perBase}
		if asJSON {
			args = append(args, "--json")
		}
		return sub.cmdTest(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdSelectWorkspace(ws *workspace.Workspace, base string, asJSON, asMarkdown bool) int {
	mods, rootChange, err := a.touchedModules(ws, base)
	if err != nil {
		fmt.Fprintf(a.err, "assay select: %v\n", err)
		return ExitFindings
	}
	if len(mods) == 0 {
		if asJSON {
			a.printModulesJSON(true, nil)
		} else {
			fmt.Fprintf(a.out, "no changes against %s\n", base)
		}
		return ExitOK
	}
	perBase := base
	if rootChange {
		perBase = RootBase
	}

	allOK, runs, code := a.runModules(ws, mods, asJSON, func(sub *app) int {
		args := []string{"--base", perBase}
		if asJSON {
			args = append(args, "--json")
		}
		if asMarkdown {
			args = append(args, "--md")
		}
		return sub.cmdSelect(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdMutateWorkspace(ws *workspace.Workspace, base string, maxMutants int, timeout string, asJSON, asMarkdown bool) int {
	mods, rootChange, err := a.touchedModules(ws, base)
	if err != nil {
		fmt.Fprintf(a.err, "assay mutate: %v\n", err)
		return ExitFindings
	}
	if len(mods) == 0 {
		fmt.Fprintf(a.out, "no changes against %s; nothing to mutate\n", base)
		return ExitOK
	}
	perBase := base
	if rootChange {
		perBase = RootBase
	}

	allOK, runs, code := a.runModules(ws, mods, asJSON, func(sub *app) int {
		args := []string{"--base", perBase, "--max-mutants", fmt.Sprint(maxMutants), "--timeout", timeout}
		if asJSON {
			args = append(args, "--json")
		}
		if asMarkdown {
			args = append(args, "--md")
		}
		return sub.cmdMutate(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdGateWorkspace(ws *workspace.Workspace, asJSON bool) int {
	allOK, runs, code := a.runModules(ws, ws.Modules, asJSON, func(sub *app) int {
		args := []string{"--all"}
		if asJSON {
			args = append(args, "--json")
		}
		return sub.cmdGate(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdContractValidateWorkspace(ws *workspace.Workspace, args []string, asJSON bool) int {
	allOK, runs, code := a.runModules(ws, ws.Modules, asJSON, func(sub *app) int {
		return sub.cmdContractValidate(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdContractDiffWorkspace(ws *workspace.Workspace, args []string, asJSON bool) int {
	allOK, runs, code := a.runModules(ws, ws.Modules, asJSON, func(sub *app) int {
		return sub.cmdContractDiff(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdVerifyWorkspace(ws *workspace.Workspace, args []string, asJSON bool) int {
	allOK, runs, code := a.runModules(ws, ws.Modules, asJSON, func(sub *app) int {
		return sub.cmdVerify(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdGraphWorkspace(ws *workspace.Workspace, args []string, asJSON bool) int {
	allOK, runs, code := a.runModules(ws, ws.Modules, asJSON, func(sub *app) int {
		return sub.cmdGraph(args)
	})
	if asJSON {
		a.printModulesJSON(allOK, runs)
	}
	if !allOK {
		return code
	}
	return ExitOK
}

func (a *app) cmdContractsWorkspace(ws *workspace.Workspace, states string, pathsOnly, asJSON bool) int {
	want := map[contract.State]bool{}
	for _, s := range strings.Split(states, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			want[contract.State(s)] = true
		}
	}

	type entry struct {
		Module string         `json:"module"`
		ID     string         `json:"id"`
		State  contract.State `json:"state"`
		Path   string         `json:"path"`
	}
	var all []entry

	for _, m := range ws.Modules {
		sub := a.moduleApp(ws, m)
		paths, err := sub.contractPaths(nil, true)
		if err != nil {
			continue
		}
		for _, p := range paths {
			c, err := contract.Load(p)
			if err != nil {
				continue
			}
			if len(want) > 0 && !want[c.State] {
				continue
			}
			all = append(all, entry{Module: m.ID, ID: c.ID, State: c.State, Path: relTo(a.root, p)})
		}
	}

	switch {
	case asJSON:
		data, _ := json.MarshalIndent(all, "", "  ")
		fmt.Fprintln(a.out, string(data))
	case pathsOnly:
		for _, e := range all {
			fmt.Fprintln(a.out, e.Path)
		}
	default:
		for _, e := range all {
			fmt.Fprintf(a.out, "%-14s %-40s %-14s %s\n", e.Module, e.ID, e.State, e.Path)
		}
	}
	return ExitOK
}

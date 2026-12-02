package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/policy"
	"github.com/ronei-kunkel/assay/internal/workspace"
)

func (a *app) cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(a.err)
	contractsDir := fs.String("contracts", contract.DefaultContractsDir, "directory that accumulates contracts")
	force := fs.Bool("force", false, "overwrite existing files")
	hooks := fs.Bool("hooks", false, "install the pre-push hook")
	agentName := fs.String("agent", "", "install the agent skill: opencode|claude|cursor|agents")
	var langs stringList
	fs.Var(&langs, "lang", "language to enable (repeatable); auto-detected when omitted")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	detected := langs
	if len(detected) == 0 {
		detected = detectLanguages(a.root)
	}
	if len(detected) == 0 {
		// No module marker at this root: a monorepo should use the workspace.
		if mods, err := workspace.Discover(a.root); err == nil && len(mods) > 0 {
			fmt.Fprintf(a.err, "assay: no module at %s, but %d were found below it\nrun: assay workspace init\n", a.root, len(mods))
			return ExitFindings
		}
	}

	if err := scaffoldRepo(a.root, *contractsDir, detected, *force); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "assay initialized in %s\n\n", a.root)
	fmt.Fprintf(a.out, "  created  %s\n", config.File)
	fmt.Fprintf(a.out, "  created  %s\n", contract.SchemaRelPath)
	fmt.Fprintf(a.out, "  created  %s\n", policy.File)
	fmt.Fprintf(a.out, "  ready    %s/\n", filepath.ToSlash(*contractsDir))
	if len(detected) > 0 {
		fmt.Fprintf(a.out, "\nlanguages: %s\n", strings.Join(detected, ", "))
	} else {
		fmt.Fprintf(a.out, "\nlanguages: none detected (set binding.scanners in %s)\n", config.File)
	}
	if *agentName != "" {
		if code := a.installAgentSkill(*agentName, *force); code != ExitOK {
			return code
		}
	}

	if *hooks {
		hookPath, err := a.installPrePush()
		if err != nil {
			fmt.Fprintf(a.err, "assay: %v\n", err)
			return ExitFindings
		}
		fmt.Fprintf(a.out, "\n  installed %s\n", relTo(a.root, hookPath))
	}

	fmt.Fprintf(a.out, "\nnext: assay contract new --id chg-0001-first-change --title \"...\"\n")
	return ExitOK
}

func detectLanguages(root string) []string {
	var out []string
	add := func(l string) {
		for _, v := range out {
			if v == l {
				return
			}
		}
		out = append(out, l)
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	}
	if exists("go.mod") {
		add("go")
	}
	if exists("package.json") {
		add("typescript")
	}
	if exists("pyproject.toml") || exists("requirements.txt") || exists("setup.py") {
		add("python")
	}
	if exists("Cargo.toml") {
		add("rust")
	}
	return out
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// scaffoldRepo writes the per-repository assay state.
func scaffoldRepo(root, contractsDir string, languages []string, force bool) error {
	cfgPath := filepath.Join(root, config.File)
	if _, err := os.Stat(cfgPath); err == nil && !force {
		return fmt.Errorf("%s already exists (use --force to overwrite)", config.File)
	}

	cfg := config.Default()
	cfg.Contracts = filepath.ToSlash(contractsDir)
	cfg.Languages = languages
	if err := config.Save(root, cfg); err != nil {
		return err
	}
	if err := contract.WriteSchema(filepath.Join(root, contract.SchemaRelPath)); err != nil {
		return err
	}
	if err := policy.Save(root, policy.DefaultFor(languages)); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(root, contractsDir), 0o755)
}

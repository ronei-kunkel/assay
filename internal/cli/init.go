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
)

func (a *app) cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(a.err)
	contractsDir := fs.String("contracts", contract.DefaultContractsDir, "directory that accumulates contracts")
	force := fs.Bool("force", false, "overwrite existing files")
	hooks := fs.Bool("hooks", false, "install the pre-push hook")
	var langs stringList
	fs.Var(&langs, "lang", "language to enable (repeatable); auto-detected when omitted")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	cfgPath := filepath.Join(a.root, config.File)
	if _, err := os.Stat(cfgPath); err == nil && !*force {
		fmt.Fprintf(a.err, "assay: %s already exists (use --force to overwrite)\n", config.File)
		return ExitFindings
	}

	detected := langs
	if len(detected) == 0 {
		detected = detectLanguages(a.root)
	}
	cfg := config.Default()
	cfg.Contracts = filepath.ToSlash(*contractsDir)
	cfg.Languages = detected

	type creation struct {
		label string
		path  string
	}
	var created []creation

	if err := config.Save(a.root, cfg); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	created = append(created, creation{config.File, cfgPath})

	schemaPath := filepath.Join(a.root, contract.SchemaRelPath)
	if err := contract.WriteSchema(schemaPath); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	created = append(created, creation{contract.SchemaRelPath, schemaPath})

	policyPath := filepath.Join(a.root, policy.File)
	if err := policy.Save(a.root, policy.DefaultFor(detected)); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	created = append(created, creation{policy.File, policyPath})

	dir := filepath.Join(a.root, *contractsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "assay initialized in %s\n\n", a.root)
	for _, c := range created {
		fmt.Fprintf(a.out, "  created  %s\n", c.label)
	}
	fmt.Fprintf(a.out, "  ready    %s/\n", filepath.ToSlash(*contractsDir))
	if len(detected) > 0 {
		fmt.Fprintf(a.out, "\nlanguages: %s\n", strings.Join(detected, ", "))
	} else {
		fmt.Fprintf(a.out, "\nlanguages: none detected (set binding.scanners in %s)\n", config.File)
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

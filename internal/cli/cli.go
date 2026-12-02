// Package cli implements the assay command line.
package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/lang"
	"github.com/ronei-kunkel/assay/internal/version"
	"github.com/ronei-kunkel/assay/internal/workspace"
)

// Exit codes.
const (
	ExitOK       = 0
	ExitFindings = 1
	ExitUsage    = 2
)

// app carries the resolved repository root and output streams.
type app struct {
	root string
	out  io.Writer
	err  io.Writer

	scanned             *scanResult
	registryObligations map[string]bool
	langAdapter         lang.Adapter
}

// adapter returns the language adapter for this repository.
func (a *app) adapter() lang.Adapter {
	if a.langAdapter == nil {
		cfg, _ := config.Load(a.root)
		a.langAdapter = lang.For(a.root, cfg)
	}
	return a.langAdapter
}

// adapterFor returns the adapter for an explicit root (used by --dir).
func adapterFor(root string) lang.Adapter {
	cfg, _ := config.Load(root)
	return lang.For(root, cfg)
}

// Run dispatches a command line and returns the process exit code.
func Run(args []string, out, errOut io.Writer) int {
	root, err := findRoot(".")
	if err != nil {
		fmt.Fprintf(errOut, "assay: %v\n", err)
		return ExitUsage
	}
	a := &app{root: root, out: out, err: errOut}

	if len(args) == 0 {
		a.usage(errOut)
		return ExitUsage
	}

	switch args[0] {
	case "version", "-v", "--version":
		fmt.Fprintf(a.out, "assay %s\n", version.String())
		return ExitOK
	case "help", "-h", "--help":
		a.usage(a.out)
		return ExitOK
	case "init":
		return a.cmdInit(args[1:])
	case "schema":
		return a.cmdSchema(args[1:])
	case "contract":
		return a.cmdContract(args[1:])
	case "select":
		return a.cmdSelect(args[1:])
	case "mutate":
		return a.cmdMutate(args[1:])
	case "verify":
		return a.cmdVerify(args[1:])
	case "gate":
		return a.cmdGate(args[1:])
	case "evidence":
		return a.cmdEvidence(args[1:])
	case "graph":
		return a.cmdGraph(args[1:])
	case "next":
		return a.cmdNext(args[1:])
	case "base":
		return a.cmdBase(args[1:])
	case "test":
		return a.cmdTest(args[1:])
	case "contracts":
		return a.cmdContracts(args[1:])
	case "instructions":
		return a.cmdInstructions(args[1:])
	case "workspace":
		return a.cmdWorkspace(args[1:])
	case "mcp":
		return a.cmdMCP(args[1:])
	case "skill":
		return a.cmdSkill(args[1:])
	default:
		fmt.Fprintf(a.err, "assay: unknown command %q\n\n", args[0])
		a.usage(a.err)
		return ExitUsage
	}
}

// parseArgs parses flags that may be interleaved with positional arguments.
//
// The standard flag package stops at the first positional token, so
// `assay contract validate changes/x.yaml --strict` would silently treat
// --strict as a path. Reordering keeps both spellings working.
func parseArgs(fs *flag.FlagSet, args []string) error {
	return fs.Parse(permuteForParse(fs, args))
}

func permuteForParse(fs *flag.FlagSet, args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			positional = append(positional, arg)
			continue
		}

		name := strings.TrimLeft(arg, "-")
		if strings.Contains(name, "=") {
			flags = append(flags, arg)
			continue
		}

		f := fs.Lookup(name)
		if f == nil || isBoolFlag(f) {
			flags = append(flags, arg)
			continue
		}

		flags = append(flags, arg)
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positional...)
}

func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func (a *app) usage(w io.Writer) {
	fmt.Fprint(w, `assay — review the declaration, not the implementation.

assay turns a changeset into a declarative artifact (a change contract) that
carries its own evidence: intent, invariants, and the obligations that prove
them. Reviewers read the contract delta. The machine proves the rest.

usage:
  assay init [--contracts changes] [--lang go] [--force] [--hooks]
  assay contract new --id <id> --title <title> [--tier low|medium|high] [--problem text]
  assay contracts [--state approved,implementing] [--paths] [--json]
  assay contract validate [paths...] [--all] [--json] [--strict] [--no-bindings]
  assay contract diff --base <git-ref|file> [paths...] [--all] [--json] [--check]

cooperative approval:
  assay contract decisions [path] [--json]          the queue a human must answer
  assay contract raise --id D1 --question "..." [--option a --option b]
  assay contract decide --id D1 --choose "a" --by <human>
  assay contract ai-attest --actor <harness/model@rev> [--attestation text]
  assay contract approve --actor <human> --all-must
  assay contract state --to <state> [--reason text]
  assay contract waive --at file:line --reason "..." --by <human>

evidence:
  assay select [--base <ref>] [--json|--md|--run-regex] [--dir <module>]
      fail-closed test selection: anything the graph cannot account for widens
      the selection to the whole module suite

  assay mutate [--base <ref>] [--max-mutants N] [--timeout 60s]
               [--fail-under 0.9] [--json|--md]
      inject faults on the changed lines and measure whether the selected tests
      notice; mutants are applied with go test -overlay, never to the worktree

  assay verify [path] [--base <ref>] [--json]
      run the tier policy and write a hash-bound evidence bundle

  assay gate [--all] [--json]
      judge approved contracts against their evidence; drafts are pending

  assay evidence verify <bundle> [--contract <path>] [--current]
      recompute a bundle's digest and its binding to the contract and tree

  assay graph refresh [--dir <module>]
      record runtime edges (which tests executed which packages) for selection


  assay schema [--out <path>]
  assay version
`)
}

func (a *app) cmdContract(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.err, "assay contract: expected a subcommand: new, validate, diff\n")
		return ExitUsage
	}
	switch args[0] {
	case "new":
		return a.cmdContractNew(args[1:])
	case "validate":
		return a.cmdContractValidate(args[1:])
	case "diff":
		return a.cmdContractDiff(args[1:])
	case "decisions":
		return a.cmdContractDecisions(args[1:])
	case "raise":
		return a.cmdContractRaise(args[1:])
	case "decide":
		return a.cmdContractDecide(args[1:])
	case "ai-attest":
		return a.cmdContractAttest(args[1:])
	case "approve":
		return a.cmdContractApprove(args[1:])
	case "state":
		return a.cmdContractState(args[1:])
	case "waive":
		return a.cmdContractWaive(args[1:])
	default:
		fmt.Fprintf(a.err, "assay contract: unknown subcommand %q\n", args[0])
		return ExitUsage
	}
}

// findRoot walks up from start looking for a repository marker.
func findRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		for _, marker := range []string{".assay", workspace.File, "go.mod", ".git"} {
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return filepath.Abs(start)
		}
		dir = parent
	}
}

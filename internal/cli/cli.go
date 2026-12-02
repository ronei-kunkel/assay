// Package cli implements the assay command line.
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ronei-kunkel/assay/internal/version"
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
	default:
		fmt.Fprintf(a.err, "assay: unknown command %q\n\n", args[0])
		a.usage(a.err)
		return ExitUsage
	}
}

func (a *app) usage(w io.Writer) {
	fmt.Fprint(w, `assay — review the declaration, not the implementation.

assay turns a changeset into a declarative artifact (a change contract) that
carries its own evidence: intent, invariants, and the obligations that prove
them. Reviewers read the contract delta. The machine proves the rest.

usage:
  assay init [--contracts changes] [--lang go] [--force]
  assay contract new --id <id> --title <title> [--tier low|medium|high] [--problem text]
  assay contract validate [paths...] [--all] [--json] [--strict] [--no-bindings]
  assay contract diff --base <git-ref|file> [paths...] [--all] [--json] [--check]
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
		for _, marker := range []string{".assay", "go.mod", ".git"} {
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

package cli

import (
	"flag"
	"fmt"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
)

func (a *app) cmdEvidence(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.err, "assay evidence: expected `verify <bundle>`\n")
		return ExitUsage
	}
	switch args[0] {
	case "verify":
		return a.cmdEvidenceVerify(args[1:])
	default:
		fmt.Fprintf(a.err, "assay evidence: unknown subcommand %q\n", args[0])
		return ExitUsage
	}
}

func (a *app) cmdEvidenceVerify(args []string) int {
	fs := flag.NewFlagSet("evidence verify", flag.ContinueOnError)
	fs.SetOutput(a.err)
	contractPath := fs.String("contract", "", "also bind the bundle to this contract file")
	current := fs.Bool("current", false, "fail when the evidence does not match the current working tree")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		fmt.Fprint(a.err, "assay evidence verify: expected exactly one bundle path\n")
		return ExitUsage
	}
	bundlePath := fs.Arg(0)

	b, err := evidence.Load(bundlePath)
	if err != nil {
		fmt.Fprintf(a.err, "assay evidence verify: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "%s\n", bundlePath)
	fmt.Fprintf(a.out, "  contract  %s\n", b.Contract.ID)
	fmt.Fprintf(a.out, "  created   %s\n", b.CreatedAt)
	fmt.Fprintf(a.out, "  tree      %s (dirty: %v)\n", b.Fingerprint.Tree, b.Fingerprint.Dirty)

	if err := b.Verify(); err != nil {
		fmt.Fprintf(a.out, "  digest    TAMPERED: %v\n", err)
		return ExitFindings
	}
	fmt.Fprintf(a.out, "  digest    %s ok\n", b.Digest)

	if *contractPath != "" {
		c, err := contract.Load(*contractPath)
		if err != nil {
			fmt.Fprintf(a.err, "assay evidence verify: %v\n", err)
			return ExitFindings
		}
		if c.ID != b.Contract.ID {
			fmt.Fprintf(a.out, "  binding   FAILED: bundle is for %q, contract is %q\n", b.Contract.ID, c.ID)
			return ExitFindings
		}
		if got := contract.SemanticDigest(c); got != b.Contract.SemanticDigest {
			fmt.Fprintf(a.out, "  binding   FAILED: semantic content changed (bundle %s, contract %s)\n",
				shortDigest(b.Contract.SemanticDigest), shortDigest(got))
			return ExitFindings
		}
		fmt.Fprintln(a.out, "  binding   contract ok")
	}

	fp, err := evidence.ComputeFingerprint(a.root, b.Contract.Path)
	if err != nil {
		fmt.Fprintf(a.err, "assay evidence verify: %v\n", err)
		return ExitFindings
	}
	if !b.Fingerprint.Equal(fp) {
		fmt.Fprintln(a.out, "  current   STALE: the working tree changed since this evidence was produced")
		if *current {
			return ExitFindings
		}
	} else {
		fmt.Fprintln(a.out, "  current   matches the working tree")
	}

	fmt.Fprintln(a.out, "\nok")
	return ExitOK
}

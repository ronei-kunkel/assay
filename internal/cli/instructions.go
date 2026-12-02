package cli

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
)

//go:embed instructions.md
var instructionsMD string

// Instructions returns the harness pack embedded in the binary.
func Instructions() string { return instructionsMD }

func (a *app) cmdInstructions(args []string) int {
	fs := flag.NewFlagSet("instructions", flag.ContinueOnError)
	fs.SetOutput(a.err)
	out := fs.String("out", "", "write the pack to a file instead of stdout")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	if *out == "" {
		fmt.Fprint(a.out, instructionsMD)
		return ExitOK
	}
	if err := os.WriteFile(*out, []byte(instructionsMD), 0o644); err != nil {
		fmt.Fprintf(a.err, "assay instructions: %v\n", err)
		return ExitFindings
	}
	fmt.Fprintf(a.out, "wrote %s\n", *out)
	return ExitOK
}

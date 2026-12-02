package cli

import (
	"flag"
	"fmt"
	"path/filepath"

	"github.com/ronei-kunkel/assay/internal/contract"
)

func (a *app) cmdSchema(args []string) int {
	fs := flag.NewFlagSet("schema", flag.ContinueOnError)
	fs.SetOutput(a.err)
	out := fs.String("out", "", "write the schema to this path instead of stdout")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if *out == "" {
		_, _ = a.out.Write(contract.SchemaJSON())
		return ExitOK
	}
	if err := contract.WriteSchema(*out); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	abs, _ := filepath.Abs(*out)
	fmt.Fprintf(a.out, "wrote %s\n", abs)
	return ExitOK
}

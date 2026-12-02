// Command assay turns a changeset into a declarative artifact that carries its
// own evidence.
package main

import (
	"os"

	"github.com/ronei-kunkel/assay/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

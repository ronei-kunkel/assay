package cli

import (
	"flag"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/yamlstore"
)

var waiverLocationRE = regexp.MustCompile(`^[^:\s]+:\d+$`)

func (a *app) cmdContractWaive(args []string) int {
	fs := flag.NewFlagSet("contract waive", flag.ContinueOnError)
	fs.SetOutput(a.err)
	at := fs.String("at", "", "path/to/file.go:42 where the mutant survived")
	reason := fs.String("reason", "", "why accepting this surviving mutant is safe")
	by := fs.String("by", "", "who accepts it (required)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract waive: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractWaive(args)
	}
	if !waiverLocationRE.MatchString(*at) {
		fmt.Fprint(a.err, "assay contract waive: --at must look like path/to/file.go:42\n")
		return ExitUsage
	}
	if strings.TrimSpace(*reason) == "" || strings.TrimSpace(*by) == "" {
		fmt.Fprint(a.err, "assay contract waive: --reason and --by are required\n")
		return ExitUsage
	}

	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay: contract is %s; accepting evidence is a semantic change.\nReopen first:\n  assay contract state --to in_review\n", c.State)
		return ExitFindings
	}

	next := 1
	for _, w := range c.Waivers {
		if n, err := strconv.Atoi(strings.TrimPrefix(w.ID, "W")); err == nil && n >= next {
			next = n + 1
		}
	}
	for _, w := range c.Waivers {
		if w.Location == *at {
			fmt.Fprintf(a.err, "assay: waiver %s already covers %s\n", w.ID, *at)
			return ExitFindings
		}
	}

	w := contract.Waiver{
		ID:       fmt.Sprintf("W%d", next),
		Location: *at,
		Reason:   *reason,
		By:       *by,
		At:       now().Format(timeLayout),
	}
	c.Waivers = append(c.Waivers, w)

	if rep := a.validateStruct(c, path); !rep.OK(false) {
		a.printReport(rep)
		fmt.Fprintln(a.err, "\nassay: waiver rejected; nothing was written")
		return ExitFindings
	}

	doc, err := yamlstore.Load(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := doc.AppendToSequence("waivers", w); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := doc.Save(); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "waived %s in %s by %s\n", w.Location, relTo(a.root, path), w.By)
	fmt.Fprintf(a.out, "  reason  %s\n", w.Reason)
	fmt.Fprintln(a.out, "\nThis is semantic content: any existing approval is now invalid.")
	return ExitOK
}

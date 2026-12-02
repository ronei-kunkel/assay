package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"strings"

	"github.com/ronei-kunkel/assay/internal/contract"
)

func (a *app) cmdContracts(args []string) int {
	fs := flag.NewFlagSet("contracts", flag.ContinueOnError)
	fs.SetOutput(a.err)
	states := fs.String("state", "", "comma-separated state filter")
	pathsOnly := fs.Bool("paths", false, "print only paths, one per line")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
		return a.cmdContractsWorkspace(ws, *states, *pathsOnly, *asJSON)
	}

	paths, err := a.contractPaths(nil, true)
	if err != nil {
		fmt.Fprintf(a.err, "assay contracts: %v\n", err)
		return ExitFindings
	}

	want := map[contract.State]bool{}
	for _, s := range strings.Split(*states, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		want[contract.State(s)] = true
	}

	type entry struct {
		ID    string         `json:"id"`
		State contract.State `json:"state"`
		Path  string         `json:"path"`
	}
	var out []entry
	for _, p := range paths {
		c, err := contract.Load(p)
		if err != nil {
			continue
		}
		if len(want) > 0 && !want[c.State] {
			continue
		}
		out = append(out, entry{ID: c.ID, State: c.State, Path: relTo(a.root, p)})
	}

	switch {
	case *asJSON:
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(a.out, string(data))
	case *pathsOnly:
		for _, e := range out {
			fmt.Fprintln(a.out, e.Path)
		}
	default:
		for _, e := range out {
			fmt.Fprintf(a.out, "%-46s %-14s %s\n", e.ID, e.State, e.Path)
		}
	}
	return ExitOK
}

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
)

func (a *app) cmdGraph(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.err, "assay graph: expected `refresh`\n")
		return ExitUsage
	}
	if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
		return a.cmdGraphWorkspace(ws, args, false)
	}

	switch args[0] {
	case "refresh":
		return a.cmdGraphRefresh(args[1:])
	default:
		fmt.Fprintf(a.err, "assay graph: unknown subcommand %q\n", args[0])
		return ExitUsage
	}
}

func (a *app) cmdGraphRefresh(args []string) int {
	fs := flag.NewFlagSet("graph refresh", flag.ContinueOnError)
	fs.SetOutput(a.err)
	dir := fs.String("dir", "", "module directory (default: repository root)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	root := a.root
	if *dir != "" {
		p := *dir
		if !filepath.IsAbs(p) {
			cwd, _ := os.Getwd()
			p = filepath.Join(cwd, p)
		}
		root = filepath.Clean(p)
	}

	graph, err := impact.LoadGraph(root)
	if err != nil {
		fmt.Fprintf(a.err, "assay graph refresh: %v\n", err)
		return ExitFindings
	}

	var testPackages []string
	for name, pkg := range graph.Packages {
		if pkg.HasTests() {
			testPackages = append(testPackages, name)
		}
	}
	sort.Strings(testPackages)
	if len(testPackages) == 0 {
		fmt.Fprintln(a.out, "no test package in the module")
		return ExitOK
	}

	tmp, err := os.MkdirTemp("", "assay-graph-*")
	if err != nil {
		fmt.Fprintf(a.err, "assay graph refresh: %v\n", err)
		return ExitFindings
	}
	defer os.RemoveAll(tmp)

	type edge struct{ exercised, test string }
	found := map[edge]bool{}
	for i, pkg := range testPackages {
		profile := filepath.Join(tmp, fmt.Sprintf("c%03d.out", i))
		out, ok := runPackageCoverage(root, pkg, profile)
		if !ok {
			fmt.Fprintf(a.err, "assay graph refresh: %s failed; a runtime graph over a red suite is not trustworthy\n%s\n", pkg, truncateOutput(out, 800))
			return ExitFindings
		}
		data, err := os.ReadFile(profile)
		if err != nil {
			continue
		}
		for file := range evidence.ParseCoverage(data) {
			exercised := file
			if idx := strings.LastIndex(file, "/"); idx > 0 {
				exercised = file[:idx]
			}
			if exercised == pkg {
				continue
			}
			found[edge{exercised, pkg}] = true
		}
	}

	edges := map[string]map[string]bool{}
	for e := range found {
		if edges[e.exercised] == nil {
			edges[e.exercised] = map[string]bool{}
		}
		edges[e.exercised][e.test] = true
	}

	record := &impact.DynamicGraph{Edges: map[string][]string{}}
	newEdges := 0
	for exercised, tests := range edges {
		list := make([]string, 0, len(tests))
		for t := range tests {
			list = append(list, t)
			if !graph.HasStaticEdge(exercised, t) {
				newEdges++
			}
		}
		sort.Strings(list)
		record.Edges[exercised] = list
	}

	fp, err := evidence.ComputeFingerprint(root)
	if err != nil {
		fmt.Fprintf(a.err, "assay graph refresh: %v\n", err)
		return ExitFindings
	}
	record.Tree, record.Dirty, record.Changes = fp.Tree, fp.Dirty, fp.Changes
	record.GeneratedAt = now().Format(timeLayout)

	path := dynamicGraphPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Fprintf(a.err, "assay graph refresh: %v\n", err)
		return ExitFindings
	}
	if err := impact.SaveDynamic(path, record); err != nil {
		fmt.Fprintf(a.err, "assay graph refresh: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "graph refresh · %d test package(s)\n\n", len(testPackages))
	fmt.Fprintf(a.out, "  dynamic edges  %d\n", len(found))
	fmt.Fprintf(a.out, "  new            %d (not reachable through a static import)\n", newEdges)
	fmt.Fprintf(a.out, "  fingerprint    %s\n", fp.Tree)
	fmt.Fprintf(a.out, "  written        %s\n", relTo(a.root, path))
	return ExitOK
}

func dynamicGraphPath(root string) string {
	return filepath.Join(root, ".assay", "dynamic-graph.json")
}

// loadImpactGraph loads the static graph and, when the recorded runtime graph
// still matches the tree, merges its edges. A stale runtime graph is ignored
// loudly: silence would look like it was applied.
func (a *app) loadImpactGraph(root string) (*impact.Graph, error) {
	g, err := adapterFor(root).Graph(root)
	if err != nil {
		return nil, err
	}
	dg, err := impact.LoadDynamic(dynamicGraphPath(root))
	if err != nil {
		return g, nil
	}
	fp, err := evidence.ComputeFingerprint(root)
	if err != nil {
		return g, nil
	}
	if !dg.Current(fp.Tree, fp.Dirty, fp.Changes) {
		fmt.Fprintln(a.err, "assay: dynamic graph is stale; run `assay graph refresh`")
		return g, nil
	}
	g.SetDynamic(dg.Edges)
	return g, nil
}

func runPackageCoverage(root, pkg, profile string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-coverpkg=./...", "-coverprofile="+profile, pkg)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

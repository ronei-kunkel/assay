package impact

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// Selection is one test package that must run, with the reason it must.
type Selection struct {
	Package string   `json:"package"`
	Dir     string   `json:"dir"`
	Reason  string   `json:"reason"`
	Path    []string `json:"path,omitempty"`
	Tests   []string `json:"tests,omitempty"`
	// Via is "changed", "static" or "dynamic": what justified this selection.
	Via string `json:"via,omitempty"`
}

// Report is the auditable result of an impact analysis.
type Report struct {
	Base            string      `json:"base,omitempty"`
	Module          string      `json:"module"`
	RootDir         string      `json:"root"`
	ChangedFiles    []string    `json:"changed_files"`
	ChangedPackages []string    `json:"changed_packages"`
	Widened         bool        `json:"widened"`
	WidenReasons    []string    `json:"widen_reasons,omitempty"`
	Selected        []Selection `json:"selected"`
	Skipped         []Selection `json:"skipped,omitempty"`
	Untested        []string    `json:"untested_packages,omitempty"`
}

// ignoredPath lists changes that provably cannot affect a Go test binary.
// Everything not covered here is attributed to a package or widens the scope.
func ignoredPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, ".git/") {
		return true
	}
	for _, prefix := range []string{"changes/", ".assay/", "docs/", ".github/"} {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".md", ".txt", ".png", ".jpg", ".jpeg", ".gif", ".svg":
		return true
	}
	return false
}

// Select computes which test packages a set of changed files can affect.
//
// changed must be absolute paths. The result is fail-closed: any file the graph
// cannot attribute widens the selection to every test package in the module.
func Select(g *Graph, changed []string) *Report {
	rep := &Report{
		Module:          g.ModulePath,
		RootDir:         g.RootDir,
		ChangedFiles:    []string{},
		ChangedPackages: []string{},
		Selected:        []Selection{},
	}

	seenFiles := map[string]bool{}
	for _, f := range changed {
		abs := filepath.Clean(f)
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(g.RootDir, abs)
		}
		if seenFiles[abs] {
			continue
		}
		seenFiles[abs] = true
		rep.ChangedFiles = append(rep.ChangedFiles, abs)
	}
	sort.Strings(rep.ChangedFiles)

	changedSet := map[string]bool{}
	for _, abs := range rep.ChangedFiles {
		rel, err := filepath.Rel(g.RootDir, abs)
		if err != nil {
			rel = abs
		}
		rel = filepath.ToSlash(rel)

		if ignoredPath(rel) {
			continue
		}
		if rel == "go.mod" || rel == "go.sum" || rel == "go.work" {
			rep.widen(fmt.Sprintf("%s changed; every package may be affected", rel))
			continue
		}
		p := g.PackageForFile(abs)
		if p == nil {
			rep.widen(fmt.Sprintf("%s is not inside a known package", rel))
			continue
		}
		// A deleted file whose package directory no longer exists would be
		// attributed to an ancestor package, which is the wrong blast radius.
		if _, err := osStat(abs); err != nil && p.Dir != filepath.Dir(abs) {
			rep.widen(fmt.Sprintf("%s was deleted and its package no longer exists", rel))
			continue
		}
		changedSet[p.ImportPath] = true
	}
	rep.ChangedPackages = sortedKeys(changedSet)

	if rep.Widened {
		for _, name := range sortedPackageKeys(g.Packages) {
			p := g.Packages[name]
			if !p.HasTests() {
				continue
			}
			rep.Selected = append(rep.Selected, Selection{
				Package: p.ImportPath,
				Dir:     p.Dir,
				Reason:  "widened: " + rep.WidenReasons[0],
				Tests:   collectTests(p),
			})
		}
	} else {
		dist, pred := reachableFrom(g, changedSet)
		for _, name := range sortedPackageKeys(g.Packages) {
			p := g.Packages[name]
			if !p.HasTests() {
				continue
			}
			d, ok := dist[name]
			if !ok {
				rep.Skipped = append(rep.Skipped, Selection{
					Package: p.ImportPath,
					Dir:     p.Dir,
					Tests:   collectTests(p),
				})
				continue
			}
			sel := Selection{
				Package: p.ImportPath,
				Dir:     p.Dir,
				Tests:   collectTests(p),
			}
			if d == 0 {
				sel.Reason = "changed"
				sel.Via = "changed"
			} else {
				sel.Path = witnessPath(name, changedSet, pred)
				sel.Reason = strings.Join(sel.Path, " → ")
				sel.Via = g.EdgeKind(pred[name], name)
			}
			rep.Selected = append(rep.Selected, sel)
		}
	}

	for _, name := range rep.ChangedPackages {
		if p := g.Packages[name]; p != nil && !p.HasTests() {
			rep.Untested = append(rep.Untested, name)
		}
	}
	return rep
}

func (r *Report) widen(reason string) {
	r.Widened = true
	for _, existing := range r.WidenReasons {
		if existing == reason {
			return
		}
	}
	r.WidenReasons = append(r.WidenReasons, reason)
}

// reachableFrom runs a multi-source BFS over reverse edges: from a changed
// package to the packages that import it, transitively.
func reachableFrom(g *Graph, sources map[string]bool) (map[string]int, map[string]string) {
	dist := make(map[string]int, len(sources))
	pred := make(map[string]string, len(sources))

	routine := sortedKeys(sources)
	for _, s := range routine {
		dist[s] = 0
	}

	for i := 0; i < len(routine); i++ {
		cur := routine[i]
		for _, importer := range g.Importers(cur) {
			if _, ok := dist[importer]; ok {
				continue
			}
			dist[importer] = dist[cur] + 1
			pred[importer] = cur
			routine = append(routine, importer)
		}
	}
	return dist, pred
}

// witnessPath reconstructs changed → importer → … → target.
func witnessPath(target string, sources map[string]bool, pred map[string]string) []string {
	var reversed []string
	cur := target
	for {
		reversed = append(reversed, cur)
		if sources[cur] {
			break
		}
		next, ok := pred[cur]
		if !ok {
			break
		}
		cur = next
	}
	out := make([]string, len(reversed))
	for i, v := range reversed {
		out[len(reversed)-1-i] = v
	}
	return out
}

// collectTests lists the top-level test functions a package would run.
func collectTests(p *Package) []string {
	var out []string
	for _, file := range p.TestFiles {
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, filepath.Join(p.Dir, file), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			name := fn.Name.Name
			if !strings.HasPrefix(name, "Test") || len(name) == 4 {
				continue
			}
			if r := rune(name[4]); unicode.IsLower(r) {
				continue
			}
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedPackageKeys(m map[string]*Package) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

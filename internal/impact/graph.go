// Package impact computes which test packages a changeset can affect.
//
// The model is deliberately conservative. Every selection either names the
// chain of dependencies that justifies it, or widens to the whole module
// because something could not be accounted for. There is no silent narrowing.
package impact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Package is one loadable Go package in the main module.
type Package struct {
	ImportPath string
	Dir        string
	Name       string
	GoFiles    []string
	TestFiles  []string
	Imports    []string

	// Files lists the source files of the node, repository-relative. It is used
	// by file-level graphs (TypeScript), where a directory holds many modules.
	Files []string

	// TestNames, when set, is used instead of parsing the test files. File-level
	// adapters already have the file in memory and know their own syntax.
	TestNames []string
}

// HasTests reports whether the package contributes a test binary.
func (p *Package) HasTests() bool { return len(p.TestFiles) > 0 }

// Graph is the package graph of one main module plus its reverse edges.
type Graph struct {
	RootDir    string
	ModulePath string
	Packages   map[string]*Package

	byDir   map[string]*Package
	byFile  map[string]*Package
	reverse map[string][]string

	// dynamic holds edges discovered at runtime: a package that a test package
	// exercised without importing (reflection, init, plugin wiring).
	dynamic map[string][]string
}

// NewGraph builds a graph from explicit packages. Used by adapters and tests.
func NewGraph(rootDir, modulePath string, packages []*Package) *Graph {
	g := &Graph{
		RootDir:    filepath.Clean(rootDir),
		ModulePath: modulePath,
		Packages:   make(map[string]*Package, len(packages)),
	}
	for _, p := range packages {
		p.Dir = filepath.Clean(p.Dir)
		g.Packages[p.ImportPath] = p
	}
	g.index()
	return g
}

func (g *Graph) index() {
	g.byDir = make(map[string]*Package, len(g.Packages))
	g.byFile = make(map[string]*Package)
	for _, p := range g.Packages {
		// First write wins; build-tag variants sharing a directory are rare and
		// any of them is an acceptable attribution target.
		if _, ok := g.byDir[p.Dir]; !ok {
			g.byDir[p.Dir] = p
		}
		for _, f := range p.Files {
			abs := filepath.Join(g.RootDir, filepath.FromSlash(f))
			g.byFile[abs] = p
		}
	}

	g.reverse = make(map[string][]string, len(g.Packages))
	for _, p := range g.Packages {
		for _, imp := range p.Imports {
			if imp == p.ImportPath {
				continue
			}
			if _, ok := g.Packages[imp]; !ok {
				continue // standard library or another module
			}
			g.reverse[imp] = append(g.reverse[imp], p.ImportPath)
		}
	}
	for k, v := range g.reverse {
		g.reverse[k] = sortedUnique(v)
	}
}

// SetDynamic records runtime edges: exercised package -> test packages that
// executed it.
func (g *Graph) SetDynamic(edges map[string][]string) {
	g.dynamic = make(map[string][]string, len(edges))
	for exercised, testPackages := range edges {
		g.dynamic[exercised] = sortedUnique(testPackages)
	}
}

// Importers returns every package that can reach importPath: static importers
// plus packages whose tests exercised it at runtime.
func (g *Graph) Importers(importPath string) []string {
	merged := append([]string(nil), g.reverse[importPath]...)
	merged = append(merged, g.dynamic[importPath]...)
	return sortedUnique(merged)
}

// HasStaticEdge reports whether `to` imports `from` (or its tests do).
func (g *Graph) HasStaticEdge(from, to string) bool {
	for _, s := range g.reverse[from] {
		if s == to {
			return true
		}
	}
	return false
}

// EdgeKind reports whether the edge from -> to is justified by a static import
// or only by observed execution.
func (g *Graph) EdgeKind(from, to string) string {
	for _, d := range g.dynamic[from] {
		if d != to {
			continue
		}
		for _, s := range g.reverse[from] {
			if s == to {
				return "static"
			}
		}
		return "dynamic"
	}
	return "static"
}

// PackageForFile returns the package a file belongs to. Files inside a
// subdirectory such as testdata are attributed to the nearest ancestor package,
// because they are consumed by that package's tests.
func (g *Graph) PackageForFile(abs string) *Package {
	abs = filepath.Clean(abs)
	if p, ok := g.byFile[abs]; ok {
		return p
	}
	dir := filepath.Dir(abs)
	for {
		if p, ok := g.byDir[dir]; ok {
			return p
		}
		if dir == g.RootDir || !isWithin(g.RootDir, dir) {
			return nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

// LoadGraph runs `go list -json ./...` in dir and builds the package graph.
func LoadGraph(dir string) (*Graph, error) {
	root, err := ModuleRoot(dir)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("`go list ./...` failed in %s: %s", root, msg)
	}

	g, err := parseGoList(stdout.Bytes(), root)
	if err != nil {
		return nil, err
	}
	if g.ModulePath == "" {
		return nil, errors.New("could not determine the main module path")
	}
	return g, nil
}

// ModuleRoot walks up from dir looking for the module's go.mod.
func ModuleRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err == nil {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", fmt.Errorf("no go.mod above %s", dir)
		}
		abs = parent
	}
}

type goListPackage struct {
	ImportPath   string
	Dir          string
	Name         string
	GoFiles      []string
	CgoFiles     []string
	TestGoFiles  []string
	XTestGoFiles []string
	Imports      []string
	TestImports  []string
	XTestImports []string
	Standard     bool
	Module       *struct {
		Path string
		Main bool
	}
}

func parseGoList(data []byte, root string) (*Graph, error) {
	g := &Graph{RootDir: filepath.Clean(root), Packages: map[string]*Package{}}
	dec := json.NewDecoder(bytes.NewReader(data))

	for {
		var p goListPackage
		err := dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		if p.Standard || p.ImportPath == "" {
			continue
		}

		pkg := &Package{
			ImportPath: p.ImportPath,
			Dir:        filepath.Clean(p.Dir),
			Name:       p.Name,
			GoFiles:    append(append([]string{}, p.GoFiles...), p.CgoFiles...),
			TestFiles:  append(append([]string{}, p.TestGoFiles...), p.XTestGoFiles...),
			Imports:    sortedUnique(append(append(append([]string{}, p.Imports...), p.TestImports...), p.XTestImports...)),
		}
		g.Packages[pkg.ImportPath] = pkg

		if p.Module != nil && p.Module.Main && g.ModulePath == "" {
			g.ModulePath = p.Module.Path
		}
	}

	g.index()
	return g, nil
}

func isWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func sortedUnique(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

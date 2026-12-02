// Package typescript is the TypeScript/JavaScript adapter.
//
// The graph is file-level: in TypeScript a directory holds many modules, so a
// package-per-directory model would attribute a change to unrelated files.
package typescript

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ronei-kunkel/assay/internal/impact"
)

var (
	fromRE     = regexp.MustCompile(`(?m)\bfrom\s+["']([^"']+)["']`)
	importRE   = regexp.MustCompile(`(?m)^\s*import\s+["']([^"']+)["']`)
	requireRE  = regexp.MustCompile(`(?m)\brequire\s*\(\s*["']([^"']+)["']\s*\)`)
	dynamicRE  = regexp.MustCompile(`(?m)\bimport\s*\(\s*["']([^"']+)["']\s*\)`)
	testNameRE = regexp.MustCompile(`(?m)\b(?:test|it)(?:\.(?:only|skip|concurrent))?\s*\(\s*["'` + "`" + `]([^"'` + "`" + `]+)`)
)

var sourceExts = map[string]bool{
	".ts": true, ".tsx": true, ".mts": true, ".cts": true, ".d.ts": true,
	".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
}

var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, ".assay": true, "dist": true,
	"build": true, "coverage": true, ".next": true, "out": true, "vendor": true,
}

// Graph implements lang.Adapter.
func (TypeScript) Graph(root string) (*impact.Graph, error) {
	files, err := sourceFiles(root)
	if err != nil {
		return nil, err
	}

	packages := make([]*impact.Package, 0, len(files))
	byRel := make(map[string]*impact.Package, len(files))
	for _, rel := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		p := &impact.Package{
			ImportPath: rel,
			Dir:        filepath.Dir(abs),
			Name:       strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel)),
			Files:      []string{rel},
		}
		if isTestFile(rel) {
			p.TestFiles = []string{rel}
		}
		packages = append(packages, p)
		byRel[rel] = p
	}

	for _, rel := range files {
		p := byRel[rel]
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		if p.TestFiles != nil {
			p.TestNames = testNames(data)
		}
		for _, spec := range importsOf(data) {
			if id := resolveSpecifier(root, rel, spec); id != "" && id != rel {
				p.Imports = append(p.Imports, id)
			}
		}
		sort.Strings(p.Imports)
		p.Imports = unique(p.Imports)
	}

	return impact.NewGraph(root, moduleName(root), packages), nil
}

func sourceFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if strings.HasSuffix(strings.ToLower(path), ".d.ts") {
			ext = ".d.ts"
		}
		if !sourceExts[ext] {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out, err
}

func importsOf(data []byte) []string {
	text := string(data)
	var specs []string
	for _, re := range []*regexp.Regexp{fromRE, importRE, requireRE, dynamicRE} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			specs = append(specs, m[1])
		}
	}
	return unique(specs)
}

// resolveSpecifier maps a relative import to a repository-relative file.
// Package imports are outside the module graph and are ignored.
func resolveSpecifier(root, fromRel, spec string) string {
	if !strings.HasPrefix(spec, ".") {
		return ""
	}
	base := filepath.ToSlash(filepath.Join(filepath.Dir(fromRel), spec))

	candidates := []string{
		base,
		base + ".ts", base + ".tsx", base + ".mts", base + ".cts", base + ".d.ts",
		base + ".js", base + ".jsx", base + ".mjs", base + ".cjs",
		base + "/index.ts", base + "/index.tsx", base + "/index.js", base + "/index.jsx",
	}
	for _, c := range candidates {
		c = filepath.ToSlash(filepath.Clean(c))
		if c == ".." || strings.HasPrefix(c, "../") {
			continue
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(c)))
		if err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func isTestFile(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	for _, part := range strings.Split(filepath.ToSlash(filepath.Dir(rel)), "/") {
		if part == "__tests__" {
			return true
		}
	}
	return false
}

func testNames(data []byte) []string {
	var out []string
	for _, m := range testNameRE.FindAllStringSubmatch(string(data), -1) {
		out = append(out, m[1])
	}
	sort.Strings(out)
	return unique(out)
}

func moduleName(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return "typescript"
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(data, &pkg) != nil || pkg.Name == "" {
		return "typescript"
	}
	return pkg.Name
}

func unique(in []string) []string {
	seen := map[string]bool{}
	out := in[:0:0]
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

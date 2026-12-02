// Package binding discovers links between declared obligations and the tests
// that implement them.
//
// The link lives in the code, not in the contract: a test annotates itself with
//
//	// assay:obligation O1
//	func TestConcurrentDuplicateKey(t *testing.T) { ... }
//
// This keeps the contract small and stable across renames, and makes two kinds
// of drift mechanically detectable: a declared obligation with no test, and a
// test that claims an obligation nobody declared.
package binding

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ronei-kunkel/assay/internal/contract"
)

// Annotation is the comment marker that binds a test to an obligation.
const Annotation = "assay:obligation"

// skipDirs are never scanned: generated, vendored or fixture trees.
var skipDirs = map[string]bool{
	".git":         true,
	".assay":       true,
	"vendor":       true,
	"node_modules": true,
	"testdata":     true,
}

// Result is the outcome of a repository scan.
type Result struct {
	Bindings    []contract.TestBinding
	FilesParsed int
	ParseErrors []string
}

// ScanGo finds every obligation annotation in Go test files under root.
func ScanGo(root string) (Result, error) {
	var res Result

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
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}

		fset := token.NewFileSet()
		file, perr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if perr != nil {
			res.ParseErrors = append(res.ParseErrors, fmt.Sprintf("%s: %v", rel, perr))
			return nil
		}
		res.FilesParsed++

		pkg := file.Name.Name
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Doc == nil {
				continue
			}
			ids := obligationIDs(fn.Doc)
			if len(ids) == 0 {
				continue
			}
			pos := fset.Position(fn.Pos())
			for _, id := range ids {
				res.Bindings = append(res.Bindings, contract.TestBinding{
					Obligation: id,
					Test:       pkg + "." + fn.Name.Name,
					File:       filepath.ToSlash(rel),
					Line:       pos.Line,
				})
			}
		}
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return res, err
	}

	sort.Slice(res.Bindings, func(i, j int) bool {
		if res.Bindings[i].Obligation != res.Bindings[j].Obligation {
			return res.Bindings[i].Obligation < res.Bindings[j].Obligation
		}
		return res.Bindings[i].Test < res.Bindings[j].Test
	})
	return res, nil
}

// obligationIDs extracts ids from a doc comment group.
//
// Accepted forms:
//
//	// assay:obligation O1
//	// assay:obligation O1, O2
//	// assay:obligation O1 O2
func obligationIDs(doc *ast.CommentGroup) []string {
	var ids []string
	for _, c := range doc.List {
		text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		text = strings.TrimSpace(strings.TrimPrefix(text, "/*"))
		idx := strings.Index(text, Annotation)
		if idx < 0 {
			continue
		}
		rest := strings.TrimSpace(text[idx+len(Annotation):])
		rest = strings.TrimPrefix(rest, ":")
		rest = strings.TrimSuffix(rest, "*/")
		rest = strings.NewReplacer(",", " ", ";", " ").Replace(rest)
		for _, field := range strings.Fields(rest) {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			ids = append(ids, field)
		}
	}
	return ids
}

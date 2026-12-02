package typescript

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ronei-kunkel/assay/internal/contract"
)

var (
	annotationRE = regexp.MustCompile(`assay:obligation\s+(.+)`)
	testCallRE   = regexp.MustCompile(`\b(?:test|it)(?:\.(?:only|skip|concurrent))?\s*\(\s*["'` + "`" + `]([^"'` + "`" + `]+)`)
)

// Bindings implements lang.Adapter.
//
// The annotation lives in the test file, immediately before the test it
// describes:
//
//	// assay:obligation O1
//	test("refunds are idempotent", () => { ... })
func (TypeScript) Bindings(root string) ([]contract.TestBinding, []string) {
	var out []contract.TestBinding
	var warnings []string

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
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if !isTestFile(rel) {
			return nil
		}

		data, readErr := os.ReadFile(path)
		if readErr != nil {
			warnings = append(warnings, rel+": "+readErr.Error())
			return nil
		}

		var pending []string
		var pendingLine int
		for i, line := range strings.Split(string(data), "\n") {
			ids := annotationIDs(line)
			if len(ids) > 0 {
				pending = append(pending, ids...)
				pendingLine = i + 1
			}
			name := testCallName(line)
			if name == "" || len(pending) == 0 {
				continue
			}
			for _, id := range pending {
				out = append(out, contract.TestBinding{
					Obligation: id,
					Test:       rel + "::" + name,
					File:       rel,
					Line:       i + 1,
				})
			}
			pending = nil
			pendingLine = 0
		}
		// An annotation without a following test still binds, so the drift check
		// reports it rather than silently dropping the declaration.
		for _, id := range pending {
			out = append(out, contract.TestBinding{
				Obligation: id,
				Test:       rel + "::?",
				File:       rel,
				Line:       pendingLine,
			})
		}
		return nil
	})
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	return out, warnings
}

func annotationIDs(line string) []string {
	m := annotationRE.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	rest := strings.NewReplacer(",", " ", ";", " ").Replace(m[1])
	rest = strings.TrimSuffix(strings.TrimSpace(rest), "*/")
	var out []string
	for _, f := range strings.Fields(rest) {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func testCallName(line string) string {
	m := testCallRE.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	return m[1]
}

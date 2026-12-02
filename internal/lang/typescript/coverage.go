package typescript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/impact"
)

// Coverage implements lang.Coverer using the project's runner and the istanbul
// JSON report, which both vitest and jest can emit.
func (TypeScript) Coverage(root string, selection *impact.Report, outDir string) (map[string]map[int]bool, string, bool, error) {
	bin, args, err := coverageCommand(root, selection, outDir)
	if err != nil {
		return nil, "", false, err
	}

	cmd := newCommand(bin, args, root)
	out, runErr := cmd.CombinedOutput()
	passed := runErr == nil

	covered, parseErr := parseIstanbul(filepath.Join(outDir, "coverage-final.json"), root)
	if parseErr != nil {
		// Missing coverage is reported as zero, not as a failure to verify: the
		// policy decides whether that is enough.
		covered = map[string]map[int]bool{}
	}
	return covered, string(out), passed, nil
}

func coverageCommand(root string, selection *impact.Report, outDir string) (string, []string, error) {
	bin, runner := runnerBin(root)
	if bin == "" {
		return "", nil, errNoRunner
	}
	files := selectedFiles(selection)
	if len(files) == 0 {
		return "", nil, errNoSelection
	}
	if runner == "vitest" {
		args := append([]string{"run"}, files...)
		args = append(args,
			"--coverage.enabled=true",
			"--coverage.reporter=json",
			"--coverage.reportsDirectory="+outDir,
		)
		return bin, args, nil
	}
	args := append([]string{}, files...)
	args = append(args,
		"--coverage",
		"--coverageReporters=json",
		"--coverageDirectory="+outDir,
	)
	return bin, args, nil
}

type istanbulFile struct {
	Path         string `json:"path"`
	StatementMap map[string]struct {
		Start struct {
			Line int `json:"line"`
		} `json:"start"`
		End struct {
			Line int `json:"line"`
		} `json:"end"`
	} `json:"statementMap"`
	S map[string]int `json:"s"`
}

// parseIstanbul turns a coverage-final.json into covered lines per repository
// relative file.
func parseIstanbul(path, root string) (map[string]map[int]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var files map[string]istanbulFile
	if err := json.Unmarshal(data, &files); err != nil {
		return nil, err
	}

	out := map[string]map[int]bool{}
	for _, f := range files {
		rel, err := filepath.Rel(root, f.Path)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		rel = filepath.ToSlash(rel)
		set := map[int]bool{}
		for id, count := range f.S {
			if count == 0 {
				continue
			}
			stmt, ok := f.StatementMap[id]
			if !ok {
				continue
			}
			for l := stmt.Start.Line; l <= stmt.End.Line; l++ {
				set[l] = true
			}
		}
		out[rel] = set
	}
	return out, nil
}

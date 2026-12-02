package evidence

import (
	"regexp"
	"strconv"
	"strings"
)

var coverRE = regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) (\d+) (\d+)$`)

// ParseCoverage reads a Go coverprofile into a set of covered lines per file.
//
// The key is the import-path-relative file name exactly as Go writes it, e.g.
// "example.com/m/pricing/pricing.go".
func ParseCoverage(data []byte) map[string]map[int]bool {
	out := map[string]map[int]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		m := coverRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		start, _ := strconv.Atoi(m[2])
		end, _ := strconv.Atoi(m[4])
		count, _ := strconv.Atoi(m[7])
		if count == 0 {
			continue
		}
		file := m[1]
		if out[file] == nil {
			out[file] = map[int]bool{}
		}
		for l := start; l <= end; l++ {
			out[file][l] = true
		}
	}
	return out
}

// ChangedCoverage computes how much of the changed code the tests executed.
//
// files maps a repository-relative path to the substantive lines the changeset
// touched. Only lines that can plausibly be executed are counted: blank lines
// and full-line comments are excluded by the caller.
//
// A changed file with no profile entry contributes its whole line set to the
// denominator as uncovered. A file that was not measured must not look covered.
func ChangedCoverage(profile map[string]map[int]bool, modulePath string, files map[string]map[int]bool) (covered, total int) {
	for rel, lines := range files {
		key := modulePath + "/" + rel
		if rel == "" {
			continue
		}
		coveredSet := profile[key]
		for line := range lines {
			total++
			if coveredSet[line] {
				covered++
			}
		}
	}
	return covered, total
}

// Ratio is covered/total, with an empty denominator reported as zero rather
// than as a perfect score.
func Ratio(covered, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(covered) / float64(total)
}

// LinesCoverage computes changed-line coverage from a language-agnostic map of
// covered lines per repository-relative file.
func LinesCoverage(covered map[string]map[int]bool, files map[string]map[int]bool) (int, int) {
	var c, t int
	for rel, lines := range files {
		set := covered[rel]
		for line := range lines {
			t++
			if set[line] {
				c++
			}
		}
	}
	return c, t
}

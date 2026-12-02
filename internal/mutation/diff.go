package mutation

import "regexp"

var hunkRE = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

// ParseDiffHunks returns the line numbers added or modified on the new side of
// a unified diff.
//
// Only the new side matters: a mutant must land on code that exists now.
func ParseDiffHunks(diff string) map[int]bool {
	lines := map[int]bool{}
	for _, line := range splitLines(diff) {
		m := hunkRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		start := atoi(m[1])
		count := 1
		if m[2] != "" {
			count = atoi(m[2])
		}
		for i := 0; i < count; i++ {
			lines[start+i] = true
		}
	}
	return lines
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func atoi(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return n
		}
		n = n*10 + int(s[i]-'0')
	}
	return n
}

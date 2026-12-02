package typescript

import (
	"crypto/sha256"
	"sort"

	"github.com/ronei-kunkel/assay/internal/mutation"
)

// operatorSwaps is ordered longest-first so `===` is not read as `==`.
var operatorSwaps = []struct {
	from  string
	to    string
	label string
}{
	{"===", "!==", "=== → !=="},
	{"!==", "===", "!== → ==="},
	{"==", "!=", "== → !="},
	{"!=", "==", "!= → =="},
	{"<=", "<", "<= → <"},
	{">=", ">", ">= → >"},
	{"&&", "||", "&& → ||"},
	{"||", "&&", "|| → &&"},
	{"<", "<=", "< → <="},
	{">", ">=", "> → >="},
	{"+", "-", "+ → -"},
	{"-", "+", "- → +"},
	{"*", "/", "* → /"},
	{"/", "*", "/ → *"},
}

// constructs that must not be mutated: arrows, exponentiation and increments.
var skipSequences = []string{"=>", "**", "++", "--"}

// generate walks the source and produces textual mutants on the scoped lines.
//
// It skips strings and comments. It does not tokenise regex literals or JSX
// tags: a mutation there can produce code that does not compile, which is
// reported as invalid and excluded from the score.
func generate(rel string, src []byte, scope mutation.Scope) []mutation.Mutant {
	var out []mutation.Mutant
	seen := map[[32]byte]bool{}
	line := 1

	add := func(start, end int, replacement, label string) {
		m := mutation.Mutant{
			File:     rel,
			Line:     line,
			Operator: label,
			Edit:     mutation.Edit{Start: start, End: end, Replacement: replacement},
		}
		sum := sha256.Sum256(m.Apply(src))
		if seen[sum] {
			return
		}
		seen[sum] = true
		out = append(out, m)
	}

	i := 0
	for i < len(src) {
		c := src[i]

		switch {
		case c == '\n':
			line++
			i++
			continue

		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue

		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			if i+1 < len(src) {
				i += 2
			}
			continue

		case c == '\'' || c == '"':
			startLine := line
			start := i
			quote := c
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '\n' {
					line++
				}
				if src[i] == quote {
					i++
					break
				}
				i++
			}
			if scope.Includes(startLine) && i-start > 2 {
				add(start+1, i-1, "", "string → empty")
			}
			continue

		case c == '`':
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '\n' {
					line++
				}
				if src[i] == '`' {
					i++
					break
				}
				i++
			}
			continue
		}

		if seq := matchSkip(src, i); seq != "" {
			i += len(seq)
			continue
		}

		if op, to, label, ok := matchOperator(src, i); ok {
			if scope.Includes(line) {
				add(i, i+len(op), to, label)
			}
			i += len(op)
			continue
		}

		if c == '!' {
			if scope.Includes(line) {
				add(i, i+1, "", "!x → x")
			}
			i++
			continue
		}

		if isWordStart(c) {
			word, n := readWord(src, i)
			switch word {
			case "true":
				if scope.Includes(line) {
					add(i, i+n, "false", "true → false")
				}
			case "false":
				if scope.Includes(line) {
					add(i, i+n, "true", "false → true")
				}
			}
			i += n
			continue
		}

		if c >= '0' && c <= '9' {
			j := i
			for j < len(src) && (isDigit(src[j]) || src[j] == '.' || src[j] == '_') {
				j++
			}
			text := string(src[i:j])
			if text != "0" && scope.Includes(line) {
				add(i, j, "0", text+" → 0")
			}
			i = j
			continue
		}

		i++
	}

	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Line != out[b].Line {
			return out[a].Line < out[b].Line
		}
		return out[a].Operator < out[b].Operator
	})
	return out
}

func matchOperator(src []byte, i int) (from, to, label string, ok bool) {
	for _, swap := range operatorSwaps {
		if len(src)-i >= len(swap.from) && string(src[i:i+len(swap.from)]) == swap.from {
			return swap.from, swap.to, swap.label, true
		}
	}
	return "", "", "", false
}

func matchSkip(src []byte, i int) string {
	for _, seq := range skipSequences {
		if len(src)-i >= len(seq) && string(src[i:i+len(seq)]) == seq {
			return seq
		}
	}
	return ""
}

func isWordStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isWordByte(c byte) bool {
	return isWordStart(c) || isDigit(c)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func readWord(src []byte, i int) (string, int) {
	j := i
	for j < len(src) && isWordByte(src[j]) {
		j++
	}
	return string(src[i:j]), j - i
}

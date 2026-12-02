// Package mutation measures whether the selected tests actually detect faults
// in the changed lines.
//
// The score is not a claim about coverage. It is an experiment: inject a fault
// in code the changeset touched, run the tests that were selected for it, and
// see whether they notice.
package mutation

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strings"
)

// Edit is a single text substitution over the source bytes.
type Edit struct {
	Start       int
	End         int
	Replacement string
}

// Mutant is one injected fault.
type Mutant struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Operator string `json:"operator"`
	Edit     Edit   `json:"-"`
}

// Apply produces the mutated source.
func (m Mutant) Apply(src []byte) []byte {
	out := make([]byte, 0, len(src)-(m.Edit.End-m.Edit.Start)+len(m.Edit.Replacement))
	out = append(out, src[:m.Edit.Start]...)
	out = append(out, m.Edit.Replacement...)
	out = append(out, src[m.Edit.End:]...)
	return out
}

// Scope is the set of lines a mutant may touch.
type Scope struct {
	All   bool
	Lines map[int]bool
}

// Includes reports whether a line is in scope.
func (s Scope) Includes(line int) bool {
	if s.All {
		return true
	}
	return s.Lines[line]
}

// binarySwaps maps each operator to the fault it is replaced with.
var binarySwaps = map[token.Token]token.Token{
	token.EQL: token.NEQ, token.NEQ: token.EQL,
	token.LSS: token.LEQ, token.LEQ: token.LSS,
	token.GTR: token.GEQ, token.GEQ: token.GTR,
	token.ADD: token.SUB, token.SUB: token.ADD,
	token.MUL: token.QUO, token.QUO: token.MUL,
	token.LAND: token.LOR, token.LOR: token.LAND,
	token.REM: token.QUO,
	token.SHL: token.SHR, token.SHR: token.SHL,
	token.AND: token.OR, token.OR: token.AND,
}

var generatedRE = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// IsGenerated reports whether the file declares itself generated. Generated
// code is not the author's to defend, so it is never mutated.
func IsGenerated(src []byte) bool {
	head := src
	if len(head) > 4096 {
		head = head[:4096]
	}
	return generatedRE.Match(head)
}

// Generate produces every mutant in scope for one file.
//
// Mutants are sorted deterministically and deduplicated by resulting content,
// so a truncated run is reproducible.
func Generate(relPath string, src []byte, scope Scope) ([]Mutant, error) {
	if IsGenerated(src) {
		return nil, nil
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", relPath, err)
	}
	tf := fset.File(file.Pos())
	if tf == nil {
		return nil, fmt.Errorf("%s: no token file", relPath)
	}

	type candidate struct {
		pos  token.Pos
		edit Edit
		op   string
	}
	var candidates []candidate

	offset := func(p token.Pos) int { return tf.Offset(p) }

	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		line := tf.Position(n.Pos()).Line
		if !scope.Includes(line) {
			return true
		}

		switch node := n.(type) {
		case *ast.BinaryExpr:
			swap, ok := binarySwaps[node.Op]
			if !ok {
				return true
			}
			start := offset(node.OpPos)
			candidates = append(candidates, candidate{
				pos: node.OpPos,
				edit: Edit{
					Start:       start,
					End:         start + len(node.Op.String()),
					Replacement: swap.String(),
				},
				op: fmt.Sprintf("%s → %s", node.Op, swap),
			})

		case *ast.UnaryExpr:
			if node.Op != token.NOT {
				return true
			}
			start := offset(node.OpPos)
			candidates = append(candidates, candidate{
				pos:  node.OpPos,
				edit: Edit{Start: start, End: start + 1, Replacement: ""},
				op:   "!x → x",
			})

		case *ast.BasicLit:
			var repl string
			switch node.Kind {
			case token.INT, token.FLOAT:
				if node.Value == "0" {
					return true
				}
				repl = "0"
			case token.STRING:
				if node.Value == `""` {
					return true
				}
				repl = `""`
			default:
				return true
			}
			candidates = append(candidates, candidate{
				pos:  node.Pos(),
				edit: Edit{Start: offset(node.Pos()), End: offset(node.End()), Replacement: repl},
				op:   fmt.Sprintf("%s → %s", short(node.Value), short(repl)),
			})

		case *ast.Ident:
			switch node.Name {
			case "true", "false":
			default:
				return true
			}
			repl := "false"
			if node.Name == "false" {
				repl = "true"
			}
			candidates = append(candidates, candidate{
				pos:  node.Pos(),
				edit: Edit{Start: offset(node.Pos()), End: offset(node.End()), Replacement: repl},
				op:   fmt.Sprintf("%s → %s", node.Name, repl),
			})

		case *ast.ExprStmt:
			startLine := tf.Position(node.Pos()).Line
			endLine := tf.Position(node.End()).Line
			if startLine != endLine || startLine >= tf.LineCount() {
				return true
			}
			candidates = append(candidates, candidate{
				pos: node.Pos(),
				edit: Edit{
					Start: offset(tf.LineStart(startLine)),
					End:   offset(tf.LineStart(startLine + 1)),
				},
				op: "statement → deleted",
			})
		}
		return true
	})

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].pos != candidates[j].pos {
			return candidates[i].pos < candidates[j].pos
		}
		return candidates[i].op < candidates[j].op
	})

	seen := map[[32]byte]bool{}
	out := make([]Mutant, 0, len(candidates))
	for _, c := range candidates {
		m := Mutant{
			File:     relPath,
			Line:     tf.Position(c.pos).Line,
			Operator: c.op,
			Edit:     c.edit,
		}
		sum := sha256.Sum256(m.Apply(src))
		if seen[sum] {
			continue
		}
		seen[sum] = true
		out = append(out, m)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Operator < out[j].Operator
	})
	return out, nil
}

func short(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 18 {
		return s[:15] + "…"
	}
	if s == "" {
		return "∅"
	}
	return s
}

// ApplyAll is a test helper: it renders the mutated source.
func ApplyAll(src []byte, m Mutant) string { return string(bytes.TrimSpace(m.Apply(src))) }

package mutation

import (
	"fmt"
	"sort"
	"strings"
)

// Report summarises a mutation run.
type Report struct {
	Base       string   `json:"base,omitempty"`
	Scope      string   `json:"scope"`
	Packages   []string `json:"packages"`
	Generated  int      `json:"generated"`
	MaxMutants int      `json:"max_mutants"`
	Truncated  bool     `json:"truncated"`
	Results    []Result `json:"results"`

	Killed   int     `json:"killed"`
	Survived int     `json:"survived"`
	Timeout  int     `json:"timeout"`
	Invalid  int     `json:"invalid"`
	Score    float64 `json:"score"`
}

// NewReport computes the summary of a run.
func NewReport(results []Result) *Report {
	r := &Report{Results: results, Scope: "changed lines"}
	for _, res := range results {
		switch res.Outcome {
		case Killed:
			r.Killed++
		case Survived:
			r.Survived++
		case Timeout:
			r.Timeout++
		case Invalid:
			r.Invalid++
		}
	}
	if valid := r.Valid(); valid > 0 {
		r.Score = float64(r.Killed) / float64(valid)
	}
	return r
}

// Valid is the number of mutants that actually measured something. Invalid
// mutants are excluded; timeouts are not, because "the suite hung" is not a
// reason to trust it more.
func (r *Report) Valid() int { return r.Killed + r.Survived + r.Timeout }

// Survivors returns the mutants the tests failed to notice.
func (r *Report) Survivors() []Result {
	var out []Result
	for _, res := range r.Results {
		if res.Outcome == Survived {
			out = append(out, res)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Mutant.File != out[j].Mutant.File {
			return out[i].Mutant.File < out[j].Mutant.File
		}
		return out[i].Mutant.Line < out[j].Mutant.Line
	})
	return out
}

// Markdown renders the report for a pull request.
func (r *Report) Markdown() string {
	var b strings.Builder

	b.WriteString("## Mutation testing — changed lines\n\n")
	if r.Base != "" {
		fmt.Fprintf(&b, "<sub>base: `%s`</sub>\n\n", r.Base)
	}

	fmt.Fprintf(&b, "**Score: %.1f%%** — %d of %d valid mutants killed\n\n",
		r.Score*100, r.Killed, r.Valid())

	b.WriteString("| outcome | count |\n|---|---|\n")
	fmt.Fprintf(&b, "| killed | %d |\n", r.Killed)
	fmt.Fprintf(&b, "| survived | %d |\n", r.Survived)
	fmt.Fprintf(&b, "| timeout | %d |\n", r.Timeout)
	fmt.Fprintf(&b, "| invalid (did not compile) | %d |\n\n", r.Invalid)

	if r.Truncated {
		fmt.Fprintf(&b, "> ⚠️ Capped at %d mutants; %d were generated. The score covers the first %d in file/line order.\n\n",
			r.MaxMutants, r.Generated, r.MaxMutants)
	}

	survivors := r.Survivors()
	if len(survivors) > 0 {
		b.WriteString("### Survivors\n\nThese faults were injected on changed lines and the selected tests did not notice.\n\n")
		for _, s := range survivors {
			fmt.Fprintf(&b, "- `%s:%d` — `%s`", s.Mutant.File, s.Mutant.Line, s.Mutant.Operator)
			if s.Detail != "" {
				fmt.Fprintf(&b, "  \n  %s", s.Detail)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if r.Invalid > 0 {
		b.WriteString("### Invalid mutants\n\nThese did not compile, so they measured nothing.\n\n")
		for _, res := range r.Results {
			if res.Outcome != Invalid {
				continue
			}
			fmt.Fprintf(&b, "- `%s:%d` — `%s`", res.Mutant.File, res.Mutant.Line, res.Mutant.Operator)
			if res.Detail != "" {
				fmt.Fprintf(&b, "  \n  %s", res.Detail)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	return b.String()
}

package impact

import (
	"fmt"
	"sort"
	"strings"
)

// Markdown renders the selection as a review-facing report.
func (r *Report) Markdown() string {
	var b strings.Builder

	fmt.Fprintf(&b, "## Test selection — `%s`\n\n", r.Module)
	if r.Base != "" {
		fmt.Fprintf(&b, "<sub>base: `%s`</sub>\n\n", r.Base)
	}

	total := len(r.Selected) + len(r.Skipped)
	fmt.Fprintf(&b, "**Change:** %d file(s) · %d package(s) · %d of %d test package(s) selected\n\n",
		len(r.ChangedFiles), len(r.ChangedPackages), len(r.Selected), total)

	if r.Widened {
		b.WriteString("> ⚠️ **Widened to the full module suite.**\n")
		for _, reason := range r.WidenReasons {
			fmt.Fprintf(&b, "> - %s\n", reason)
		}
		b.WriteString("\n")
	}

	if len(r.ChangedFiles) > 0 {
		b.WriteString("### Changed\n\n")
		for _, f := range r.ChangedFiles {
			fmt.Fprintf(&b, "- `%s`\n", r.relPath(f))
		}
		b.WriteString("\n")
	}

	if len(r.Selected) > 0 {
		b.WriteString("### Selected\n\n| Test package | Why |\n|---|---|\n")
		for _, s := range r.Selected {
			fmt.Fprintf(&b, "| `%s` | %s |\n", s.Package, markdownReason(s))
		}
		b.WriteString("\n")
	}

	if len(r.Skipped) > 0 {
		b.WriteString("### Skipped\n\n")
		for _, s := range r.Skipped {
			fmt.Fprintf(&b, "- `%s`\n", s.Package)
		}
		b.WriteString("\n")
	}

	if len(r.Untested) > 0 {
		b.WriteString("### Changed packages without tests\n\n")
		for _, p := range r.Untested {
			fmt.Fprintf(&b, "- `%s`\n", p)
		}
		b.WriteString("\n")
	}

	return b.String()
}

// RunRegex returns a -run expression covering every selected test function.
func (r *Report) RunRegex() string {
	seen := map[string]bool{}
	var names []string
	for _, s := range r.Selected {
		for _, t := range s.Tests {
			if !seen[t] {
				seen[t] = true
				names = append(names, t)
			}
		}
	}
	if len(names) == 0 {
		return "."
	}
	sort.Strings(names)
	return "^(" + strings.Join(names, "|") + ")$"
}

// TestCount is the number of selected test functions, deduplicated by name.
func (r *Report) TestCount() int {
	if r.RunRegex() == "." {
		return 0
	}
	seen := map[string]bool{}
	for _, s := range r.Selected {
		for _, t := range s.Tests {
			seen[t] = true
		}
	}
	return len(seen)
}

func (r *Report) relPath(abs string) string {
	if rel, ok := trimRoot(r.RootDir, abs); ok {
		return rel
	}
	return abs
}

func markdownReason(s Selection) string {
	if s.Via == "dynamic" && len(s.Path) > 1 {
		chain := make([]string, len(s.Path))
		for i, p := range s.Path {
			chain[i] = "`" + p + "`"
		}
		return strings.Join(chain, " → ") + " _runtime_"
	}
	if len(s.Path) > 1 {
		chain := make([]string, len(s.Path))
		for i, p := range s.Path {
			chain[i] = "`" + p + "`"
		}
		return strings.Join(chain, " → ")
	}
	return s.Reason
}

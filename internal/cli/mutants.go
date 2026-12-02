package cli

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
)

type mutationTarget struct {
	rel   string
	abs   string
	scope mutation.Scope
}

// mutationTargets lists the changed source files that may be mutated, with the
// new-side line scope of each.
func mutationTargets(root, base string, changed []string, graph *impact.Graph) (map[string]mutation.Scope, error) {
	out := map[string]mutation.Scope{}
	for _, abs := range changed {
		rel := relTo(root, abs)
		if impact.IsTestPath(rel) {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue // deleted: nothing left to mutate
		}
		if graph.PackageForFile(abs) == nil {
			continue // not attributable; widening handles the selection
		}
		scope, err := changedScope(root, base, rel)
		if err != nil {
			return nil, err
		}
		out[rel] = scope
	}
	return out, nil
}

// changedScope returns the new-side lines a file changed, or all lines for a
// file that did not exist at the base.
func changedScope(root, base, rel string) (mutation.Scope, error) {
	if base == RootBase {
		return mutation.Scope{All: true}, nil
	}
	out, err := exec.Command("git", "-C", root, "diff", "-U0", "--no-color", "--no-renames", base, "--", rel).Output()
	if err != nil {
		return mutation.Scope{}, fmt.Errorf("git diff %s: %w", rel, err)
	}
	lines := mutation.ParseDiffHunks(string(out))
	if len(lines) == 0 {
		return mutation.Scope{All: true}, nil
	}
	return mutation.Scope{Lines: lines}, nil
}

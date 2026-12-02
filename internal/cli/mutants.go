package cli

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/ronei-kunkel/assay/internal/mutation"
)

type mutationTarget struct {
	rel   string
	abs   string
	scope mutation.Scope
}

// collectMutants builds the mutant set for a changeset.
func collectMutants(root, base string, changed []string) ([]mutation.Mutant, map[string][]byte, int, error) {
	var targets []mutationTarget
	for _, abs := range changed {
		if !strings.HasSuffix(abs, ".go") || strings.HasSuffix(abs, "_test.go") {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue // deleted: nothing left to mutate
		}
		rel := relTo(root, abs)
		scope, err := changedScope(root, base, rel)
		if err != nil {
			return nil, nil, 0, err
		}
		targets = append(targets, mutationTarget{rel: rel, abs: abs, scope: scope})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].rel < targets[j].rel })

	sources := map[string][]byte{}
	var mutants []mutation.Mutant
	generated := 0
	for _, t := range targets {
		src, err := os.ReadFile(t.abs)
		if err != nil {
			return nil, nil, 0, err
		}
		sources[t.rel] = src

		found, err := mutation.Generate(t.rel, src, t.scope)
		if err != nil {
			return nil, nil, 0, err
		}
		generated += len(found)
		mutants = append(mutants, found...)
	}
	return mutants, sources, generated, nil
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

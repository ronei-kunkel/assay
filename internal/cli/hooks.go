package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const hookMarker = "# assay-managed hook"

// installPrePush writes the pre-push hook.
//
// It is fast feedback, never the gate: a developer can always use --no-verify.
// What they cannot do is merge without the CI check.
func (a *app) installPrePush() (string, error) {
	out, err := exec.Command("git", "-C", a.root, "rev-parse", "--git-path", "hooks").Output()
	if err != nil {
		return "", fmt.Errorf("not a git repository (or git is unavailable)")
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("git returned no hooks directory")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(a.root, dir)
	}
	path := filepath.Join(dir, "pre-push")

	if data, err := os.ReadFile(path); err == nil {
		if !strings.Contains(string(data), hookMarker) {
			return path, fmt.Errorf("refusing to overwrite an existing hook at %s\nadd these lines manually:\n  base=$(%s base --remote origin)\n  %s contract validate --all\n  %s test --base \"$base\"",
				path, selfPath(), selfPath(), selfPath())
		}
	}

	script := fmt.Sprintf(`#!/bin/sh
%s — regenerate with: assay init --hooks

# Fast feedback, not the gate. The gate runs in CI on the pushed tree, so
# skipping this hook does not skip the check.
set -e

ASSAY="%s"

base=$("$ASSAY" base --remote origin) || {
	echo "assay: cannot resolve the base branch; run: git fetch origin" >&2
	exit 1
}

"$ASSAY" contract validate --all
"$ASSAY" test --base "$base"
`, hookMarker, selfPath())

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return path, err
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		return path, err
	}
	return path, nil
}

func selfPath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "assay"
	}
	return exe
}

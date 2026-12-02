package cli

import (
	"flag"
	"fmt"
	"os/exec"
	"strings"
)

func (a *app) cmdBase(args []string) int {
	fs := flag.NewFlagSet("base", flag.ContinueOnError)
	fs.SetOutput(a.err)
	remote := fs.String("remote", "origin", "remote whose default branch defines the base")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	ref, err := defaultBranchRef(a.root, *remote)
	if err != nil {
		fmt.Fprintf(a.err, "assay base: %v\n", err)
		return ExitFindings
	}

	out, err := exec.Command("git", "-C", a.root, "merge-base", ref, "HEAD").Output()
	if err != nil {
		fmt.Fprintf(a.err, "assay base: %s has no common ancestor with HEAD (try: git fetch %s)\n", ref, *remote)
		return ExitFindings
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		fmt.Fprintf(a.err, "assay base: empty merge-base for %s\n", ref)
		return ExitFindings
	}
	fmt.Fprintln(a.out, sha)
	return ExitOK
}

// defaultBranchRef finds the remote's default branch without assuming that
// refs/remotes/<remote>/HEAD exists: it often does not, even after a fetch.
func defaultBranchRef(root, remote string) (string, error) {
	symref := "refs/remotes/" + remote + "/HEAD"
	if out, err := exec.Command("git", "-C", root, "symbolic-ref", "--short", symref).Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s, nil
		}
	}

	for _, name := range []string{"main", "master", "develop", "trunk"} {
		ref := remote + "/" + name
		if exec.Command("git", "-C", root, "rev-parse", "--verify", "--quiet", ref).Run() == nil {
			return ref, nil
		}
	}
	return "", fmt.Errorf("no default branch found for remote %q (try: git fetch %s)", remote, remote)
}

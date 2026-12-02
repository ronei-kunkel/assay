// Package evidence turns a verification run into an artifact that can be
// rechecked later without running anything again.
package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Fingerprint identifies the exact state of a working tree.
//
// The git tree hash alone is not enough: evidence produced over a dirty tree
// must be distinguishable from evidence over the committed tree, and it must
// become stale when the dirt changes.
type Fingerprint struct {
	Tree    string `json:"tree"`
	Dirty   bool   `json:"dirty"`
	Changes string `json:"changes_digest"`
}

// Equal reports whether two fingerprints describe the same state.
func (f Fingerprint) Equal(other Fingerprint) bool {
	return f.Tree == other.Tree && f.Dirty == other.Dirty && f.Changes == other.Changes
}

// ComputeFingerprint reads the working tree state under root.
//
// Paths under .assay and any extra exclusion are ignored: they are the tool's
// own output, and the act of writing evidence must not invalidate the evidence.
// The contract file is excluded by the caller for the same reason — its
// semantic content is bound by digest, and its mechanical fields legitimately
// change after a run.
func ComputeFingerprint(root string, exclude ...string) (Fingerprint, error) {
	fp := Fingerprint{Tree: "git:none"}

	if out, err := git(root, "rev-parse", "HEAD^{tree}"); err == nil {
		if tree := strings.TrimSpace(out); tree != "" {
			fp.Tree = "git:" + tree
		}
	}

	pathspec := []string{"."}
	for _, ex := range append([]string{".assay"}, exclude...) {
		ex = filepath.ToSlash(strings.TrimSpace(ex))
		if ex == "" {
			continue
		}
		pathspec = append(pathspec, ":(exclude)"+ex)
	}

	statusArgs := append([]string{"status", "--porcelain", "--"}, pathspec...)
	porcelain, _ := git(root, statusArgs...)

	diffArgs := append([]string{"diff", "HEAD", "--binary", "--"}, pathspec...)
	diff, err := git(root, diffArgs...)
	if err != nil {
		// No HEAD yet: fingerprint whatever is staged plus unstaged.
		stagedArgs := append([]string{"diff", "--cached", "--binary", "--"}, pathspec...)
		staged, _ := git(root, stagedArgs...)
		unstagedArgs := append([]string{"diff", "--binary", "--"}, pathspec...)
		unstaged, _ := git(root, unstagedArgs...)
		diff = staged + unstaged
	}

	untrackedArgs := append([]string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, pathspec...)
	untrackedRaw, _ := git(root, untrackedArgs...)

	h := sha256.New()
	io.WriteString(h, diff)

	untracked := strings.Split(untrackedRaw, "\x00")
	sort.Strings(untracked)
	var present int
	for _, rel := range untracked {
		if rel == "" {
			continue
		}
		present++
		path := filepath.Join(root, filepath.FromSlash(rel))
		data, err := os.ReadFile(path)
		if err != nil {
			// A directory or an unreadable file still changes the fingerprint.
			fmt.Fprintf(h, "\x00%s\x00unreadable", rel)
			continue
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(h, "\x00%s\x00%s", rel, hex.EncodeToString(sum[:]))
	}

	fp.Dirty = strings.TrimSpace(porcelain) != "" || present > 0
	fp.Changes = "sha256:" + hex.EncodeToString(h.Sum(nil))
	return fp, nil
}

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// FileDigest is the sha256 of a file's bytes, in the same form used in contract
// digests.
func FileDigest(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// DefaultPath is where a contract's bundle is written.
func DefaultPath(root, contractID string) string {
	return filepath.Join(root, ".assay", "evidence", contractID+".json")
}

package impact

import (
	"path"
	"path/filepath"
	"strings"
)

// defaultIgnore is used when the caller provides no pattern list.
var defaultIgnore = []string{
	"docs/",
	"changes/",
	".github/",
	".assay/",
	".opencode/",
	".claude/",
	".cursor/",
	".agents/",
	".git/",
	".gitignore",
	".gitattributes",
	".editorconfig",
	"CODEOWNERS",
	"LICENSE",
	"LICENSE.*",
	"*.md",
	"*.png",
	"*.jpg",
	"*.jpeg",
	"*.gif",
	"*.svg",
}

// Option customises selection.
type Option func(*selectConfig)

type selectConfig struct {
	ignore []string
}

// WithIgnore replaces the ignore patterns.
//
// Ignoring is an efficiency decision. It can never exclude a .go file: the
// matcher refuses to skip source regardless of the pattern list.
func WithIgnore(patterns []string) Option {
	return func(c *selectConfig) {
		if len(patterns) > 0 {
			c.ignore = patterns
		}
	}
}

// IsIgnored reports whether a repository-relative path matches the patterns.
// Source files are never ignored.
func IsIgnored(rel string, patterns []string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasSuffix(rel, ".go") {
		return false
	}
	base := path.Base(rel)
	for _, p := range patterns {
		p = filepath.ToSlash(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if strings.HasSuffix(p, "/") {
			if strings.HasPrefix(rel, p) {
				return true
			}
			continue
		}
		if ok, err := path.Match(p, rel); err == nil && ok {
			return true
		}
		if ok, err := path.Match(p, base); err == nil && ok {
			return true
		}
		if p == rel || p == base {
			return true
		}
	}
	return false
}

// IsDocumentationOnly reports whether a path is pure documentation.
//
// This set is deliberately narrower than the ignore list: a .gitignore or a CI
// workflow does not affect tests, but it still changes how the repository
// behaves and therefore needs a contract.
func IsDocumentationOnly(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "docs/") || strings.HasPrefix(rel, "changes/") {
		return true
	}
	switch strings.ToLower(path.Ext(rel)) {
	case ".md", ".png", ".jpg", ".jpeg", ".gif", ".svg":
		return true
	}
	base := strings.ToLower(path.Base(rel))
	return base == "license" || strings.HasPrefix(base, "license.")
}

// NeedsContract reports whether a changeset must be authorised by a contract.
//
// There is no configuration for this: a change that is not pure documentation
// always needs a declaration.
func NeedsContract(root string, changed []string) bool {
	for _, abs := range changed {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return true // cannot reason about it, so require authorisation
		}
		if !IsDocumentationOnly(filepath.ToSlash(rel)) {
			return true
		}
	}
	return false
}

// IsTestPath reports whether a path is a test file in any supported language.
func IsTestPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	base := strings.ToLower(path.Base(rel))
	if strings.HasSuffix(base, "_test.go") {
		return true
	}
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	for _, part := range strings.Split(path.Dir(rel), "/") {
		if part == "__tests__" {
			return true
		}
	}
	return false
}

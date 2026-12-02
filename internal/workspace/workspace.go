// Package workspace describes a repository that contains more than one
// language module.
//
// Each module is a full assay root: it has its own contracts, policy and
// evidence. The workspace only decides which module a change belongs to and
// runs the per-module pipeline.
package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// APIVersion is the workspace document version.
	APIVersion = "assay.dev/v1alpha1"
	// Kind is the workspace document kind.
	Kind = "Workspace"
	// File is the workspace manifest at the repository root.
	File = "assay.workspace.yaml"
)

var (
	idRE    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	slugBad = regexp.MustCompile(`[^a-z0-9]+`)
)

// Workspace lists the modules of a repository.
type Workspace struct {
	APIVersion string   `yaml:"apiVersion" json:"apiVersion"`
	Kind       string   `yaml:"kind" json:"kind"`
	Modules    []Module `yaml:"modules" json:"modules"`
}

// Module is one language root.
type Module struct {
	ID       string `yaml:"id" json:"id"`
	Root     string `yaml:"root" json:"root"`
	Language string `yaml:"language" json:"language"`
}

// Load reads the workspace manifest. A missing file is (nil, nil), not an error.
func Load(root string) (*Workspace, error) {
	data, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var w Workspace
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&w); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if w.APIVersion != APIVersion || w.Kind != Kind {
		return nil, fmt.Errorf("%s: want apiVersion %s and kind %s", File, APIVersion, Kind)
	}
	if err := w.Validate(root); err != nil {
		return nil, err
	}
	return &w, nil
}

// Validate checks ids, roots and languages.
func (w *Workspace) Validate(root string) error {
	if len(w.Modules) == 0 {
		return fmt.Errorf("%s: no modules declared", File)
	}

	ids := map[string]bool{}
	var roots []string
	for i, m := range w.Modules {
		p := fmt.Sprintf("modules[%d]", i)
		if !idRE.MatchString(m.ID) {
			return fmt.Errorf("%s.id: %q must be kebab-case", p, m.ID)
		}
		if ids[m.ID] {
			return fmt.Errorf("%s.id: duplicate %q", p, m.ID)
		}
		ids[m.ID] = true

		rel := filepath.ToSlash(filepath.Clean(m.Root))
		if rel == "." || rel == "" || strings.HasPrefix(rel, "..") || filepath.IsAbs(m.Root) {
			return fmt.Errorf("%s.root: %q must be a relative path inside the workspace", p, m.Root)
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%s.root: %q does not exist", p, m.Root)
		}
		for _, other := range roots {
			if overlaps(rel, other) {
				return fmt.Errorf("%s.root: %q overlaps %q; nested modules are not supported", p, rel, other)
			}
		}
		roots = append(roots, rel)

		switch m.Language {
		case "go", "typescript":
		default:
			return fmt.Errorf("%s.language: %q must be go|typescript", p, m.Language)
		}
	}
	return nil
}

func overlaps(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// ModuleFor returns the module containing a repository-relative path.
func (w *Workspace) ModuleFor(rel string) (*Module, bool) {
	rel = filepath.ToSlash(filepath.Clean(rel))
	var best *Module
	for i := range w.Modules {
		root := filepath.ToSlash(filepath.Clean(w.Modules[i].Root))
		if rel == root || strings.HasPrefix(rel, root+"/") {
			if best == nil || len(root) > len(best.Root) {
				best = &w.Modules[i]
			}
		}
	}
	return best, best != nil
}

// Abs returns the module root as an absolute path.
func (w *Workspace) Abs(base string, m Module) string {
	return filepath.Join(base, filepath.FromSlash(m.Root))
}

// Discover finds module roots by repository markers.
//
// A directory with both go.mod and package.json is ambiguous and reported as an
// error: choosing for the user would be a guess.
func Discover(root string) ([]Module, error) {
	var mods []Module
	var ambiguous []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != root && skipDirs[d.Name()] {
			return fs.SkipDir
		}
		if path == root {
			return nil
		}

		hasGo := exists(path, "go.mod")
		hasTS := exists(path, "package.json")
		if !hasGo && !hasTS {
			return nil
		}

		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		lang := ""
		switch {
		case hasGo && hasTS:
			ambiguous = append(ambiguous, rel)
			return nil
		case hasGo:
			lang = "go"
		case hasTS:
			lang = "typescript"
		}
		mods = append(mods, Module{ID: Slug(rel), Root: rel, Language: lang})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(ambiguous) > 0 {
		return nil, fmt.Errorf("cannot choose a language for %s: the directory has both go.mod and package.json; declare the module in %s manually",
			strings.Join(ambiguous, ", "), File)
	}
	if len(mods) == 0 {
		return nil, fmt.Errorf("no module found below %s; a workspace module needs go.mod or package.json", root)
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].Root < mods[j].Root })
	return mods, nil
}

// Slug turns a repository-relative path into a module id.
func Slug(rel string) string {
	s := strings.ToLower(strings.ReplaceAll(rel, "/", "-"))
	s = slugBad.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true,
	"coverage": true, ".next": true, "out": true, ".git": true, ".assay": true,
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// ModuleByID returns a module by id.
func (w *Workspace) ModuleByID(id string) (*Module, bool) {
	for i := range w.Modules {
		if w.Modules[i].ID == id {
			return &w.Modules[i], true
		}
	}
	return nil, false
}

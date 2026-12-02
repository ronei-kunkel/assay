package workspace_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ronei-kunkel/assay/internal/workspace"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assay:obligation M10-O1
func TestDiscoverFindsModules(t *testing.T) {
	root := t.TempDir()
	write(t, root, "backend/go.mod", "module example.com/backend\n")
	write(t, root, "services/api/go.mod", "module example.com/api\n")
	write(t, root, "frontend/package.json", `{"name":"frontend"}`)
	write(t, root, "frontend/node_modules/dep/package.json", `{"name":"dep"}`)
	write(t, root, "docs/readme.md", "x")

	mods, err := workspace.Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 3 {
		t.Fatalf("want 3 modules, got %+v", mods)
	}
	byRoot := map[string]workspace.Module{}
	for _, m := range mods {
		byRoot[m.Root] = m
	}
	if m := byRoot["backend"]; m.ID != "backend" || m.Language != "go" {
		t.Fatalf("backend: %+v", m)
	}
	if m := byRoot["frontend"]; m.Language != "typescript" {
		t.Fatalf("frontend: %+v", m)
	}
	if m := byRoot["services/api"]; m.ID != "services-api" || m.Language != "go" {
		t.Fatalf("services/api: %+v", m)
	}
	if _, ok := byRoot["frontend/node_modules/dep"]; ok {
		t.Fatal("node_modules was scanned")
	}

	ws := &workspace.Workspace{APIVersion: workspace.APIVersion, Kind: workspace.Kind, Modules: mods}
	if err := ws.Validate(root); err != nil {
		t.Fatalf("discovered workspace is invalid: %v", err)
	}
}

// assay:obligation M10-O1
func TestValidateRejectsBrokenWorkspaces(t *testing.T) {
	root := t.TempDir()
	write(t, root, "backend/go.mod", "module x\n")
	write(t, root, "frontend/package.json", "{}")

	base := func() *workspace.Workspace {
		return &workspace.Workspace{
			APIVersion: workspace.APIVersion,
			Kind:       workspace.Kind,
			Modules: []workspace.Module{
				{ID: "backend", Root: "backend", Language: "go"},
				{ID: "frontend", Root: "frontend", Language: "typescript"},
			},
		}
	}

	if err := base().Validate(root); err != nil {
		t.Fatalf("valid workspace rejected: %v", err)
	}

	cases := map[string]func(*workspace.Workspace){
		"duplicate id": func(w *workspace.Workspace) { w.Modules[1].ID = "backend" },
		"bad id":       func(w *workspace.Workspace) { w.Modules[0].ID = "Backend!" },
		"absolute root": func(w *workspace.Workspace) {
			w.Modules[0].Root = "/tmp"
		},
		"escaping root": func(w *workspace.Workspace) { w.Modules[0].Root = "../x" },
		"missing root":  func(w *workspace.Workspace) { w.Modules[0].Root = "nope" },
		"bad language":  func(w *workspace.Workspace) { w.Modules[0].Language = "rust" },
		"nested roots": func(w *workspace.Workspace) {
			write(t, root, "backend/internal/go.mod", "module y\n")
			w.Modules = append(w.Modules, workspace.Module{ID: "inner", Root: "backend/internal", Language: "go"})
		},
	}
	for name, mutate := range cases {
		w := base()
		mutate(w)
		if err := w.Validate(root); err == nil {
			t.Fatalf("%s: invalid workspace accepted", name)
		}
	}
}

// assay:obligation M10-O2
func TestModuleFor(t *testing.T) {
	ws := &workspace.Workspace{Modules: []workspace.Module{
		{ID: "backend", Root: "backend"},
		{ID: "frontend", Root: "frontend"},
	}}
	if m, ok := ws.ModuleFor("backend/pkg/p.go"); !ok || m.ID != "backend" {
		t.Fatalf("backend path: %+v %v", m, ok)
	}
	if m, ok := ws.ModuleFor("frontend/src/a.ts"); !ok || m.ID != "frontend" {
		t.Fatalf("frontend path: %+v %v", m, ok)
	}
	if _, ok := ws.ModuleFor("README.md"); ok {
		t.Fatal("a root file was attributed to a module")
	}
	if _, ok := ws.ModuleFor("backendx/a.go"); ok {
		t.Fatal("a sibling prefix was attributed to backend")
	}
}

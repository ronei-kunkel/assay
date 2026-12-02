package yamlstore_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/yamlstore"
)

// assay:obligation M2-O7
func TestDocPreservesComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "contract.yaml")

	original := `# yaml-language-server: $schema=../.assay/schema.json
apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: chg-x
state: draft # lifecycle marker
decisions:
  - id: D1
    question: "keep this comment"
    chosen: ""
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := yamlstore.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := doc.Set("state", "in_review"); err != nil {
		t.Fatal(err)
	}
	if err := doc.SetInSequence("decisions", "id", "D1",
		yamlstore.Change{Key: "chosen", Value: "yes"},
		yamlstore.Change{Key: "answered_by", Value: "ronei"},
	); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)

	for _, want := range []string{
		"# yaml-language-server: $schema=../.assay/schema.json",
		"# lifecycle marker",
		"state: in_review",
		"answered_by: ronei",
		"keep this comment",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("output lost %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "state: draft") {
		t.Fatalf("state was not updated:\n%s", got)
	}
}

func TestAppendToSequence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "contract.yaml")
	if err := os.WriteFile(path, []byte("id: x\ndecisions:\n  - id: D1\n    question: q\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := yamlstore.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.AppendToSequence("decisions", map[string]any{
		"id": "D2", "question": "second?",
	}); err != nil {
		t.Fatal(err)
	}
	// Appending to a missing sequence must create it.
	if err := doc.AppendToSequence("notes", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	for _, want := range []string{"id: D1", "id: D2", "second?", "hello"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
}

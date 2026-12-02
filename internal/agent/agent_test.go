package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/agent"
)

// assay:obligation M11-O4
func TestSkillAndInstall(t *testing.T) {
	skill := agent.Skill()
	for _, want := range []string{"---", "name: Assay Change Workflow", "description:", "assay-managed skill", "assay next --json", "never", "obligation"} {
		if !strings.Contains(strings.ToLower(skill), strings.ToLower(want)) {
			t.Fatalf("skill is missing %q:\n%s", want, skill)
		}
	}

	root := t.TempDir()
	path, err := agent.Install(root, agent.OpenCode, false)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, ".opencode", "skills", "assay", "SKILL.md")
	if path != want {
		t.Fatalf("path: %s, want %s", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != skill {
		t.Fatal("installed content differs from the embedded skill")
	}

	// Idempotent.
	if _, err := agent.Install(root, agent.OpenCode, false); err != nil {
		t.Fatalf("second install: %v", err)
	}

	// A foreign file is never overwritten without force.
	if err := os.WriteFile(path, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Install(root, agent.OpenCode, false); err == nil {
		t.Fatal("a foreign skill file was overwritten")
	}
	if _, err := agent.Install(root, agent.OpenCode, true); err != nil {
		t.Fatalf("force install: %v", err)
	}

	// Cursor uses a different path and frontmatter.
	cursorPath, err := agent.Install(root, agent.Cursor, false)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(cursorPath) != "assay.mdc" || !strings.Contains(cursorPath, ".cursor") {
		t.Fatalf("cursor path: %s", cursorPath)
	}
	cursor, _ := os.ReadFile(cursorPath)
	if !strings.Contains(string(cursor), "description:") || !strings.Contains(string(cursor), "assay-managed skill") {
		t.Fatalf("cursor rule is incomplete:\n%s", cursor)
	}

	// The MCP snippet must describe a local stdio server.
	snippet := agent.MCPSnippet(agent.OpenCode, "/bin/assay")
	if !strings.Contains(snippet, `"type": "local"`) || !strings.Contains(snippet, "/bin/assay") {
		t.Fatalf("opencode snippet:\n%s", snippet)
	}
	claude := agent.MCPSnippet(agent.Claude, "/bin/assay")
	if !strings.Contains(claude, `"mcpServers"`) || !strings.Contains(claude, `"args": ["mcp"]`) {
		t.Fatalf("claude snippet:\n%s", claude)
	}
}

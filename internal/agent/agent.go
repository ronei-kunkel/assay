// Package agent installs the harness-facing skill and describes the MCP setup.
package agent

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed skill.md
var skillMD string

//go:embed cursor.mdc
var cursorMD string

const marker = "assay-managed skill"

// Harness identifiers accepted by the installer.
const (
	OpenCode = "opencode"
	Claude   = "claude"
	Cursor   = "cursor"
	Agents   = "agents"
)

// Harnesses lists the supported targets.
func Harnesses() []string { return []string{OpenCode, Claude, Cursor, Agents} }

// Skill returns the SKILL.md content for OpenCode, Claude and the .agents
// compatibility source.
func Skill() string { return skillMD }

// CursorRule returns the Cursor .mdc rule.
func CursorRule() string { return cursorMD }

// Instructions is the short text an MCP client can inject into the system
// prompt during initialize.
func Instructions() string {
	return "assay: run `next` before anything. Never write code before the contract is approved. " +
		"Every obligation needs a test annotated `// assay:obligation <id>`. " +
		"Product ambiguity goes to a human decision. Never bypass the gate."
}

// Target returns the repository-relative path for a harness.
func Target(harness string) (string, error) {
	switch harness {
	case OpenCode:
		return ".opencode/skills/assay/SKILL.md", nil
	case Claude:
		return ".claude/skills/assay/SKILL.md", nil
	case Agents:
		return ".agents/skills/assay/SKILL.md", nil
	case Cursor:
		return ".cursor/rules/assay.mdc", nil
	}
	return "", fmt.Errorf("unknown harness %q (want %s)", harness, strings.Join(Harnesses(), "|"))
}

// Content returns the file content for a harness.
func Content(harness string) (string, error) {
	switch harness {
	case OpenCode, Claude, Agents:
		return skillMD, nil
	case Cursor:
		return cursorMD, nil
	}
	return "", fmt.Errorf("unknown harness %q", harness)
}

// ConfigDir returns the harness's project directory, when it has one.
func ConfigDir(harness string) string {
	switch harness {
	case OpenCode:
		return ".opencode"
	case Claude:
		return ".claude"
	case Cursor:
		return ".cursor"
	case Agents:
		return ".agents"
	}
	return ""
}

// Install writes the skill for a harness under root.
//
// A file that does not carry the managed marker is treated as the user's and is
// never overwritten unless force is set.
func Install(root, harness string, force bool) (string, error) {
	rel, err := Target(harness)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := Write(path, harness, force); err != nil {
		return path, err
	}
	return path, nil
}

// Write writes the skill for a harness to an explicit path.
func Write(path, harness string, force bool) error {
	content, err := Content(harness)
	if err != nil {
		return err
	}
	if data, readErr := os.ReadFile(path); readErr == nil {
		if !force && !strings.Contains(string(data), marker) {
			return errors.New("refusing to overwrite an existing file that assay did not create; re-run with --force")
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// MCPSnippet returns the configuration an adopter pastes into the harness.
func MCPSnippet(harness, bin string) string {
	switch harness {
	case OpenCode:
		return fmt.Sprintf(`Add to opencode.jsonc:

{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "assay": {
        "type": "local",
        "command": [%q, "mcp"],
        "protocol": "legacy"
      }
    }
  }
}

or: opencode mcp add assay -- %s mcp`, bin, bin)

	case Claude:
		return fmt.Sprintf(`Add to .mcp.json:

{
  "mcpServers": {
    "assay": { "command": %q, "args": ["mcp"] }
  }
}`, bin)

	case Cursor:
		return fmt.Sprintf(`Add to .cursor/mcp.json:

{
  "mcpServers": {
    "assay": { "command": %q, "args": ["mcp"] }
  }
}`, bin)

	case Agents:
		return fmt.Sprintf(`Start the server from the repository root:

  %s mcp`, bin)
	}
	return ""
}

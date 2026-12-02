package cli

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/agent"
	"github.com/ronei-kunkel/assay/internal/mcp"
	"github.com/ronei-kunkel/assay/internal/version"
)

func (a *app) cmdMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(a.err)
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	server := &mcp.Server{
		In:           os.Stdin,
		Out:          os.Stdout,
		Version:      version.String(),
		Instructions: agent.Instructions(),
		Run: func(argv []string) (string, string, int) {
			var stdout, stderr bytes.Buffer
			code := Run(argv, &stdout, &stderr)
			return stdout.String(), stderr.String(), code
		},
	}
	if err := server.Serve(); err != nil {
		fmt.Fprintf(a.err, "assay mcp: %v\n", err)
		return ExitFindings
	}
	return ExitOK
}

func (a *app) cmdSkill(args []string) int {
	fs := flag.NewFlagSet("skill", flag.ContinueOnError)
	fs.SetOutput(a.err)
	out := fs.String("out", "", "write the skill to this path instead of stdout")
	harness := fs.String("harness", agent.OpenCode, "target harness: opencode|claude|cursor|agents")
	force := fs.Bool("force", false, "overwrite a file assay did not create")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if *out == "" {
		content, err := agent.Content(*harness)
		if err != nil {
			fmt.Fprintf(a.err, "assay skill: %v\n", err)
			return ExitUsage
		}
		fmt.Fprint(a.out, content)
		return ExitOK
	}

	path := *out
	if !filepath.IsAbs(path) {
		cwd, _ := os.Getwd()
		path = filepath.Join(cwd, path)
	}
	if err := agent.Write(path, *harness, *force); err != nil {
		fmt.Fprintf(a.err, "assay skill: %v\n", err)
		return ExitFindings
	}
	fmt.Fprintf(a.out, "wrote %s\n", path)
	fmt.Fprintf(a.out, "\n%s\n", agent.MCPSnippet(*harness, selfPath()))
	return ExitOK
}

// installAgentSkill writes the skill and prints the MCP setup for the harness.
func (a *app) installAgentSkill(harness string, force bool) int {
	path, err := agent.Install(a.root, harness, force)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	fmt.Fprintf(a.out, "\n  installed %s\n", relTo(a.root, path))
	if snippet := agent.MCPSnippet(harness, selfPath()); snippet != "" {
		fmt.Fprintf(a.out, "\n%s\n", strings.TrimRight(snippet, "\n"))
	}
	return ExitOK
}

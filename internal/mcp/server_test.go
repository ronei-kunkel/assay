package mcp_test

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/mcp"
)

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func serve(t *testing.T, requests []string, run mcp.Runner) []rpcResponse {
	t.Helper()
	if run == nil {
		run = func([]string) (string, string, int) { return "", "", 0 }
	}
	in := strings.NewReader(strings.Join(requests, "\n") + "\n")
	var out bytes.Buffer
	s := &mcp.Server{In: in, Out: &out, Version: "test", Instructions: "rules", Run: run}
	if err := s.Serve(); err != nil {
		t.Fatalf("serve: %v", err)
	}

	var responses []rpcResponse
	dec := json.NewDecoder(&out)
	for {
		var r rpcResponse
		if err := dec.Decode(&r); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode response: %v", err)
		}
		responses = append(responses, r)
	}
	return responses
}

// assay:obligation M11-O1
func TestInitializeAndToolsList(t *testing.T) {
	responses := serve(t, []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, nil)

	if len(responses) != 2 {
		t.Fatalf("want 2 responses, got %d: %+v", len(responses), responses)
	}

	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Instructions string         `json:"instructions"`
		Capabilities map[string]any `json:"capabilities"`
	}
	if err := json.Unmarshal(responses[0].Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != "2025-06-18" {
		t.Fatalf("protocol version: %q", init.ProtocolVersion)
	}
	if init.ServerInfo.Name != "assay" {
		t.Fatalf("server name: %q", init.ServerInfo.Name)
	}
	if init.Instructions == "" {
		t.Fatal("instructions were not advertised")
	}
	if _, ok := init.Capabilities["tools"]; !ok {
		t.Fatal("tools capability is missing")
	}

	var list struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(responses[1].Result, &list); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
		if len(tool.InputSchema) == 0 || tool.Description == "" {
			t.Fatalf("tool %q is incomplete", tool.Name)
		}
	}
	for _, want := range []string{"next", "validate", "select", "test", "contracts", "gate"} {
		if !names[want] {
			t.Fatalf("missing tool %q in %v", want, names)
		}
	}
}

// assay:obligation M11-O2
func TestToolsCall(t *testing.T) {
	var got []string
	run := func(args []string) (string, string, int) {
		got = args
		return `{"state":"approved"}`, "", 0
	}
	responses := serve(t, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"next","arguments":{"contract":"changes/chg-1.yaml"}}}`,
	}, run)

	if len(got) != 3 || got[0] != "next" || got[1] != "changes/chg-1.yaml" || got[2] != "--json" {
		t.Fatalf("argv: %v", got)
	}

	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(responses[0].Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatal("a successful command was marked as an error")
	}
	if len(result.Content) != 1 || result.Content[0].Type != "text" {
		t.Fatalf("content: %+v", result.Content)
	}
	if result.Content[0].Text != `{"state":"approved"}` {
		t.Fatalf("text: %q", result.Content[0].Text)
	}

	// A failing command is a tool error, not a protocol error.
	failed := serve(t, []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"test","arguments":{"base":"HEAD"}}}`,
	}, func([]string) (string, string, int) { return "", "suite is red", 1 })
	var failResult struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(failed[0].Result, &failResult); err != nil {
		t.Fatal(err)
	}
	if !failResult.IsError {
		t.Fatal("a failing command was not marked as an error")
	}
	if !strings.Contains(failResult.Content[0].Text, "suite is red") {
		t.Fatalf("stderr was not surfaced: %q", failResult.Content[0].Text)
	}

	// Invalid arguments are protocol errors.
	bad := serve(t, []string{
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"next","arguments":{"contract":"--json"}}}`,
	}, run)
	if bad[0].Error == nil || bad[0].Error.Code != -32602 {
		t.Fatalf("flag-like argument accepted: %+v", bad[0])
	}
}

// assay:obligation M11-O3
func TestReadOnlyToolSet(t *testing.T) {
	responses := serve(t, []string{`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`}, nil)
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(responses[0].Result, &list); err != nil {
		t.Fatal(err)
	}
	forbidden := map[string]bool{"approve": true, "decide": true, "raise": true, "state": true, "waive": true, "verify": true}
	for _, tool := range list.Tools {
		if forbidden[tool.Name] {
			t.Fatalf("a mutating tool was exposed: %q", tool.Name)
		}
	}
}

func TestProtocolErrors(t *testing.T) {
	responses := serve(t, []string{
		`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"nope"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
	}, nil)

	if len(responses) != 2 {
		t.Fatalf("a notification must not be answered; got %d responses", len(responses))
	}
	if responses[0].Error == nil || responses[0].Error.Code != -32601 {
		t.Fatalf("server/discover must be refused: %+v", responses[0])
	}
	if responses[1].Error == nil || responses[1].Error.Code != -32601 {
		t.Fatalf("unknown method must be refused: %+v", responses[1])
	}
}

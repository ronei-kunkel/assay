// Package mcp implements the Model Context Protocol server over stdio.
//
// It exposes the read side of the workflow: what is legal, what is selected,
// whether tests pass and whether the gate blocks. It deliberately exposes no
// tool that approves, decides or advances state.
package mcp

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const (
	jsonrpcVersion  = "2.0"
	defaultProtocol = "2025-11-25"
)

// supportedProtocols are the classic handshake revisions. A client asking for
// anything else is answered with the default, and a client probing a newer
// revision (server/discover) receives -32601 so it falls back.
var supportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
	"2025-11-25": true,
}

// Runner executes a CLI command in-process.
type Runner func(args []string) (stdout, stderr string, code int)

// Server speaks JSON-RPC 2.0 over a stream.
type Server struct {
	In           io.Reader
	Out          io.Writer
	Version      string
	Instructions string
	Run          Runner
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve reads requests until EOF.
func (s *Server) Serve() error {
	dec := json.NewDecoder(s.In)
	enc := json.NewEncoder(s.Out)

	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		resp := s.handle(raw)
		if resp == nil {
			continue
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
}

func (s *Server) handle(raw json.RawMessage) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{JSONRPC: jsonrpcVersion, Error: &rpcError{Code: -32700, Message: "parse error"}}
	}

	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.Method == "" {
		if notification {
			return nil
		}
		return errResponse(req.ID, -32600, "invalid request")
	}

	switch req.Method {
	case "initialize":
		return s.initialize(req)
	case "notifications/initialized", "initialized":
		return nil
	case "ping":
		return &rpcResponse{JSONRPC: jsonrpcVersion, ID: req.ID, Result: struct{}{}}
	case "tools/list":
		return s.listTools(req)
	case "tools/call":
		return s.callTool(req)
	case "server/discover":
		// Newer revisions probe with this method. Refusing it makes the client
		// fall back to the classic handshake; `protocol: legacy` skips the probe.
		return errResponse(req.ID, -32601, "server/discover is not supported; use protocol: legacy")
	default:
		if notification {
			return nil
		}
		return errResponse(req.ID, -32601, "method not found: "+req.Method)
	}
}

func (s *Server) initialize(req rpcRequest) *rpcResponse {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(req.Params, &p)

	version := defaultProtocol
	if supportedProtocols[p.ProtocolVersion] {
		version = p.ProtocolVersion
	}

	result := map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    "assay",
			"version": s.Version,
		},
	}
	if s.Instructions != "" {
		result["instructions"] = s.Instructions
	}
	return &rpcResponse{JSONRPC: jsonrpcVersion, ID: req.ID, Result: result}
}

func (s *Server) listTools(req rpcRequest) *rpcResponse {
	return &rpcResponse{
		JSONRPC: jsonrpcVersion,
		ID:      req.ID,
		Result:  map[string]any{"tools": tools()},
	}
}

func (s *Server) callTool(req rpcRequest) *rpcResponse {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
		return errResponse(req.ID, -32602, "invalid tools/call parameters")
	}

	spec, ok := findTool(p.Name)
	if !ok {
		return errResponse(req.ID, -32602, "unknown tool: "+p.Name)
	}

	args, err := spec.args(p.Arguments)
	if err != nil {
		return errResponse(req.ID, -32602, p.Name+": "+err.Error())
	}

	stdout, stderr, code := s.Run(args)
	text := strings.TrimRight(stdout, "\n")
	if code != 0 {
		if detail := strings.TrimRight(stderr, "\n"); detail != "" {
			if text != "" {
				text += "\n"
			}
			text += detail
		}
	}
	if text == "" {
		text = "(no output)"
	}

	return &rpcResponse{
		JSONRPC: jsonrpcVersion,
		ID:      req.ID,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": code != 0,
		},
	}
}

func errResponse(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Error:   &rpcError{Code: code, Message: message},
	}
}

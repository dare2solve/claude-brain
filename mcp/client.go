// Package mcp provides a minimal Model Context Protocol (MCP) client.
//
// It launches a subprocess (the MCP server) and communicates over stdio using
// JSON-RPC 2.0 as described in the MCP specification.
//
// Usage:
//
//	c, err := mcp.NewClient(mcp.Config{Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"}})
//	tools, err := c.ListTools()
//	result, err := c.CallTool("read_file", map[string]any{"path": "/tmp/hello.txt"})
//	c.Close()
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
)

// Config holds the configuration for an MCP server subprocess.
type Config struct {
	// Command is the executable to run (e.g. "npx", "python", "/usr/local/bin/mcp-server").
	Command string
	// Args are the command-line arguments passed to Command.
	Args []string
	// Env is a list of "KEY=VALUE" pairs added to the server's environment.
	// If nil, the current process environment is inherited.
	Env []string
}

// ToolInfo describes a tool exposed by an MCP server.
type ToolInfo struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Client manages a long-running MCP server subprocess and exposes JSON-RPC methods.
type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Scanner

	mu      sync.Mutex
	nextID  atomic.Int64
	pending map[int64]chan *jsonRPCResponse
}

// NewClient starts the MCP server subprocess and performs the initialize handshake.
func NewClient(cfg Config) (*Client, error) {
	cmd := exec.Command(cfg.Command, cfg.Args...)
	if len(cfg.Env) > 0 {
		cmd.Env = cfg.Env
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: stdin pipe: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("mcp: start %q: %w", cfg.Command, err)
	}

	c := &Client{
		cmd:     cmd,
		stdin:   stdin,
		stdout:  bufio.NewScanner(stdoutPipe),
		pending: make(map[int64]chan *jsonRPCResponse),
	}

	go c.readLoop()

	// MCP initialize handshake
	if _, err := c.call("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "open-multi-agent", "version": "1.0"},
	}); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("mcp: initialize: %w", err)
	}

	// Send initialized notification (no response expected)
	_ = c.notify("notifications/initialized", nil)

	return c, nil
}

// ListTools calls tools/list and returns the available tool descriptors.
func (c *Client) ListTools() ([]ToolInfo, error) {
	result, err := c.call("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}

	raw, _ := json.Marshal(result)
	var resp struct {
		Tools []ToolInfo `json:"tools"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("mcp: parse tools/list response: %w", err)
	}
	return resp.Tools, nil
}

// CallTool calls tools/call with the given name and arguments.
// It returns the text content of the first text block in the response.
func (c *Client) CallTool(name string, args map[string]any) (string, error) {
	result, err := c.call("tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return "", err
	}

	raw, _ := json.Marshal(result)
	var resp struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return string(raw), nil
	}
	if resp.IsError {
		for _, c := range resp.Content {
			if c.Type == "text" && c.Text != "" {
				return "", fmt.Errorf("mcp tool error: %s", c.Text)
			}
		}
		return "", fmt.Errorf("mcp: tool %q returned an error", name)
	}
	for _, c := range resp.Content {
		if c.Type == "text" {
			return c.Text, nil
		}
	}
	return string(raw), nil
}

// Close terminates the subprocess and releases resources.
func (c *Client) Close() error {
	_ = c.stdin.Close()
	return c.cmd.Wait()
}

// ---------------------------------------------------------------------------
// JSON-RPC 2.0 internals
// ---------------------------------------------------------------------------

type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) call(method string, params any) (any, error) {
	id := c.nextID.Add(1)
	ch := make(chan *jsonRPCResponse, 1)

	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()

	req := jsonRPCRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params}
	if err := c.send(req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}

	resp := <-ch
	if resp.Error != nil {
		return nil, fmt.Errorf("mcp rpc error %d: %s", resp.Error.Code, resp.Error.Message)
	}

	var result any
	if len(resp.Result) > 0 {
		_ = json.Unmarshal(resp.Result, &result)
	}
	return result, nil
}

func (c *Client) notify(method string, params any) error {
	req := jsonRPCRequest{JSONRPC: "2.0", Method: method, Params: params}
	return c.send(req)
}

func (c *Client) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("mcp: marshal: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = fmt.Fprintf(c.stdin, "%s\n", b)
	return err
}

func (c *Client) readLoop() {
	for c.stdout.Scan() {
		line := c.stdout.Bytes()
		var resp jsonRPCResponse
		if err := json.Unmarshal(line, &resp); err != nil || resp.ID == nil {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[*resp.ID]
		if ok {
			delete(c.pending, *resp.ID)
		}
		c.mu.Unlock()
		if ok {
			ch <- &resp
		}
	}
}

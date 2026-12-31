// Package mcp serves Kairo's tools to an engine over a private unix socket.
// The engine starts `kairo mcp <socket>`, which only passes bytes along, so
// tools run inside the Kairo process with its policy and approvals.
package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"sync"
)

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type Result struct {
	Text    string
	Image   []byte
	IsError bool
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// Serve listens on path until the returned function is called; that function
// waits for a running tool call to end. Calls run one at a time, in order.
func Serve(ctx context.Context, path string, tools []Tool, call func(ctx context.Context, name string, in map[string]any) Result) (func(), error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	var one sync.Mutex
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				serve(ctx, conn, tools, func(ctx context.Context, name string, in map[string]any) Result {
					one.Lock()
					defer one.Unlock()
					if ctx.Err() != nil {
						return Result{Text: "stopped", IsError: true}
					}
					return call(ctx, name, in)
				})
			}()
		}
	}()
	return func() {
		cancel()
		ln.Close()
		wg.Wait()
	}, nil
}

func serve(parent context.Context, conn net.Conn, tools []Tool, call func(ctx context.Context, name string, in map[string]any) Result) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	requests := make(chan request, 64)
	go func() {
		defer cancel()
		defer close(requests)
		dec := json.NewDecoder(conn)
		for {
			var r request
			if dec.Decode(&r) != nil {
				return
			}
			select {
			case requests <- r:
			case <-ctx.Done():
				return
			}
		}
	}()
	enc := json.NewEncoder(conn)
	for r := range requests {
		if len(r.ID) == 0 {
			continue
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": r.ID}
		switch r.Method {
		case "initialize":
			var p struct {
				Version string `json:"protocolVersion"`
			}
			json.Unmarshal(r.Params, &p)
			reply["result"] = map[string]any{
				"protocolVersion": p.Version,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "kairo", "version": "1"},
			}
		case "ping":
			reply["result"] = map[string]any{}
		case "tools/list":
			reply["result"] = map[string]any{"tools": tools}
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			json.Unmarshal(r.Params, &p)
			res := call(ctx, p.Name, p.Arguments)
			content := []map[string]any{{"type": "text", "text": res.Text}}
			if res.Image != nil {
				content = append(content, map[string]any{"type": "image", "data": res.Image, "mimeType": "image/png"})
			}
			reply["result"] = map[string]any{"content": content, "isError": res.IsError}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		if enc.Encode(reply) != nil {
			return
		}
	}
}

// Bridge connects this process's stdin and stdout to a Serve socket.
func Bridge(path string) error {
	conn, err := net.Dial("unix", path)
	if err != nil {
		return err
	}
	defer conn.Close()
	go func() {
		io.Copy(conn, os.Stdin)
		conn.Close()
	}()
	io.Copy(os.Stdout, conn)
	return nil
}

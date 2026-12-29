// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package mcprun

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/code2rich/rigdepot/internal/brand"
)

// StartTimeout bounds how long Serve and Call wait for one server to start and list its tools.
const StartTimeout = 30 * time.Second

// upstream is one server behind the single entry.
type upstream struct {
	s     Server
	cl    *client
	tools []map[string]any // as offered: renamed and described
	// unavailable is why the server cannot be used, for the AI; its tools are stand-ins then.
	unavailable string
}

// proxy is the single entry: every native server behind one MCP server.
type proxy struct {
	o     Options
	out   *lineWriter
	start sync.Once
	ready chan struct{}
	ups   []*upstream
	// route is the offered name of every tool → its server and its own name.
	route map[string]routed
	// hidden is the name a tool the AI is not given would have been offered under → why
	// (a *HiddenError), for the tools of the servers in ups; guarded is the code of every
	// server none of whose tools is given → its server, which is not started.
	hidden  map[string]error
	guarded map[string]Server
	local   []LocalTool
	name    string

	mu       sync.Mutex
	inflight map[string]context.CancelFunc // by request id
	wg       sync.WaitGroup
}

type routed struct {
	up   *upstream
	name string
}

// Serve is the single entry (rgd mcp serve): one MCP server on o's streams that offers the tools
// of every server of servers not delivered on demand, each named ToolName(code, tool), and
// passes every call on to its server. The tools of a server bound to an environment are only
// the ones the AI is given (Server.Hidden): the others are neither listed nor called, and a
// server none of whose tools is given is not started. The servers are started when the AI tool initializes the
// session, all at once; one that cannot start (a missing secret above all) offers stand-in
// tools that answer with why. Serve returns when the tool closes its input.
func Serve(ctx context.Context, servers []Server, o Options) error {
	return serve(ctx, servers, nil, brand.MCPEntry, o)
}

// LocalTool is a first-party MCP tool implemented by the caller.
type LocalTool struct {
	Name, Description string
	InputSchema       map[string]any
	ReadOnly          bool
	Call              func(context.Context, json.RawMessage) (any, error)
}

// ServeLocal offers only the given tools, using the same stdio transport as the proxy.
func ServeLocal(ctx context.Context, name string, tools []LocalTool, o Options) error {
	return serve(ctx, nil, tools, name, o)
}

func serve(ctx context.Context, servers []Server, tools []LocalTool, name string, o Options) error {
	o = o.shared()
	p := &proxy{o: o, out: &lineWriter{w: o.Stdout}, ready: make(chan struct{}), route: map[string]routed{},
		hidden: map[string]error{}, guarded: map[string]Server{}, inflight: map[string]context.CancelFunc{},
		local: tools, name: name}
	for _, s := range servers {
		switch {
		case s.OnDemand:
		case s.HidesAll():
			p.guarded[s.Code] = s
			fmt.Fprintln(o.Stderr, s.allHidden())
		default:
			p.ups = append(p.ups, &upstream{s: s})
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := readLines(o.Stdin, func(line []byte) { p.handle(ctx, line) })
	if len(tools) == 0 {
		// A server that does not answer must not keep this program running once the tool is
		// gone. Local tools are not cut short: they end by themselves, and may be writing.
		defer time.AfterFunc(closeGrace, cancel).Stop()
	}
	p.wg.Wait()
	p.start.Do(func() { close(p.ready) }) // nothing was started
	<-p.ready
	for _, u := range p.ups {
		if u.cl != nil {
			u.cl.close()
		}
	}
	return err
}

func (p *proxy) handle(ctx context.Context, line []byte) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		p.out.write(errorResponse(nil, codeParseError, "not JSON"))
		return
	}
	switch {
	case m.isNotification():
		if m.Method == "notifications/cancelled" {
			var c struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(m.Params, &c) == nil {
				p.mu.Lock()
				if cancel := p.inflight[string(c.RequestID)]; cancel != nil {
					cancel()
				}
				p.mu.Unlock()
			}
		}
		return
	case !m.isRequest():
		return
	}
	switch m.Method {
	case "initialize":
		p.startAll(ctx)
		p.out.write(response(m.ID, initializeResult(m.Params, p.name, p.o.Version, "")))
	case "ping":
		p.out.write(response(m.ID, struct{}{}))
	case "tools/list", "tools/call":
		rctx, cancel := context.WithCancel(ctx)
		p.mu.Lock()
		p.inflight[string(m.ID)] = cancel
		p.mu.Unlock()
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			defer func() {
				p.mu.Lock()
				delete(p.inflight, string(m.ID))
				p.mu.Unlock()
				cancel()
			}()
			p.startAll(ctx)
			select {
			case <-p.ready:
			case <-rctx.Done():
				return
			}
			if m.Method == "tools/list" {
				p.out.write(response(m.ID, map[string]any{"tools": p.tools()}))
				return
			}
			p.out.write(p.call(rctx, m))
		}()
	default:
		p.out.write(errorResponse(m.ID, codeMethodNotFound, "not supported by the single entry"))
	}
}

// startAll starts every server once, in parallel, and closes ready when all are up or given up.
func (p *proxy) startAll(ctx context.Context) {
	p.start.Do(func() {
		go func() {
			var wg sync.WaitGroup
			for _, u := range p.ups {
				wg.Add(1)
				go func() {
					defer wg.Done()
					p.startOne(ctx, u)
				}()
			}
			wg.Wait()
			p.names()
			close(p.ready)
		}()
	})
}

func (p *proxy) startOne(ctx context.Context, u *upstream) {
	fail := func(err error) {
		u.unavailable = p.o.explain(err)
		fmt.Fprintln(p.o.Stderr, u.s.Code+": "+u.unavailable)
	}
	secrets, err := p.o.secretsFor(u.s)
	if err != nil {
		fail(err)
		return
	}
	defer wipe(secrets)
	sctx, cancel := context.WithTimeout(ctx, StartTimeout)
	defer cancel()
	c, err := connect(sctx, u.s, secrets, p.o.Stderr, p.o.http())
	if err != nil {
		fail(err)
		return
	}
	cl := newClient(c)
	if err := cl.initialize(sctx, p.o.Version); err != nil {
		cl.close()
		fail(fmt.Errorf("the MCP server %s did not start: %w", u.s.Code, err))
		return
	}
	tools, err := cl.listTools(sctx)
	if err != nil {
		cl.close()
		fail(fmt.Errorf("the MCP server %s did not list its tools: %w", u.s.Code, err))
		return
	}
	u.cl, u.tools = cl, tools
}

// names gives every tool its offered name, once all servers are up. Two tools that would get
// the same name (after the replacement of characters, or after cutting) are told apart by the
// digest of their full names.
func (p *proxy) names() {
	for _, u := range p.ups {
		for _, t := range u.s.Tools {
			if err := u.s.hiddenError(t.Name); err != nil {
				p.hidden[ToolName(u.s.Code, t.Name)] = err
			}
		}
		if u.cl == nil {
			given := u.s
			given.Tools = slices.DeleteFunc(slices.Clone(u.s.Tools), func(t Tool) bool { return u.s.Hidden(t.Name) != "" })
			u.tools = standInTools(given, func(t string) string { return ToolName(u.s.Code, t) }, u.unavailable)
			for _, t := range u.tools {
				p.route[t["name"].(string)] = routed{up: u}
			}
			continue
		}
		offered := make([]map[string]any, 0, len(u.tools))
		for _, t := range u.tools {
			orig, _ := t["name"].(string)
			if orig == "" {
				continue
			}
			name := ToolName(u.s.Code, orig)
			if err := u.s.hiddenError(orig); err != nil {
				p.hidden[name] = err
				continue
			}
			if _, taken := p.route[name]; taken {
				sum := sha256.Sum256([]byte(u.s.Code + Separator + orig))
				suffix := "_" + hex.EncodeToString(sum[:])[:hashLen]
				name = name[:min(len(name), MaxToolName-len(suffix))] + suffix
			}
			if _, taken := p.route[name]; taken {
				fmt.Fprintf(p.o.Stderr, "%s: the tool %q is left out: its name is taken\n", u.s.Code, orig)
				continue
			}
			p.route[name] = routed{up: u, name: orig}
			c := make(map[string]any, len(t))
			for k, v := range t {
				c[k] = v
			}
			c["name"] = name
			if d, _ := t["description"].(string); u.s.Name != "" {
				c["description"] = u.s.Name + ": " + d
			}
			offered = append(offered, c)
		}
		u.tools = offered
	}
}

func (p *proxy) tools() []map[string]any {
	out := []map[string]any{}
	for _, t := range p.local {
		out = append(out, map[string]any{
			"name": t.Name, "description": t.Description, "inputSchema": t.InputSchema,
			"annotations": map[string]bool{"readOnlyHint": t.ReadOnly, "destructiveHint": false, "openWorldHint": true},
		})
	}
	for _, u := range p.ups {
		out = append(out, u.tools...)
	}
	return out
}

// call passes a tools/call on to the server of the tool.
func (p *proxy) call(ctx context.Context, m message) []byte {
	var params map[string]json.RawMessage
	if err := json.Unmarshal(m.Params, &params); err != nil {
		return errorResponse(m.ID, codeInvalidParams, "the parameters are not an object")
	}
	var name string
	json.Unmarshal(params["name"], &name)
	for _, t := range p.local {
		if t.Name != name {
			continue
		}
		value, err := t.Call(ctx, orEmpty(params["arguments"]))
		if err != nil {
			return response(m.ID, toolError(err.Error()))
		}
		data, err := json.Marshal(value)
		if err != nil {
			return errorResponse(m.ID, codeInternal, "could not encode tool result")
		}
		return response(m.ID, map[string]any{"content": []map[string]string{{"type": "text", "text": string(data)}}, "structuredContent": value})
	}
	r, ok := p.route[name]
	switch {
	case !ok && p.refused(name) != nil:
		return response(m.ID, toolError(p.refused(name).Error()))
	case !ok:
		return errorResponse(m.ID, codeInvalidParams, fmt.Sprintf("unknown tool %q", name))
	case r.up.cl == nil:
		return response(m.ID, toolError(r.up.unavailable))
	}
	fwd := map[string]any{"name": r.name, "arguments": orEmpty(params["arguments"])}
	if meta := params["_meta"]; len(meta) > 0 {
		fwd["_meta"] = meta
	}
	raw, err := r.up.cl.call(ctx, "tools/call", fwd)
	var rerr *rpcError
	switch {
	case errors.As(err, &rerr):
		return errorResponse(m.ID, rerr.Code, rerr.Message)
	case errors.Is(err, context.Canceled):
		return errorResponse(m.ID, codeServer, "cancelled")
	case err != nil:
		return response(m.ID, toolError(fmt.Sprintf("the MCP server %s: %v", r.up.s.Code, err)))
	}
	data, _ := json.Marshal(message{JSONRPC: "2.0", ID: m.ID, Result: raw})
	return data
}

// refused returns why a tool the AI asked for by a name that is not offered is not given, or nil
// when no tool the AI is not given has that name.
func (p *proxy) refused(name string) error {
	if err := p.hidden[name]; err != nil {
		return err
	}
	if code, _, ok := strings.Cut(name, Separator); ok {
		if s, ok := p.guarded[code]; ok {
			return s.allHidden()
		}
	}
	return nil
}

func orEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}

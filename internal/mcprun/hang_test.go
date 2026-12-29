// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package mcprun

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A redirect to another host, or from https to http, is not followed: nothing of the request,
// the secrets in its headers least of all, reaches the other address.
func TestRedirectsKeepTheSecrets(t *testing.T) {
	for _, transport := range []string{HTTP, SSE} {
		var mu sync.Mutex
		var leaked []http.Header
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			leaked = append(leaked, r.Header.Clone())
			mu.Unlock()
		}))
		defer plain.Close()
		for name, to := range map[string]string{
			"another host":  strings.Replace(plain.URL, "127.0.0.1", "localhost", 1),
			"https to http": plain.URL,
		} {
			secure := httptest.NewTLSServer(http.RedirectHandler(to, http.StatusTemporaryRedirect))
			s := Server{Schema: 1, Code: "jira", Transport: transport, URL: secure.URL + "/mcp", Headers: map[string]Value{
				"Authorization": {Literal: "Bearer ", Secret: "TOKEN"}, "X-Api-Key": {Secret: "TOKEN"}}}
			o, _, _ := opts("", secretsOf(map[string]string{"TOKEN": marker}))
			o.HTTP = secure.Client()
			_, err := Call(context.Background(), s, "echo", nil, o)
			if err == nil || !strings.Contains(err.Error(), "redirects to another address") {
				t.Errorf("%s, %s: err = %v", transport, name, err)
			}
			secure.Close()
		}
		mu.Lock()
		if len(leaked) > 0 {
			t.Errorf("%s: requests reached the other address: %v", transport, leaked)
		}
		mu.Unlock()
	}
}

// A redirect on the same host, such as to the address with a slash at its end, still works.
func TestRedirectOnTheSameHost(t *testing.T) {
	f := newFakeHTTP(t, false)
	fake := f.srv.Config.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			http.Redirect(w, r, "/mcp/", http.StatusTemporaryRedirect)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer srv.Close()
	o, _, _ := opts("", nil)
	raw, err := Call(context.Background(), Server{Schema: 1, Code: "x", Transport: HTTP, URL: srv.URL + "/mcp"},
		"echo", json.RawMessage(`{"a":"b"}`), o)
	if err != nil || !strings.Contains(string(raw), `\"a\":\"b\"`) {
		t.Errorf("%s, %v", raw, err)
	}
}

// newHanging is an MCP server that accepts requests of the method hang and never answers them;
// the others are answered by a fakeHTTP.
func newHanging(t *testing.T, hang string) *httptest.Server {
	fake := newFakeHTTP(t, false).srv.Config.Handler
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"method":"`+hang+`"`) {
			select {
			case <-stop:
			case <-r.Context().Done():
			}
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { close(stop); srv.Close() })
	return srv
}

func returnsSoon(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Errorf("%s: still running", what)
	}
}

// When the AI tool closes its input, Run and Serve return, even with a server that never
// answers the handshake or a call.
func TestReturnsThoughTheServerHangs(t *testing.T) {
	defer func(d time.Duration) { closeGrace = d }(closeGrace)
	closeGrace = 200 * time.Millisecond
	for _, hang := range []string{"initialize", "notifications/initialized", "tools/call"} {
		s := Server{Schema: 1, Code: "x", Transport: HTTP, URL: newHanging(t, hang).URL}
		o, _, _ := opts(session(callLine(1, "echo", `{}`)), nil)
		returnsSoon(t, "run, "+hang, func() { Run(context.Background(), s, o) })
		o, _, _ = opts(session(callLine(1, ToolName("x", "echo"), `{}`)), nil)
		returnsSoon(t, "serve, "+hang, func() { Serve(context.Background(), []Server{s}, o) })
	}
}

// Run also returns when its context ends while the tool's input stays open.
func TestRunEndsWithItsContext(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	o, _, _ := opts("", nil)
	o.Stdin = r
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	s := Server{Schema: 1, Code: "x", Transport: HTTP, URL: newFakeHTTP(t, false).srv.URL}
	returnsSoon(t, "run", func() { Run(ctx, s, o) })
}

// An answer that comes shortly after the tool closed its input is still passed on.
func TestLateAnswerIsPassedOn(t *testing.T) {
	fake := newFakeHTTP(t, false).srv.Config.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		fake.ServeHTTP(w, r)
	}))
	defer srv.Close()
	o, out, _ := opts(session(callLine(1, "echo", `{"a":"b"}`)), nil)
	if err := Run(context.Background(), Server{Schema: 1, Code: "x", Transport: HTTP, URL: srv.URL}, o); err != nil {
		t.Fatal(err)
	}
	if v, _ := text(t, answers(t, out.String())["1"]); v != `{"a":"b"}` {
		t.Errorf("echo %q", v)
	}
}

// A server that accepts the connection and never answers does not hold up starting beyond the
// time given: the other servers of the single entry wait for it.
func TestStartingEndsWithItsTime(t *testing.T) {
	for _, transport := range []string{HTTP, SSE} {
		stop := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			select {
			case <-stop:
			case <-r.Context().Done():
			}
		}))
		returnsSoon(t, transport, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			c, err := connect(ctx, Server{Transport: transport, URL: srv.URL}, nil, io.Discard, http.DefaultClient)
			if err != nil {
				return
			}
			cl := newClient(c)
			defer cl.close()
			if err := cl.initialize(ctx, "1"); err == nil {
				t.Errorf("%s: initialized", transport)
			}
		})
		close(stop)
		srv.Close()
	}
}

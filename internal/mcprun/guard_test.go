// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package mcprun

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/code2rich/rigdepot/ext/resource"
)

// testDBTools are what the repository says about the fake server's tools when it stands for a
// test database: echo takes the statement, fail writes, env is not marked, dot.name is not
// listed.
var testDBTools = []Tool{{Name: "echo", Statement: "sql"}, {Name: "env"}, {Name: "fail", Writes: true}}

// bound is the fake stdio server named code, bound to the environment env of the tier.
func bound(code, env string, tier resource.Tier, tools []Tool) Server {
	s := fakeStdio(code, nil)
	s.Environment, s.Tier, s.Tools = env, tier, tools
	return s
}

func TestHidden(t *testing.T) {
	cases := []struct {
		env  string
		tier resource.Tier
		tool string
		want Hidden
	}{
		// Not bound, or bound to a dev environment: everything, listed by the repository or not.
		{"", "", "fail", ""},
		{"", "", "dot.name", ""},
		{"shop-dev", resource.TierDev, "fail", ""},
		{"shop-dev", resource.TierDev, "dot.name", ""},
		// Test: only a tool with a statement and without writes.
		{"shop-test", resource.TierTest, "echo", ""},
		{"shop-test", resource.TierTest, "fail", HiddenWrites},
		{"shop-test", resource.TierTest, "env", HiddenUnmarked},
		{"shop-test", resource.TierTest, "dot.name", HiddenUnmarked},
		// Staging, production, a tier not known, a bound server whose tier was not written: none.
		{"shop-staging", resource.TierStaging, "echo", HiddenTier},
		{"shop-prod", resource.TierProd, "echo", HiddenTier},
		{"shop-uat", "uat", "echo", HiddenTier},
		{"shop-test", "", "echo", HiddenTier},
	}
	for _, c := range cases {
		s := Server{Code: "shop-db", Environment: c.env, Tier: c.tier, Tools: testDBTools}
		if got := s.Hidden(c.tool); got != c.want {
			t.Errorf("%s (%q) %s: Hidden = %q, want %q", c.env, c.tier, c.tool, got, c.want)
		}
	}
	// A tool listed twice is given only when every entry would give it.
	twice := Server{Environment: "shop-test", Tier: resource.TierTest, Tools: []Tool{{Name: "q", Statement: "sql"}, {Name: "q", Statement: "sql", Writes: true}}}
	if got := twice.Hidden("q"); got != HiddenWrites {
		t.Errorf("listed twice, once as writing: %q", got)
	}
}

func TestHidesAll(t *testing.T) {
	cases := []struct {
		s    Server
		want bool
	}{
		{Server{}, false},
		{Server{Environment: "shop-dev", Tier: resource.TierDev}, false},
		{Server{Environment: "shop-test", Tier: resource.TierTest, Tools: testDBTools}, false},
		{Server{Environment: "shop-test", Tier: resource.TierTest, Tools: []Tool{{Name: "env"}, {Name: "fail", Writes: true}}}, true},
		{Server{Environment: "shop-test", Tier: resource.TierTest}, true},
		{Server{Environment: "shop-staging", Tier: resource.TierStaging, Tools: testDBTools}, true},
		{Server{Environment: "shop-prod", Tier: resource.TierProd, Tools: testDBTools}, true},
	}
	for _, c := range cases {
		if got := c.s.HidesAll(); got != c.want {
			t.Errorf("%s (%q) %v: HidesAll = %v", c.s.Environment, c.s.Tier, c.s.Tools, got)
		}
	}
}

// The single entry gives the AI only the tools of a server bound to an environment that its tier
// allows, on tools/list and on tools/call: a tool it does not list cannot be called by its name
// either, and the AI is told why. A server none of whose tools is given is not started, so its
// missing secret is not even asked for. Servers that are not bound, or bound to a dev
// environment, are as before.
func TestServeHidesToolsByTier(t *testing.T) {
	prod := bound("shop-prod-db", "shop-prod", resource.TierProd, testDBTools)
	prod.Command = filepath.Join(t.TempDir(), "not-there")
	prod.Env = map[string]Value{"PASSWORD": {Secret: "SHOP_PROD_DB"}}
	servers := []Server{
		fakeStdio("jira", nil),
		bound("shop-dev-db", "shop-dev", resource.TierDev, testDBTools),
		bound("shop-db", "shop-test", resource.TierTest, testDBTools),
		bound("shop-stg-db", "shop-staging", resource.TierStaging, testDBTools),
		prod,
		// Test, and nothing the repository lists is given.
		bound("shop-cache", "shop-test", resource.TierTest, []Tool{{Name: "echo"}}),
	}
	o, out, errOut := opts(session(
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		callLine(2, "shop-db__echo", `{"sql":"SELECT 1"}`),
		callLine(3, "shop-db__fail", `{}`),
		callLine(4, "shop-db__env", `{"name":"PATH"}`),
		callLine(5, "shop-db__dot_name", `{}`),
		callLine(6, "shop-stg-db__echo", `{"sql":"SELECT 1"}`),
		callLine(7, "shop-prod-db__echo", `{"sql":"SELECT 1"}`),
		callLine(8, "shop-cache__echo", `{}`),
		callLine(9, "shop-dev-db__fail", `{}`),
		callLine(10, "shop-db__nope", `{}`),
	), secretsOf(nil))
	done := make(chan error)
	go func() { done <- Serve(context.Background(), servers, o) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("serve did not end")
	}
	got := answers(t, out.String())
	var list struct {
		Tools []struct{ Name string } `json:"tools"`
	}
	json.Unmarshal(got["1"].Result, &list)
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	want := []string{
		"jira__dot_name", "jira__echo", "jira__env", "jira__fail",
		"shop-db__echo",
		"shop-dev-db__dot_name", "shop-dev-db__echo", "shop-dev-db__env", "shop-dev-db__fail",
	}
	if !slices.Equal(names, want) {
		t.Errorf("tools: %v\nwant %v", names, want)
	}
	if v, isErr := text(t, got["2"]); isErr || v != `{"sql":"SELECT 1"}` {
		t.Errorf("the tool that is given: %q", v)
	}
	refused := map[string][]string{
		"3": {"shop-db", "shop-test", `"fail"`, "writes"},
		"4": {"shop-db", `"env"`, "not marked"},
		"5": {"shop-db", `"dot.name"`, "not marked"},
		"6": {"shop-stg-db", "shop-staging", "tier staging", "none of its tools"},
		"7": {"shop-prod-db", "shop-prod", "tier prod", "none of its tools"},
		"8": {"shop-cache", "marks none of its tools"},
	}
	for id, wants := range refused {
		v, isErr := text(t, got[id])
		if !isErr {
			t.Errorf("call %s was not refused: %q", id, v)
			continue
		}
		for _, w := range wants {
			if !strings.Contains(v, w) {
				t.Errorf("call %s: %q, want it to say %q", id, v, w)
			}
		}
	}
	if v, isErr := text(t, got["9"]); !isErr || v != "it failed" {
		t.Errorf("a dev server's writing tool is not passed on: %q", v)
	}
	if got["10"].Error == nil {
		t.Errorf("a tool no server has: %+v", got["10"])
	}
	if strings.Contains(errOut.String(), "SHOP_PROD_DB") {
		t.Errorf("the production server was started: %q", errOut)
	}
	if !strings.Contains(errOut.String(), "shop-prod-db is bound to the environment shop-prod") {
		t.Errorf("stderr does not say why the production server is left out: %q", errOut)
	}
}

// A server bound to a test environment that cannot start offers stand-ins only for the tools given.
func TestServeStandInsAreOnlyTheToolsGiven(t *testing.T) {
	s := bound("shop-db", "shop-test", resource.TierTest, testDBTools)
	s.Command = filepath.Join(t.TempDir(), "not-there")
	s.Env = map[string]Value{"PASSWORD": {Secret: "SHOP_TEST_DB"}}
	o, out, _ := opts(session(
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		callLine(2, "shop-db__fail", `{}`),
	), secretsOf(nil))
	if err := Serve(context.Background(), []Server{s}, o); err != nil {
		t.Fatal(err)
	}
	got := answers(t, out.String())
	if r := string(got["1"].Result); !strings.Contains(r, `"shop-db__echo"`) || strings.Contains(r, "shop-db__fail") || strings.Contains(r, "shop-db__env") {
		t.Errorf("stand-ins: %s", r)
	}
	if v, isErr := text(t, got["2"]); !isErr || !strings.Contains(v, "writes") {
		t.Errorf("the writing tool: %q", v)
	}
}

// rgd mcp call follows the same rules: it lists only the tools given and refuses the others
// before starting anything (a missing secret is not what it reports).
func TestCallHidesToolsByTier(t *testing.T) {
	ctx := context.Background()
	o, _, _ := opts("", secretsOf(nil))
	test := bound("shop-db", "shop-test", resource.TierTest, testDBTools)
	raw, err := Call(ctx, test, "", nil, o)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Tools []struct{ Name string } `json:"tools"`
	}
	if json.Unmarshal(raw, &list); len(list.Tools) != 1 || list.Tools[0].Name != "echo" {
		t.Errorf("tools: %s", raw)
	}
	if raw, err := Call(ctx, test, "echo", json.RawMessage(`{"sql":"SELECT 1"}`), o); err != nil || !strings.Contains(string(raw), "SELECT 1") {
		t.Errorf("the tool that is given: %s %v", raw, err)
	}

	test.Env = map[string]Value{"PASSWORD": {Secret: "SHOP_TEST_DB"}}
	var he *HiddenError
	for tool, want := range map[string]Hidden{"fail": HiddenWrites, "env": HiddenUnmarked, "dot.name": HiddenUnmarked} {
		if _, err := Call(ctx, test, tool, nil, o); !errors.As(err, &he) || he.Reason != want || he.Tool != tool {
			t.Errorf("%s: %v, want a *HiddenError for %q", tool, err, want)
		}
	}

	prod := bound("shop-prod-db", "shop-prod", resource.TierProd, testDBTools)
	prod.Env = map[string]Value{"PASSWORD": {Secret: "SHOP_PROD_DB"}}
	for _, tool := range []string{"", "echo"} {
		if _, err := Call(ctx, prod, tool, nil, o); !errors.As(err, &he) || he.Reason != HiddenTier || !strings.Contains(err.Error(), "none of its tools") {
			t.Errorf("production, tool %q: %v", tool, err)
		}
	}

	// Bound to a dev environment: the writing tool is passed on.
	dev := bound("shop-dev-db", "shop-dev", resource.TierDev, testDBTools)
	var te *ToolError
	if _, err := Call(ctx, dev, "fail", nil, o); !errors.As(err, &te) {
		t.Errorf("dev: %v", err)
	}
}

// rgd mcp run passes every message through and cannot hide a tool, so it does not start a server
// bound to test or above (or to an environment whose tier is not known), whoever runs it: an
// entry a sync wrote before, or the AI in a shell. Nothing is started and no secret is read; the
// stand-in offers none of the server's tools and every call says where the tools given are.
// Bound to dev, or to nothing, it runs as before, the writing tool included.
func TestRunRefusesAGuardedServer(t *testing.T) {
	for _, tc := range []struct {
		env  string
		tier resource.Tier
		says string
	}{
		{"shop-test", resource.TierTest, "tier test"},
		{"shop-staging", resource.TierStaging, "tier staging"},
		{"shop-prod", resource.TierProd, "tier prod"},
		{"somewhere", "", "tier prod"}, // the tier is not known
	} {
		s := bound("shop-db", tc.env, tc.tier, testDBTools)
		s.Env = map[string]Value{"PASSWORD": {Secret: "SHOP_DB"}, fakeEnv: {Literal: "1"}}
		read := false
		o, out, errOut := opts(session(
			`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
			callLine(2, "fail", `{}`),
			callLine(3, "echo", `{"sql":"SELECT 1"}`),
		), func(names []string) (map[string][]byte, error) {
			read = true
			return map[string][]byte{"SHOP_DB": []byte(marker)}, nil
		})
		if err := Run(context.Background(), s, o); err != nil {
			t.Fatalf("%s: %v", tc.env, err)
		}
		got := answers(t, out.String())
		if got["0"].Error != nil || !strings.Contains(string(got["0"].Result), "mcp serve") {
			t.Errorf("%s: initialize: %s", tc.env, got["0"].Result)
		}
		if r := string(got["1"].Result); strings.Contains(r, `"fail"`) || strings.Contains(r, `"echo"`) || strings.Contains(r, `"env"`) {
			t.Errorf("%s: the stand-in offers the server's tools: %s", tc.env, r)
		}
		for _, id := range []string{"2", "3"} {
			v, isErr := text(t, got[id])
			if !isErr {
				t.Errorf("%s: call %s reached the server: %q", tc.env, id, v)
			}
			for _, want := range []string{"shop-db", tc.env, tc.says, "mcp run", "mcp serve", "mcp call", "sync"} {
				if !strings.Contains(v, want) {
					t.Errorf("%s: call %s: %q, want it to say %q", tc.env, id, v, want)
				}
			}
		}
		if read {
			t.Errorf("%s: the secrets were read", tc.env)
		}
		if !strings.Contains(errOut.String(), "bound to the environment "+tc.env) {
			t.Errorf("%s: stderr: %q", tc.env, errOut)
		}
	}

	for _, s := range []Server{bound("shop-dev-db", "shop-dev", resource.TierDev, testDBTools), fakeStdio("notes", nil)} {
		o, out, errOut := opts(session(callLine(1, "fail", `{}`)), secretsOf(nil))
		if err := Run(context.Background(), s, o); err != nil {
			t.Fatalf("%s: %v\n%s", s.Code, err, errOut)
		}
		if v, isErr := text(t, answers(t, out.String())["1"]); !isErr || v != "it failed" {
			t.Errorf("%s: the writing tool is not passed on: %q", s.Code, v)
		}
	}
}

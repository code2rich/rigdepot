// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envtier

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/check/checktest"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { checktest.Main(m) }

func TestRule(t *testing.T) { checktest.Run(t, New(), "testdata") }

func envPeer(code string, tier resource.Tier) check.Peer {
	return check.Peer{Ref: resource.Ref{Kind: resource.KindEnv, Code: code},
		Map: &kind.MapEntry{Kind: resource.KindEnv, Code: code, Env: &kind.EnvEntry{Tier: tier}}}
}

// peers holds one environment of each tier.
var peers = check.Peers{
	envPeer("dev", resource.TierDev),
	envPeer("test", resource.TierTest),
	envPeer("staging", resource.TierStaging),
	envPeer("prod", resource.TierProd),
}

// repo is a repository that needs rgd 0.2.0.
var repo = check.Repo{Known: true, RequiresRGD: ">=0.2.0"}

type finding struct {
	problem string
	line    int
	sev     check.Severity
}

func (f finding) String() string { return fmt.Sprintf("%s@%d/%s", f.problem, f.line, f.sev) }

func run(t *testing.T, k, file string, peers check.Peers, r check.Repo) ([]check.Finding, []finding) {
	t.Helper()
	found, err := New().Check(context.Background(), check.Input{
		Ref:   resource.Ref{Kind: k, Code: "it"},
		Files: fstest.MapFS{"it.yaml": {Data: []byte(file)}},
		Peers: peers,
		Repo:  r,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []finding
	for _, f := range found {
		if f.File != "it.yaml" || f.Rule != id {
			t.Errorf("finding %+v is not about it.yaml", f)
		}
		got = append(got, finding{f.Message[len("check."+id+"."):], f.Line, f.Severity})
	}
	return found, got
}

// One case for each thing the rule checks (14-environments, "检查规则": envtier), and the near
// misses next to them.
func TestCases(t *testing.T) {
	const meta = "meta: {name: x}\n"
	db := func(env, rest string) string {
		return meta + "env: " + env + "\nengine: mysql\nhost: db\naccounts:\n  read: {user: ai_ro}\n" + rest
	}
	cases := []struct {
		name, kind, file string
		want             []finding
	}{
		// Production: servers and databases take none until the platform can proxy.
		{"prod database read", resource.KindDatabase, db("prod", "access: {level: read}\n"), []finding{{"prod_level", 7, check.MustFix}}},
		{"prod server read", resource.KindServer, meta + "env: prod\nhost: app\naccess:\n  level: read\n", []finding{{"prod_level", 5, check.MustFix}}},
		{"prod server exec", resource.KindServer, meta + "env: prod\nhost: app\naccess:\n  level: exec\n", []finding{{"prod_level", 5, check.MustFix}}},
		{"prod database none", resource.KindDatabase, db("prod", "access: {level: none}\n"), nil},
		{"prod database without a level", resource.KindDatabase, db("prod", ""), nil},

		// Staging: read at most.
		{"staging database write", resource.KindDatabase, db("staging", "access: {level: write}\n"), []finding{{"staging_level", 7, check.MustFix}}},
		{"staging server exec", resource.KindServer, meta + "env: staging\nhost: app\naccess: {level: exec}\n", []finding{{"staging_level", 4, check.MustFix}}},
		{"staging database read", resource.KindDatabase, db("staging", "access: {level: read}\n"), nil},
		{"test database write", resource.KindDatabase, db("test", "access: {level: write}\n"), nil},
		{"dev server exec", resource.KindServer, meta + "env: dev\nhost: app\naccess: {level: exec}\n", nil},

		// The write account says ai: false: must fix on staging and production, advisory below.
		{"staging write account", resource.KindDatabase, db("staging", "  write: {user: app}\n"), []finding{{"write_account_ai", 7, check.MustFix}}},
		{"prod write account ai true", resource.KindDatabase, db("prod", "  write:\n    user: app\n    ai: true\n"), []finding{{"write_account_ai", 8, check.MustFix}}},
		{"test write account", resource.KindDatabase, db("test", "  write: {user: app}\n"), []finding{{"write_account_ai", 7, check.Advisory}}},
		{"dev write account", resource.KindDatabase, db("dev", "  write: {user: app}\n"), []finding{{"write_account_ai", 7, check.Advisory}}},
		{"staging write account ai false", resource.KindDatabase, db("staging", "  write: {user: app, ai: false}\n"), nil},
		{"write account ai as text", resource.KindDatabase, db("prod", "  write: {user: app, ai: \"false\"}\n"), []finding{{"write_account_ai", 7, check.MustFix}}},

		// Read access needs a read-only account.
		{"read level without a read account", resource.KindDatabase, meta + "env: staging\nengine: postgres\naccess:\n  level: read\n", []finding{{"read_without_account", 5, check.MustFix}}},
		{"test default level without a read account", resource.KindDatabase, meta + "env: test\nengine: mysql\n", []finding{{"read_without_account", 2, check.MustFix}}},
		{"dev default level without a read account", resource.KindDatabase, meta + "env: dev\nengine: postgres\n", []finding{{"read_without_account", 2, check.MustFix}}},
		{"staging default level is none", resource.KindDatabase, meta + "env: staging\nengine: mysql\n", nil},
		{"test none without a read account", resource.KindDatabase, meta + "env: test\nengine: mysql\naccess: {level: none}\n", nil},
		{"test redis without accounts", resource.KindDatabase, meta + "env: test\nengine: redis\n", nil},
		{"test write level without a read account", resource.KindDatabase, meta + "env: test\nengine: mysql\naccounts:\n  write: {user: app, ai: false}\naccess: {level: write}\n", nil},

		// An MCP server bound to staging or production has no tool that writes.
		{"staging MCP write tool", resource.KindMCP, meta + "env: staging\ntools:\n  - {name: query, statement: sql}\n  - name: execute\n    writes: true\n", []finding{{"write_tool", 5, check.MustFix}}},
		{"prod MCP write tool", resource.KindMCP, meta + "env: prod\ntools: [{name: execute, writes: true}]\n", []finding{{"write_tool", 3, check.MustFix}}},
		{"staging MCP read tools", resource.KindMCP, meta + "env: staging\ntools: [{name: query, statement: sql}, {name: list, writes: false}]\n", nil},
		{"test MCP write tool", resource.KindMCP, meta + "env: test\ntools: [{name: execute, writes: true}]\n", nil},
		{"unbound MCP write tool", resource.KindMCP, meta + "tools: [{name: execute, writes: true}]\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, got := run(t, c.kind, c.file, peers, repo)
			if !slices.Equal(got, c.want) {
				t.Errorf("findings %v, want %v", got, c.want)
			}
		})
	}
}

// A repository with an MCP server bound to staging or production says it needs rgd 0.2.0 or
// later; one checked without its repository is not held to it.
func TestRequiresRGD(t *testing.T) {
	const prod = "meta: {name: x}\nenv: prod\nserver: {type: http, url: https://x.example.com/}\n"
	const test = "meta: {name: x}\nenv: test\n"
	cases := []struct {
		file string
		repo check.Repo
		want bool
	}{
		{prod, check.Repo{Known: true}, true},
		{prod, check.Repo{Known: true, RequiresRGD: ">=0.1.0"}, true},
		{prod, check.Repo{Known: true, RequiresRGD: ">=0.1.9"}, true},
		{prod, check.Repo{Known: true, RequiresRGD: "0.2.0"}, true},
		{prod, check.Repo{Known: true, RequiresRGD: ">=0.2"}, true},
		{prod, check.Repo{Known: true, RequiresRGD: ">=0.2.0"}, false},
		{prod, check.Repo{Known: true, RequiresRGD: ">=0.2.0-rc.1"}, false},
		{prod, check.Repo{Known: true, RequiresRGD: ">=0.10.0"}, false},
		{prod, check.Repo{Known: true, RequiresRGD: ">=1.0.0"}, false},
		{prod, check.Repo{}, false}, // checked without its repository
		{test, check.Repo{Known: true}, false},
		{"meta: {name: x}\nenv: staging\n", check.Repo{Known: true}, true},
	}
	for _, c := range cases {
		found, got := run(t, resource.KindMCP, c.file, peers, c.repo)
		if hit := slices.Contains(got, finding{"requires_rgd", 2, check.MustFix}); hit != c.want || len(got) > 1 {
			t.Errorf("%q with %+v: findings %v, want requires_rgd %v", c.file, c.repo, got, c.want)
		} else if hit && fmt.Sprint(found[0].Params) != fmt.Sprint(map[string]any{"env": "prod", "tier": "prod", "min": "0.2.0"}) && c.file == prod {
			t.Errorf("params %v", found[0].Params)
		}
	}
}

// Checked on its own, a resource has no tier: nothing that depends on the tier is reported. An
// explicit read level without a read-only account needs no tier to be wrong.
func TestAloneNothingToCompare(t *testing.T) {
	const meta = "meta: {name: x}\n"
	for _, c := range []struct{ kind, file string }{
		{resource.KindDatabase, meta + "env: prod\nengine: mysql\naccounts:\n  read: {user: r}\n  write: {user: w}\naccess: {level: write}\n"},
		{resource.KindDatabase, meta + "env: test\nengine: mysql\n"},
		{resource.KindServer, meta + "env: prod\nhost: h\naccess: {level: exec}\n"},
		{resource.KindMCP, meta + "env: prod\ntools: [{name: execute, writes: true}]\n"},
	} {
		if found, _ := run(t, c.kind, c.file, nil, check.Repo{Known: true}); len(found) != 0 {
			t.Errorf("%s checked alone: %+v", c.file, found)
		}
	}
	_, got := run(t, resource.KindDatabase, meta+"env: test\nengine: mysql\naccess: {level: read}\n", nil, check.Repo{})
	if !slices.Equal(got, []finding{{"read_without_account", 4, check.MustFix}}) {
		t.Errorf("an explicit read level without a read account, alone: %v", got)
	}
}

// The environment is there but its entry is not known, or it is not an environment: no tier.
func TestUnknownTier(t *testing.T) {
	unknown := check.Peers{
		{Ref: resource.Ref{Kind: resource.KindEnv, Code: "prod"}},
		{Ref: resource.Ref{Kind: resource.KindServer, Code: "box"}, Map: &kind.MapEntry{Kind: resource.KindServer, Server: &kind.ServerEntry{}}},
	}
	for _, env := range []string{"prod", "box", "nowhere"} {
		file := "meta: {name: x}\nenv: " + env + "\nengine: mysql\naccess: {level: write}\naccounts: {write: {user: w}}\n"
		if found, _ := run(t, resource.KindDatabase, file, unknown, check.Repo{Known: true}); len(found) != 0 {
			t.Errorf("env %s: %+v", env, found)
		}
	}
}

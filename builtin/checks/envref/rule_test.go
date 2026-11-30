// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envref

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

func serverPeer(code, env, via string) check.Peer {
	return check.Peer{Ref: resource.Ref{Kind: resource.KindServer, Code: code},
		Map: &kind.MapEntry{Kind: resource.KindServer, Code: code, Server: &kind.ServerEntry{Env: env, Host: code + ".example.com", Via: via}}}
}

func dbPeer(code, env, host, name, via string) check.Peer {
	return check.Peer{Ref: resource.Ref{Kind: resource.KindDatabase, Code: code},
		Map: &kind.MapEntry{Kind: resource.KindDatabase, Code: code, Database: &kind.DatabaseEntry{
			Env: env, Engine: kind.EngineMySQL, Host: host, Database: name, Via: via}}}
}

func mcpPeer(code string) check.Peer {
	return check.Peer{Ref: resource.Ref{Kind: resource.KindMCP, Code: code}}
}

// repo is the repository most cases are checked in: two test environments, a jump server, a
// database reached through it, and an MCP server.
var repo = check.Peers{
	envPeer("shop-test", resource.TierTest),
	envPeer("pay-test", resource.TierTest),
	serverPeer("bastion", "shop-test", ""),
	dbPeer("shop-db", "shop-test", "mysql.shop-test.example.com", "shop", "bastion"),
	mcpPeer("jira"),
}

// finding is what a case expects: the message's problem, the line, and the severity.
type finding struct {
	problem string
	line    int
	sev     check.Severity
}

func (f finding) String() string { return fmt.Sprintf("%s@%d/%s", f.problem, f.line, f.sev) }

func run(t *testing.T, k, code, file string, peers check.Peers) ([]check.Finding, []finding) {
	t.Helper()
	found, err := New().Check(context.Background(), check.Input{
		Ref:   resource.Ref{Kind: k, Code: code},
		Files: fstest.MapFS{code + ".yaml": {Data: []byte(file)}},
		Peers: peers,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []finding
	for _, f := range found {
		if f.File != code+".yaml" || f.Rule != id {
			t.Errorf("finding %+v is not about %s.yaml", f, code)
		}
		got = append(got, finding{f.Message[len("check."+id+"."):], f.Line, f.Severity})
	}
	return found, got
}

// One case for each thing the rule checks (14-environments, "检查规则": envref), and the
// near misses next to them.
func TestCases(t *testing.T) {
	const meta = "meta: {name: x}\n"
	cases := []struct {
		name, kind, code, file string
		peers                  check.Peers
		want                   []finding
	}{
		// env of a server or a database, depends[].env of an environment, database and env of
		// an MCP server: there, and of the right kind.
		{"server env exists", resource.KindServer, "app", meta + "env: shop-test\nhost: app\n", repo, nil},
		{"server env missing", resource.KindServer, "app", meta + "env: shop-tset\nhost: app\n", repo,
			[]finding{{"missing", 2, check.MustFix}}},
		{"server env is a server", resource.KindServer, "app", meta + "env: bastion\nhost: app\n", repo,
			[]finding{{"wrong_kind", 2, check.MustFix}}},
		{"database env is an MCP server", resource.KindDatabase, "db", meta + "env: jira\nengine: mysql\n", repo,
			[]finding{{"wrong_kind", 2, check.MustFix}}},
		{"env depends on itself as an MCP would", resource.KindMCP, "jira2", meta + "env: jira2\n", repo,
			[]finding{{"wrong_kind", 2, check.MustFix}}},
		{"depends env exists", resource.KindEnv, "shop-staging", meta + "tier: staging\ndepends:\n  - {env: pay-test}\n  - {name: SMS, url: https://sms.example.com}\n", repo, nil},
		{"depends env missing", resource.KindEnv, "shop-staging", meta + "tier: staging\ndepends:\n  - {env: pay-test}\n  - {env: pay-staging}\n", repo,
			[]finding{{"missing", 5, check.MustFix}}},
		{"depends env is a database", resource.KindEnv, "shop-staging", meta + "tier: staging\ndepends:\n  - env: shop-db\n", repo,
			[]finding{{"wrong_kind", 4, check.MustFix}}},
		{"via is a server", resource.KindDatabase, "db", meta + "env: shop-test\nengine: mysql\nvia: bastion\n", repo, nil},
		{"via missing", resource.KindDatabase, "db", meta + "env: shop-test\nengine: mysql\nvia: bastoin\n", repo,
			[]finding{{"missing", 4, check.MustFix}}},
		{"via is a database", resource.KindServer, "app", meta + "env: shop-test\nhost: app\nvia: shop-db\n", repo,
			[]finding{{"wrong_kind", 4, check.MustFix}}},
		{"MCP database missing", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-dv\n", repo,
			[]finding{{"missing", 3, check.MustFix}}},
		{"MCP database is an environment", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: pay-test\n", repo,
			[]finding{{"wrong_kind", 3, check.MustFix}}},

		// via does not go round in a circle.
		{"via to itself", resource.KindServer, "jump", meta + "env: shop-test\nhost: j\nvia: jump\n", repo,
			[]finding{{"via_cycle", 4, check.MustFix}}},
		{"via circle of two", resource.KindServer, "jump-a", meta + "env: shop-test\nhost: j\nvia: jump-b\n",
			append(slices.Clone(repo), serverPeer("jump-b", "shop-test", "jump-a")),
			[]finding{{"via_cycle", 4, check.MustFix}}},
		{"via circle of three", resource.KindServer, "jump-a", meta + "env: shop-test\nhost: j\nvia: jump-b\n",
			append(slices.Clone(repo), serverPeer("jump-b", "shop-test", "jump-c"), serverPeer("jump-c", "shop-test", "jump-a")),
			[]finding{{"via_cycle", 4, check.MustFix}}},
		{"via chain that ends", resource.KindServer, "jump-a", meta + "env: shop-test\nhost: j\nvia: jump-b\n",
			append(slices.Clone(repo), serverPeer("jump-b", "shop-test", "bastion")), nil},
		{"via into a circle it is not part of", resource.KindServer, "app", meta + "env: shop-test\nhost: j\nvia: jump-b\n",
			append(slices.Clone(repo), serverPeer("jump-b", "shop-test", "jump-c"), serverPeer("jump-c", "shop-test", "jump-b")), nil},

		// An MCP server's env is its database's.
		{"MCP env is the database's", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\n", repo, nil},
		{"MCP env is not the database's", resource.KindMCP, "q", meta + "env: pay-test\ndatabase: shop-db\n", repo,
			[]finding{{"env_mismatch", 2, check.MustFix}}},

		// Host and database name in the MCP server's definition are the database's (advisory).
		{"host and name in env match", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  env:\n    MYSQL_HOST: MYSQL.shop-test.example.com\n    MYSQL_DATABASE: shop\n", repo, nil},
		{"host in env differs", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  env:\n    MYSQL_HOST: mysql.shop-old.example.com\n    MYSQL_DATABASE: shop\n", repo,
			[]finding{{"host_mismatch", 6, check.Advisory}}},
		{"name in env differs", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  env:\n    PGHOST: mysql.shop-test.example.com\n    PGDATABASE: shop_v2\n", repo,
			[]finding{{"name_mismatch", 7, check.Advisory}}},
		{"host and name in arguments differ", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  args:\n    - --host\n    - db.other.example.com\n    - --database=other\n", repo,
			[]finding{{"host_mismatch", 6, check.Advisory}, {"name_mismatch", 8, check.Advisory}}},
		{"address differs", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  args: [\"-y\", \"mcp\", \"postgres://ai_ro@pg.other.example.com:5432/shop\"]\n", repo,
			[]finding{{"host_mismatch", 5, check.Advisory}}},
		{"address matches", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  env:\n    DATABASE_URL: jdbc:mysql://mysql.shop-test.example.com:3306/shop\n", repo, nil},
		{"local address through the jump server", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  env:\n    MYSQL_HOST: 127.0.0.1\n", repo, nil},
		{"local address without a jump server", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: plain-db\nserver:\n  env:\n    MYSQL_HOST: localhost\n",
			append(slices.Clone(repo), dbPeer("plain-db", "shop-test", "mysql.shop-test.example.com", "shop", "")),
			[]finding{{"host_mismatch", 6, check.Advisory}}},
		{"references and other settings are not compared", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver:\n  env:\n    MYSQL_HOST: \"${secret:DB_HOST}\"\n    LOG_LEVEL: debug\n  args: [--read-only]\n", repo, nil},
		{"the MCP server says nothing about its address", resource.KindMCP, "q", meta + "env: shop-test\ndatabase: shop-db\nserver: {type: http, url: https://mcp.example.com/}\n", repo, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, got := run(t, c.kind, c.code, c.file, c.peers)
			if !slices.Equal(got, c.want) {
				t.Errorf("findings %v, want %v", got, c.want)
			}
		})
	}
}

// Checked on its own, a resource has nothing to compare with: none of the comparisons above is
// reported. A server that names itself as via needs no peers to be wrong.
func TestAloneNothingToCompare(t *testing.T) {
	const meta = "meta: {name: x}\n"
	for _, c := range []struct{ kind, code, file string }{
		{resource.KindServer, "app", meta + "env: shop-tset\nhost: app\nvia: nowhere\n"},
		{resource.KindDatabase, "db", meta + "env: jira\nengine: mysql\nvia: shop-db\n"},
		{resource.KindEnv, "e", meta + "tier: test\ndepends: [{env: pay-staging}]\n"},
		{resource.KindMCP, "q", meta + "env: pay-test\ndatabase: shop-db\nserver:\n  env: {MYSQL_HOST: elsewhere, MYSQL_DATABASE: other}\n"},
	} {
		if found, _ := run(t, c.kind, c.code, c.file, nil); len(found) != 0 {
			t.Errorf("%s %s checked alone: %+v", c.kind, c.code, found)
		}
	}
	if _, got := run(t, resource.KindServer, "jump", meta+"env: x\nhost: j\nvia: jump\n", nil); !slices.Equal(got, []finding{{"via_cycle", 4, check.MustFix}}) {
		t.Errorf("a server reached through itself, alone: %v", got)
	}
}

// A peer whose map entry is not known (Peer.Map is nil, as for a published resource on the
// server) is there and of its kind; what is in it cannot be compared.
func TestPeersWithoutEntries(t *testing.T) {
	peers := check.Peers{
		{Ref: resource.Ref{Kind: resource.KindEnv, Code: "shop-test"}},
		{Ref: resource.Ref{Kind: resource.KindDatabase, Code: "shop-db"}},
		{Ref: resource.Ref{Kind: resource.KindServer, Code: "jump-b"}},
	}
	if found, _ := run(t, resource.KindMCP, "q", "meta: {name: x}\nenv: shop-test\ndatabase: shop-db\nserver:\n  env: {MYSQL_HOST: elsewhere}\n", peers); len(found) != 0 {
		t.Errorf("findings %+v", found)
	}
	if found, _ := run(t, resource.KindServer, "jump-a", "meta: {name: x}\nenv: shop-test\nhost: j\nvia: jump-b\n", peers); len(found) != 0 {
		t.Errorf("findings %+v", found)
	}
}

func TestParams(t *testing.T) {
	found, _ := run(t, resource.KindMCP, "q", "meta: {name: x}\nenv: pay-test\ndatabase: shop-db\nserver:\n  env: {MYSQL_HOST: elsewhere, MYSQL_DATABASE: other}\n", repo)
	want := []map[string]any{
		{"env": "pay-test", "database": "shop-db", "database_env": "shop-test"},
		{"host": "elsewhere", "database": "shop-db", "database_host": "mysql.shop-test.example.com"},
		{"name": "other", "database": "shop-db", "database_name": "shop"},
	}
	if len(found) != len(want) {
		t.Fatalf("findings %+v", found)
	}
	for i, f := range found {
		if fmt.Sprint(f.Params) != fmt.Sprint(want[i]) {
			t.Errorf("%s: params %v, want %v", f.Message, f.Params, want[i])
		}
	}
	found, _ = run(t, resource.KindServer, "jump-a", "meta: {name: x}\nenv: shop-test\nhost: j\nvia: jump-b\n",
		append(slices.Clone(repo), serverPeer("jump-b", "shop-test", "jump-a")))
	if len(found) != 1 || found[0].Params["chain"] != "jump-a → jump-b → jump-a" {
		t.Errorf("findings %+v", found)
	}
	found, _ = run(t, resource.KindServer, "app", "meta: {name: x}\nenv: bastion\nhost: app\n", repo)
	if len(found) != 1 || fmt.Sprint(found[0].Params) != fmt.Sprint(map[string]any{"field": "env", "code": "bastion", "kind": "server", "want": "env"}) {
		t.Errorf("findings %+v", found)
	}
}

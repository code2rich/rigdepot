// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/code2rich/rigdepot/internal/cliout"
)

// envMapAnswer is what a server answers to GET /me/envmap for a member of the shop product: a
// test environment whose database's channel needs a secret the person has not set, and a staging
// environment, which (ENV1-22) comes without a way in.
const envMapAnswer = `{
  "envs": [
    {"code": "shop-staging", "name": "Shop staging", "scope": "shop", "tier": "staging", "urls": [], "accounts": [],
     "depends": [], "rules": [], "my_access": {"state": "not_granted"}},
    {"code": "shop-test", "name": "Shop test", "summary": "Deployed every night", "scope": "shop", "tier": "test",
     "urls": [{"name": "Admin", "url": "https://shop-test.example.com/admin"}],
     "accounts": [{"name": "Operator", "user": "ops-admin"}],
     "depends": [{"env": "pay-test", "note": "payments"}], "rules": ["Test data starts with e2e-"],
     "my_access": {"state": "needs_secret", "level": "read", "missing_secrets": ["SHOP_TEST_DB_RO"]}}
  ],
  "servers": [
    {"code": "shop-test-app", "name": "Shop test app", "scope": "shop", "env": "shop-test", "tier": "test",
     "host": "app01.shop-test.example.com", "os": "linux", "via": "shop-test-bastion",
     "login": {"method": "ssh-key", "user": "deploy"}, "paths": [{"path": "/var/log/shop/", "note": "logs"}],
     "access": {"level": "read", "allow": ["tail", "grep"]}, "my_access": {"state": "no_channel"}}
  ],
  "databases": [
    {"code": "shop-staging-mysql", "name": "Shop staging db", "scope": "shop", "env": "shop-staging", "tier": "staging",
     "engine": "mysql", "host": "mysql.shop-staging.example.com", "database": "shop", "notes": [], "channels": [],
     "access": {"level": "none"}, "my_access": {"state": "not_granted"}},
    {"code": "shop-test-mysql", "name": "Shop test db", "scope": "shop", "env": "shop-test", "tier": "test",
     "engine": "mysql", "version": "8.0", "host": "mysql.shop-test.example.com", "port": 3306, "database": "shop",
     "via": "shop-test-bastion", "accounts": {"read": {"user": "ai_ro", "ai": true}, "write": {"user": "shop_app", "ai": false}},
     "notes": ["Amounts are in cents"], "access": {"level": "read", "max_rows": 200, "timeout": "30s"},
     "channels": [{"code": "shop-test-db", "kind": "mcp", "name": "Shop test db (query)"}],
     "my_access": {"state": "needs_secret", "level": "read", "missing_secrets": ["SHOP_TEST_DB_RO"]}}
  ]
}`

// envMapServer stands in for GET /me/envmap.
type envMapServer struct {
	srv    *httptest.Server
	mu     sync.Mutex
	status int // 0: answer the map
	calls  int
}

func newEnvMapServer(t *testing.T) *envMapServer {
	s := &envMapServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.calls++
		if r.URL.Path != "/api/v1/me/envmap" || r.Header.Get("Authorization") != "Bearer "+fakeToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if s.status != 0 {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(s.status)
			json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": http.StatusText(s.status), "status": s.status, "code": "x"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(envMapAnswer))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *envMapServer) answer(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// Signed in, rgd env list and show are what the server says: by tier, with the secrets the
// person has not set and how to set them; --tier narrows the list; show finds an environment
// (with its servers and databases), a server or a database by its code.
func TestEnvFromTheServer(t *testing.T) {
	s := newEnvMapServer(t)
	w := newWorld(t)
	w.signIn(t, s.srv.URL)

	r := w.run("env", "list")
	if r.code != 0 {
		t.Fatalf("list: %d %s %s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"2 environments · 1 server · 2 databases", "From " + s.srv.URL,
		"test     shop-test", "the AI can query it (read-only), once you set SHOP_TEST_DB_RO",
		"server    shop-test-app       app01.shop-test.example.com     described only",
		"staging  shop-staging", "not open to the AI for now",
		`"rgd secret set <NAME>"`, `"rgd env show <code>"`,
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("list lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Index(r.stdout, "shop-test ") > strings.Index(r.stdout, "shop-staging ") {
		t.Errorf("test is not listed before staging:\n%s", r.stdout)
	}
	if strings.Contains(r.stdout, "repository") {
		t.Errorf("a map from the server is said to come from a repository:\n%s", r.stdout)
	}

	r = w.run("--json", "env", "list")
	doc := oneDocument(t, []string{"env", "list"}, r.stdout)
	if doc["schema"] != "rgd.envs/v1" || doc["source"].(map[string]any)["type"] != "server" || doc["source"].(map[string]any)["url"] != s.srv.URL {
		t.Errorf("list --json: %s", r.stdout)
	}
	dbs := doc["databases"].([]any)
	test := dbs[0].(map[string]any)
	if test["code"] != "shop-test-mysql" || test["port"] != 3306.0 || test["channels"].([]any)[0] != "shop-test-db" ||
		test["myAccess"].(map[string]any)["missingSecrets"].([]any)[0] != "SHOP_TEST_DB_RO" ||
		test["access"].(map[string]any)["maxRows"] != 200.0 || test["accounts"].(map[string]any)["write"].(map[string]any)["ai"] != false {
		t.Errorf("the test database: %v", test)
	}
	if staging := dbs[1].(map[string]any); staging["code"] != "shop-staging-mysql" || staging["port"] != nil || staging["via"] != nil ||
		staging["accounts"] != nil || staging["myAccess"].(map[string]any)["state"] != "not_granted" {
		t.Errorf("the staging database: %v", staging)
	}

	r = w.run("--json", "env", "list", "--tier", "staging")
	doc = oneDocument(t, []string{"env", "list", "--tier"}, r.stdout)
	if r.code != 0 || doc["tier"] != "staging" || len(doc["envs"].([]any)) != 1 || len(doc["servers"].([]any)) != 0 || len(doc["databases"].([]any)) != 1 {
		t.Errorf("--tier staging: %d %s", r.code, r.stdout)
	}
	if r := w.run("env", "list", "--tier", "dev"); r.code != 0 || !strings.Contains(r.stdout, "nothing in the dev tier") {
		t.Errorf("--tier dev: %d %s", r.code, r.stdout)
	}

	r = w.run("env", "show", "shop-test")
	inOrder(t, r.stdout, "shop-test  Shop test", "Deployed every night", "environment", "test", "shop",
		"Admin  https://shop-test.example.com/admin", "Operator  ops-admin", "pay-test — payments", "Test data starts with e2e-",
		"shop-test-app  app01.shop-test.example.com", "shop-test-mysql  mysql.shop-test.example.com", `"rgd secret set <NAME>"`)
	r = w.run("--json", "env", "show", "shop-test")
	doc = oneDocument(t, []string{"env", "show"}, r.stdout)
	if doc["schema"] != "rgd.env/v1" || doc["kind"] != "env" || len(doc["servers"].([]any)) != 1 || len(doc["databases"].([]any)) != 1 {
		t.Errorf("show an environment --json: %s", r.stdout)
	}
	r = w.run("env", "show", "shop-test-mysql")
	inOrder(t, r.stdout, "Environment", "shop-test (test)", "mysql 8.0", "mysql.shop-test.example.com:3306", "shop-test-bastion",
		"ai_ro", "shop_app (not for the AI)", "shop-test-db", "read · at most 200 rows · 30s per query", "Amounts are in cents")
	r = w.run("env", "show", "shop-test-app")
	inOrder(t, r.stdout, "linux", "shop-test-bastion", "SSH key · deploy", "/var/log/shop/ — logs", "read · allows tail, grep")
	r = w.run("env", "show", "shop-staging-mysql")
	if r.code != 0 || !strings.Contains(r.stdout, "how to connect is not shown") {
		t.Errorf("show staging: %d %s", r.code, r.stdout)
	}
	r = w.run("--json", "env", "show", "shop-test-app")
	if doc := oneDocument(t, []string{"env", "show"}, r.stdout); doc["kind"] != "server" || doc["servers"] != nil || doc["server"].(map[string]any)["login"] == nil {
		t.Errorf("show a server --json: %s", r.stdout)
	}

	// Not in the map: a usage error that says how to see what is.
	if r := w.run("--json", "env", "show", "pay-test"); r.code != int(cliout.ExitUsage) || !strings.Contains(r.stdout, "no_such_resource") {
		t.Errorf("show pay-test --json: %d %s", r.code, r.stdout)
	}
	if r := w.run("env", "show", "pay-test"); r.code != int(cliout.ExitUsage) || !strings.Contains(r.stderr, `"rgd env list"`) {
		t.Errorf("show pay-test: %d %s", r.code, r.stderr)
	}
	if r := w.run("--json", "env", "list", "--tier", "qa"); r.code != int(cliout.ExitUsage) || !strings.Contains(r.stdout, "bad_tier") {
		t.Errorf("--tier qa: %d %s", r.code, r.stdout)
	}
	if r := w.run("--json", "env", "show"); r.code != int(cliout.ExitUsage) {
		t.Errorf("show without a code: %d %s", r.code, r.stdout)
	}
}

// What goes wrong with the server is told with the codes of the exit code table: 6 when the
// sign-in is refused or there is none, 7 when it cannot be reached, 1 with a way out when it has
// no map (older than 0.2), and 2 when nothing says where the map is.
func TestEnvExitCodes(t *testing.T) {
	s := newEnvMapServer(t)
	w := newWorld(t)
	w.signIn(t, s.srv.URL)

	s.answer(http.StatusUnauthorized)
	if r := w.run("--json", "env", "list"); r.code != int(cliout.ExitAuth) || !strings.Contains(r.stdout, "signed_out") {
		t.Errorf("signed out: %d %s", r.code, r.stdout)
	}
	s.answer(http.StatusNotFound)
	if r := w.run("env", "show", "shop-test"); r.code != int(cliout.ExitFailure) || !strings.Contains(r.stderr, "--repo") {
		t.Errorf("an older server: %d %s", r.code, r.stderr)
	}
	s.answer(http.StatusInternalServerError)
	if r := w.run("--json", "env", "list"); r.code != int(cliout.ExitFailure) || !strings.Contains(r.stdout, "server_failed") {
		t.Errorf("a failing server: %d %s", r.code, r.stdout)
	}
	// --repo reads the repository and leaves the server alone.
	calls := s.calls
	if r := w.run("--json", "env", "list", "--repo", "https://git.example.invalid/nothing.git"); r.code == 0 || strings.Contains(r.stdout, "server") || s.calls != calls {
		t.Errorf("--repo went to the server: %d %s (%d calls)", r.code, r.stdout, s.calls-calls)
	}
	s.srv.Close()
	if r := w.run("--json", "env", "list"); r.code != int(cliout.ExitUnreachable) || !strings.Contains(r.stdout, "server_unreachable") {
		t.Errorf("unreachable: %d %s", r.code, r.stdout)
	}

	t.Run("not signed in", func(t *testing.T) {
		w := newWorld(t)
		w.writeConfig(t, "server = 'https://hub.example.com'\n")
		if r := w.run("--json", "env", "list"); r.code != int(cliout.ExitAuth) || !strings.Contains(r.stdout, "not_logged_in") {
			t.Errorf("%d %s", r.code, r.stdout)
		}
	})
	t.Run("nothing configured", func(t *testing.T) {
		w := newWorld(t)
		if r := w.run("--json", "env", "show", "shop-test"); r.code != int(cliout.ExitUsage) || !strings.Contains(r.stdout, "no_source") {
			t.Errorf("%d %s", r.code, r.stdout)
		}
	})
}

// inOrder fails unless every string is in s, each after the one before.
func inOrder(t *testing.T, s string, want ...string) {
	t.Helper()
	at := 0
	for _, w := range want {
		i := strings.Index(s[at:], w)
		if i < 0 {
			t.Errorf("%q is missing (or out of order) in:\n%s", w, s)
			return
		}
		at += i + len(w)
	}
}

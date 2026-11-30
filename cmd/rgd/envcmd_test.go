// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/internal/cliout"
)

// rgd env with --repo reads the example repository with the program's own kinds, the way a sync
// renders the map skill: only the products chosen; staging without a way in; a database's
// channel once its MCP server is delivered; never a secret. A product not chosen is pointed out,
// and an entry that cannot be read is listed as failed while the rest is shown.
func TestEnvFromTheRepository(t *testing.T) {
	w := newWorld(t)
	shop := []string{"--repo", w.repo, "--product", "shop"}

	doc := document(t, w.must(cliout.ExitOK, append([]string{"--json", "env", "list"}, shop...)...), "rgd.envs/v1")
	codes := func(key string) []string {
		var out []string
		for _, e := range doc[key].([]any) {
			out = append(out, e.(map[string]any)["code"].(string))
		}
		return out
	}
	if got, want := codes("envs"), []string{"shop-dev", "shop-test", "shop-staging"}; !slices.Equal(got, want) {
		t.Errorf("environments %v, want %v", got, want)
	}
	if got, want := codes("databases"), []string{"shop-dev-mysql", "shop-test-mysql", "shop-staging-mysql"}; !slices.Equal(got, want) {
		t.Errorf("databases %v, want %v", got, want)
	}
	if src := doc["source"].(map[string]any); src["type"] != "repo" || src["commit"] == "" {
		t.Errorf("source %v", src)
	}
	entry := func(key, code string) map[string]any {
		for _, e := range doc[key].([]any) {
			if m := e.(map[string]any); m["code"] == code {
				return m
			}
		}
		t.Fatalf("%s has no %s", key, code)
		return nil
	}
	state := func(m map[string]any) any { return m["myAccess"].(map[string]any)["state"] }

	// Staging says that it is there and what it is for, not how to get in (envmap.Redact, the
	// same as the skill and GET /me/envmap).
	for _, m := range []map[string]any{entry("databases", "shop-staging-mysql"), entry("servers", "shop-staging-app")} {
		if state(m) != "not_granted" || m["tier"] != "staging" || m["host"] == nil {
			t.Errorf("%s: %v", m["code"], m)
		}
		for _, k := range []string{"port", "via", "accounts", "login"} {
			if m[k] != nil {
				t.Errorf("%s still says %s: %v", m["code"], k, m[k])
			}
		}
	}
	if st := entry("envs", "shop-staging"); state(st) != "not_granted" || len(st["accounts"].([]any)) != 0 {
		t.Errorf("shop-staging: %v", st)
	}
	// The test database is described in full; its channel is optional and not enabled yet.
	db := entry("databases", "shop-test-mysql")
	if db["port"] != 3306.0 || db["via"] != "shop-test-bastion" || db["accounts"] == nil || state(db) != "no_channel" || len(db["channels"].([]any)) != 0 {
		t.Errorf("shop-test-mysql before enabling its channel: %v", db)
	}

	w.must(cliout.ExitOK, append([]string{"enable", "shop-test-db"}, shop...)...)
	doc = document(t, w.must(cliout.ExitOK, append([]string{"--json", "env", "list"}, shop...)...), "rgd.envs/v1")
	db = entry("databases", "shop-test-mysql")
	if state(db) != "allowed" || db["myAccess"].(map[string]any)["level"] != "read" || db["channels"].([]any)[0] != "shop-test-db" {
		t.Errorf("shop-test-mysql with its channel: %v", db)
	}
	if env := entry("envs", "shop-test"); state(env) != "allowed" {
		t.Errorf("shop-test with a channel to its database: %v", env)
	}

	// --tier, the human output and show.
	doc = document(t, w.must(cliout.ExitOK, append([]string{"--json", "env", "list", "--tier", "staging"}, shop...)...), "rgd.envs/v1")
	if got := codes("envs"); doc["tier"] != "staging" || !slices.Equal(got, []string{"shop-staging"}) || len(doc["servers"].([]any)) != 1 {
		t.Errorf("--tier staging: %v", doc)
	}
	r := w.must(cliout.ExitOK, append([]string{"env", "list"}, shop...)...)
	inOrder(t, r.stdout, "3 environments · 3 servers · 3 databases", "From the repository",
		"dev", "shop-dev", "test", "shop-test", "the AI can query it (read-only)", "shop-test-app", "shop-test-bastion", "the AI must never connect",
		"staging", "shop-staging", "not open to the AI for now", "it cannot tell which secrets you have set")
	r = w.must(cliout.ExitOK, append([]string{"env", "show", "shop-staging-mysql"}, shop...)...)
	if !strings.Contains(r.stdout, "how to connect is not shown") || strings.Contains(r.stdout, "3306") || strings.Contains(r.stdout, "ai_ro") {
		t.Errorf("show shop-staging-mysql:\n%s", r.stdout)
	}
	show := document(t, w.must(cliout.ExitOK, append([]string{"--json", "env", "show", "shop-test"}, shop...)...), "rgd.env/v1")
	if show["kind"] != "env" || len(show["servers"].([]any)) != 2 || len(show["databases"].([]any)) != 1 {
		t.Errorf("show shop-test: %v", show)
	}

	// No secret, in any output.
	var all strings.Builder
	for _, args := range [][]string{{"env", "list"}, {"--json", "env", "list"}} {
		all.WriteString(w.must(cliout.ExitOK, append(args, shop...)...).stdout)
	}
	for _, code := range []string{"shop-test", "shop-test-app", "shop-test-mysql", "shop-staging", "shop-staging-mysql"} {
		all.WriteString(w.must(cliout.ExitOK, append([]string{"env", "show", code}, shop...)...).stdout)
		all.WriteString(w.must(cliout.ExitOK, append([]string{"--json", "env", "show", code}, shop...)...).stdout)
	}
	if strings.Contains(all.String(), "${secret:") || strings.Contains(all.String(), "secret:") {
		t.Errorf("a secret reference reached the output:\n%s", all.String())
	}

	// A product not chosen: an empty map that says how to choose, and show says it too.
	r = w.must(cliout.ExitOK, "env", "list", "--repo", w.repo)
	if !strings.Contains(r.stdout, "map is empty") || !strings.Contains(r.stdout, "(pay, shop)") || !strings.Contains(r.stdout, "--product pay") {
		t.Errorf("without a product:\n%s", r.stdout)
	}
	r = w.must(cliout.ExitUsage, append([]string{"env", "show", "pay-test"}, shop...)...)
	if !strings.Contains(r.stderr, "--product pay") {
		t.Errorf("show pay-test with shop:\n%s", r.stderr)
	}

	// An entry that cannot be read is left out and said to be; the rest is listed.
	w.repoWrite("databases/shop-dev-mysql.yaml", "meta: {name: broken, scope: shop}\nenv: shop-dev\nengine: [not, an, engine]\n")
	w.commit()
	doc = document(t, w.must(cliout.ExitOK, append([]string{"--json", "env", "list"}, shop...)...), "rgd.envs/v1")
	failed := doc["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["resource"] != "shop-dev-mysql" || slices.Contains(codes("databases"), "shop-dev-mysql") || len(codes("envs")) != 3 {
		t.Errorf("with a broken database: %v", doc)
	}
	r = w.must(cliout.ExitOK, append([]string{"env", "list"}, shop...)...)
	if !strings.Contains(r.stdout, "shop-dev-mysql (databases/shop-dev-mysql.yaml) cannot be read") {
		t.Errorf("the broken database is not pointed out:\n%s", r.stdout)
	}
}

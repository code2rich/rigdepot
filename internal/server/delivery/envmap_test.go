// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package delivery_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/envmap"
	"github.com/code2rich/rigdepot/internal/server/access"
	"github.com/code2rich/rigdepot/internal/server/dbx/dbxtest"
	"github.com/code2rich/rigdepot/internal/server/delivery"
)

// envRepo is a repository with environments of the organisation and of product shop, a server,
// two databases and the MCP server that is the channel of one of them.
func envRepo() map[string]string {
	return map[string]string{
		"envs/dev-box.yaml":   "meta: {name: Dev box, scope: org}\ntier: dev\n",
		"envs/shop-test.yaml": "meta: {name: Shop test, summary: Nightly, scope: shop}\ntier: test\n",
		"envs/shop-prod.yaml": "meta: {name: Shop production, scope: shop}\ntier: prod\n",
		"servers/shop-test-app.yaml": "meta: {name: Shop test app, scope: shop}\nenv: shop-test\nhost: app01.shop-test.example.com\n" +
			"access: {level: read}\n",
		"databases/shop-test-mysql.yaml": "meta: {name: Shop test database, scope: shop}\nenv: shop-test\nengine: mysql\nhost: mysql.shop-test.example.com\ndatabase: shop\n",
		// In the organisation's scope, but its environment is the product's.
		"databases/org-reports.yaml": "meta: {name: Reports, scope: org}\nenv: shop-test\nengine: postgres\n",
		"mcp/shop-db.yaml": "meta: {name: Shop test database (queries), when: Querying, scope: shop}\nenv: shop-test\ndatabase: shop-test-mysql\n" +
			"server: {type: stdio, env: {MYSQL_PASSWORD: \"${secret:JIRA_TOKEN}\"}}\n",
	}
}

func describeMap(es []delivery.EnvEntry) []string {
	var out []string
	for _, e := range es {
		s := fmt.Sprintf("%s %s %s", e.Entry.Code, e.Tier, e.Access.State)
		if e.Access.Level != "" {
			s += " " + string(e.Access.Level)
		}
		if len(e.Access.MissingSecrets) > 0 {
			s += " missing=" + strings.Join(e.Access.MissingSecrets, ",")
		}
		for _, ch := range e.Channels {
			s += " via=" + ch.Code
		}
		out = append(out, s)
	}
	return out
}

// A person's map is what they see, by tier and code, with what they can do: a member of shop
// gets the product's environments, an outsider only the organisation's; a database whose
// environment the person does not see still has that environment's tier, never a lower one.
func TestEnvMapIsWhatThePersonSees(t *testing.T) {
	f := newFixture(t, dbxtest.Open(t, dbxtest.SQLiteURL(t)))
	f.importAndPublish(envRepo())
	ctx := context.Background()

	member, err := f.svc.EnvMap(ctx, f.as("member"), map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"dev-box dev no_channel",
		"org-reports test no_channel",
		"shop-test test needs_secret read missing=JIRA_TOKEN",
		"shop-test-app test no_channel",
		"shop-test-mysql test needs_secret read missing=JIRA_TOKEN via=shop-db",
		"shop-prod prod forbidden",
	}
	if got := describeMap(member); !slices.Equal(got, want) {
		t.Errorf("member's map:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if e := member[1]; e.Resource.Name != "Reports" || e.Entry.Name != "Reports" || e.Resource.Scope != resource.ScopeOrg {
		t.Errorf("an entry carries its resource: %+v", e)
	}

	set, err := f.svc.EnvMap(ctx, f.as("member"), map[string]bool{"JIRA_TOKEN": true})
	if err != nil {
		t.Fatal(err)
	}
	if got := describeMap(set)[4]; got != "shop-test-mysql test allowed read via=shop-db" {
		t.Errorf("with the secret set: %s", got)
	}

	outsider, err := f.svc.EnvMap(ctx, f.as("outsider"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := describeMap(outsider), []string{"dev-box dev no_channel", "org-reports test no_channel"}; !slices.Equal(got, want) {
		t.Errorf("outsider's map: %v, want %v", got, want)
	}

	if _, err := f.svc.EnvMap(ctx, access.Actor{}, nil); !errors.Is(err, delivery.ErrDenied) {
		t.Errorf("without a person: %v", err)
	}
}

// Someone who sees no environment gets an empty map, not an error.
func TestEnvMapEmpty(t *testing.T) {
	f := newFixture(t, dbxtest.Open(t, dbxtest.SQLiteURL(t)))
	f.importAndPublish(skill("unit-testing", "org", "recommended"))
	got, err := f.svc.EnvMap(context.Background(), f.as("member"), nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("%v %+v", err, got)
	}
}

// A server whose environment is not published (it was disabled) counts as production.
func TestEnvMapWithoutTheEnvironmentIsGuarded(t *testing.T) {
	f := newFixture(t, dbxtest.Open(t, dbxtest.SQLiteURL(t)))
	f.importAndPublish(envRepo())
	ctx := context.Background()
	r, err := f.cat.Get(ctx, f.as("admin"), "shop-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.cat.Disable(ctx, f.as("admin"), "shop-test", r.ETag(), "moved"); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.EnvMap(ctx, f.as("member"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if e.Entry.Code == "shop-test-app" && (e.Tier != "" || e.Access.State != envmap.StateForbidden) {
			t.Errorf("a server without its environment: %+v", e)
		}
	}
}

// guardedRepo has MCP servers bound to a development, a test and a production environment and
// one bound to none; the environments and the database are optional, so they come only as what
// the MCP servers bound to them need.
func guardedRepo() map[string]string {
	return map[string]string{
		"envs/dev-box.yaml":   "meta: {name: Dev box, scope: org, policy: optional}\ntier: dev\n",
		"envs/shop-test.yaml": "meta: {name: Shop test, scope: shop, policy: optional}\ntier: test\n",
		"envs/shop-prod.yaml": "meta: {name: Shop production, scope: shop, policy: optional}\ntier: prod\n",
		"databases/shop-test-mysql.yaml": "meta: {name: Shop test database, scope: shop, policy: optional}\nenv: shop-test\nengine: mysql\n" +
			"host: mysql.shop-test.example.com\ndatabase: shop\n",
		"mcp/shop-db.yaml": "meta: {name: Shop test database (queries), when: Querying, scope: shop}\nenv: shop-test\ndatabase: shop-test-mysql\n" +
			"server: {type: stdio, env: {MYSQL_PASSWORD: \"${secret:JIRA_TOKEN}\"}}\n",
		"mcp/prod-db.yaml": "meta: {name: Shop production database, when: Never, scope: shop}\nenv: shop-prod\nserver: {type: stdio}\n",
		"mcp/dev-db.yaml":  "meta: {name: Dev box database, when: Querying, scope: org}\nenv: dev-box\nserver: {type: stdio}\n",
		"mcp/jira.yaml":    "meta: {name: Jira, when: Tickets, scope: org}\nserver: {type: stdio}\n",
	}
}

func itemCodes(st delivery.State) []string {
	var out []string
	for _, it := range st.Items {
		s := it.Resource.Code
		if len(it.RequiredBy) > 0 {
			s += "<" + strings.Join(it.RequiredBy, ",")
		}
		out = append(out, s)
	}
	return out
}

// For a command line that does not know environments, the MCP servers bound to test or above
// are left out, with what only they brought along and the secrets only they need; one bound to
// dev or to nothing stays. An MCP server whose environment is no longer published counts as
// production.
func TestWithholdGuarded(t *testing.T) {
	f := newFixture(t, dbxtest.Open(t, dbxtest.SQLiteURL(t)))
	f.importAndPublish(guardedRepo())
	ctx := context.Background()

	st, err := f.svc.Desired(ctx, f.as("member"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"dev-box<dev-db", "dev-db", "jira", "prod-db", "shop-db", "shop-prod<prod-db", "shop-test<shop-db,shop-test-mysql", "shop-test-mysql<shop-db"}
	if got := itemCodes(st); !slices.Equal(got, want) || !slices.Equal(st.Secrets, []string{"JIRA_TOKEN"}) {
		t.Fatalf("desired: %v %v, want %v", got, st.Secrets, want)
	}

	out, withheld, err := f.svc.WithholdGuarded(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if got := itemCodes(out); !slices.Equal(got, []string{"dev-box<dev-db", "dev-db", "jira"}) || len(out.Secrets) != 0 || out.Secrets == nil {
		t.Errorf("without the guarded ones: %v %#v", got, out.Secrets)
	}
	wantWithheld := []delivery.Withheld{{Code: "prod-db", Env: "shop-prod", Tier: resource.TierProd}, {Code: "shop-db", Env: "shop-test", Tier: resource.TierTest}}
	if !slices.Equal(withheld, wantWithheld) {
		t.Errorf("withheld: %+v", withheld)
	}
	if got := itemCodes(st); !slices.Equal(got, want) {
		t.Errorf("the state passed in changed: %v", got)
	}

	// Nothing bound above dev: nothing withheld.
	outsider, err := f.svc.Desired(ctx, f.as("outsider"))
	if err != nil {
		t.Fatal(err)
	}
	if out, withheld, err := f.svc.WithholdGuarded(ctx, outsider); err != nil || len(withheld) != 0 || !slices.Equal(itemCodes(out), itemCodes(outsider)) {
		t.Errorf("outsider: %v %v %v", err, withheld, itemCodes(out))
	}

	// The development environment is disabled: its tier is unknown, and its server goes too.
	r, err := f.cat.Get(ctx, f.as("admin"), "dev-box")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.cat.Disable(ctx, f.as("admin"), "dev-box", r.ETag(), "moved"); err != nil {
		t.Fatal(err)
	}
	st, err = f.svc.Desired(ctx, f.as("member"))
	if err != nil {
		t.Fatal(err)
	}
	out, withheld, err = f.svc.WithholdGuarded(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if got := itemCodes(out); !slices.Equal(got, []string{"jira"}) || len(withheld) != 3 || withheld[0] != (delivery.Withheld{Code: "dev-db", Env: "dev-box"}) {
		t.Errorf("without the development environment: %v %+v", got, withheld)
	}
}

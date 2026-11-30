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

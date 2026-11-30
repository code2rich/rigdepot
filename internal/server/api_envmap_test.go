// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/internal/server/access"
	"github.com/code2rich/rigdepot/internal/server/httpapi"
)

// register registers a resource on the web and publishes it, as the administrator.
func (f *catalogFixture) register(code, kind string, meta, def map[string]any) {
	f.t.Helper()
	rec := f.call("PUT", "/api/v1/resources/"+code+"/draft", testAdmin, jsonBody(map[string]any{"kind": kind, "meta": meta, "definition": def}), nil, http.StatusCreated)
	d := decode[httpapi.Draft](f.t, rec)
	f.call("POST", "/api/v1/resources/"+code+"/publish", testAdmin, []byte(`{}`), map[string]string{"If-Match": d.Etag}, http.StatusCreated)
}

// GET /me/envmap is the caller's environments, servers and databases, within the contract, with
// what they can do, and nothing of a product they are not in. Registering a personal environment
// that is not dev is refused.
func TestMyEnvMapAPI(t *testing.T) {
	f := newCatalogAPI(t)
	ctx := context.Background()
	if _, err := f.app.access.CreateProduct(ctx, access.System, access.NewProduct{Code: "shop", Name: "Shop", Owners: []string{testMember}}); err != nil {
		t.Fatal(err)
	}
	empty := decode[httpapi.EnvMap](t, f.call("GET", "/api/v1/me/envmap", testMember, nil, nil, http.StatusOK))
	if len(empty.Envs)+len(empty.Servers)+len(empty.Databases) != 0 {
		t.Errorf("before anything is published: %+v", empty)
	}

	shop := func(name string) map[string]any { return map[string]any{"name": name, "scope": "shop"} }
	f.register("dev-box", "env", map[string]any{"name": "Dev box"}, map[string]any{"tier": "dev"})
	f.register("shop-test", "env", shop("Shop test"), map[string]any{"tier": "test"})
	f.register("shop-prod", "env", shop("Shop production"), map[string]any{"tier": "prod"})
	f.register("shop-test-app", "server", shop("Shop test app"), map[string]any{"env": "shop-test", "host": "app01.shop-test.example.com"})
	f.register("shop-test-mysql", "database", shop("Shop test database"), map[string]any{"env": "shop-test", "engine": "mysql", "host": "mysql.shop-test.example.com", "database": "shop"})
	mcp := shop("Shop test database (queries)")
	mcp["when"] = "Querying the shop test database"
	f.register("shop-db", "mcp", mcp, map[string]any{"env": "shop-test", "database": "shop-test-mysql",
		"server": map[string]any{"type": "stdio", "command": "mysql-mcp", "env": map[string]any{"MYSQL_PASSWORD": "${secret:SHOP_DB_RO}"}}})

	f.call("GET", "/api/v1/me/envmap", "", nil, nil, http.StatusUnauthorized)
	rec := f.call("GET", "/api/v1/me/envmap", testMember, nil, nil, http.StatusOK)
	if strings.Contains(rec.Body.String(), "${secret:") {
		t.Errorf("the map carries a secret reference: %s", rec.Body)
	}
	m := decode[httpapi.EnvMap](t, rec)
	var envs []string
	for _, e := range m.Envs {
		envs = append(envs, e.Code+" "+string(e.Tier)+" "+string(e.MyAccess.State))
	}
	if want := []string{"dev-box dev no_channel", "shop-test test needs_secret", "shop-prod prod forbidden"}; !slices.Equal(envs, want) {
		t.Errorf("environments: %v, want %v", envs, want)
	}
	if len(m.Servers) != 1 || m.Servers[0].Code != "shop-test-app" || m.Servers[0].Tier != "test" || m.Servers[0].Scope != "shop" ||
		m.Servers[0].Origin == nil || *m.Servers[0].Origin != httpapi.OriginWeb || m.Servers[0].MyAccess.State != "no_channel" {
		t.Errorf("servers: %+v", m.Servers)
	}
	if len(m.Databases) != 1 {
		t.Fatalf("databases: %+v", m.Databases)
	}
	db := m.Databases[0]
	if db.Engine != "mysql" || db.Database == nil || *db.Database != "shop" || len(db.Channels) != 1 || db.Channels[0].Code != "shop-db" ||
		db.MyAccess.State != "needs_secret" || db.MyAccess.Level == nil || *db.MyAccess.Level != "read" ||
		db.MyAccess.MissingSecrets == nil || !slices.Equal(*db.MyAccess.MissingSecrets, []string{"SHOP_DB_RO"}) {
		t.Errorf("database: %+v", db)
	}

	// Someone in no product sees the organisation's environments only.
	other := decode[httpapi.EnvMap](t, f.call("GET", "/api/v1/me/envmap", testMaintainer, nil, nil, http.StatusOK))
	if len(other.Envs) != 1 || other.Envs[0].Code != "dev-box" || len(other.Servers)+len(other.Databases) != 0 {
		t.Errorf("outside the product: %+v", other)
	}

	rec = f.call("PUT", "/api/v1/resources/my-vm/draft", testMember, jsonBody(map[string]any{"kind": "env",
		"meta": map[string]any{"name": "My VM", "scope": "me"}, "definition": map[string]any{"tier": "test"}}), nil, http.StatusBadRequest)
	if p := decode[httpapi.Problem](t, rec); p.Code != "resource.personal_env_not_dev" {
		t.Errorf("a personal test environment: %s", rec.Body)
	}
	f.call("PUT", "/api/v1/resources/my-vm/draft", testMember, jsonBody(map[string]any{"kind": "env",
		"meta": map[string]any{"name": "My VM", "scope": "me"}, "definition": map[string]any{"tier": "dev"}}), nil, http.StatusCreated)
}

// Staging and production entries say that something is there and what it is for, never how to
// reach it: no login, via, accounts, port or channels in the answer, the same as the skill. A
// test entry keeps them.
func TestMyEnvMapGivesNoWayIntoStagingOrProduction(t *testing.T) {
	f := newCatalogAPI(t)
	login := map[string]any{"method": "ssh-key", "user": "deploy", "key": "${secret:SSH_KEY}"}
	accounts := []any{map[string]any{"name": "Operations admin", "user": "ops-admin", "password": "${secret:OPS_PASSWORD}"}}
	dbAccounts := map[string]any{"read": map[string]any{"user": "ai_ro", "password": "${secret:DB_RO}"},
		"write": map[string]any{"user": "app", "password": "${secret:DB_RW}", "ai": false}}
	for _, tier := range []string{"test", "staging", "prod"} {
		env := "shop-" + tier
		f.register(env, "env", map[string]any{"name": env}, map[string]any{"tier": tier, "accounts": accounts})
		f.register(env+"-bastion", "server", map[string]any{"name": env + " bastion"}, map[string]any{"env": env, "host": "jump." + env + ".example.com", "login": login})
		f.register(env+"-app", "server", map[string]any{"name": env + " app"}, map[string]any{"env": env, "host": "app." + env + ".example.com",
			"via": env + "-bastion", "login": login, "paths": []any{map[string]any{"path": "/var/log/shop/"}}})
		f.register(env+"-mysql", "database", map[string]any{"name": env + " database"}, map[string]any{"env": env, "engine": "mysql",
			"host": "mysql." + env + ".example.com", "port": 3306, "database": "shop", "via": env + "-bastion", "accounts": dbAccounts,
			"access": map[string]any{"max_rows": 100}})
		f.register(env+"-db", "mcp", map[string]any{"name": env + " queries", "when": "Querying"}, map[string]any{"env": env, "database": env + "-mysql",
			"server": map[string]any{"type": "stdio", "command": "mysql-mcp"}})
	}
	var raw struct {
		Envs, Servers, Databases []map[string]any
	}
	if err := json.Unmarshal(f.call("GET", "/api/v1/me/envmap", testMember, nil, nil, http.StatusOK).Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	connection := []string{"login", "via", "accounts", "port", "channels"}
	seen := 0
	for _, list := range [][]map[string]any{raw.Envs, raw.Servers, raw.Databases} {
		for _, e := range list {
			seen++
			var shown []string
			for _, k := range connection {
				switch v := e[k].(type) {
				case nil:
				case []any:
					if len(v) > 0 {
						shown = append(shown, k)
					}
				default:
					shown = append(shown, k)
				}
			}
			if a, ok := e["access"].(map[string]any); ok && (a["max_rows"] != nil || a["timeout"] != nil) {
				shown = append(shown, "access limits")
			}
			if e["tier"] == "test" {
				if len(shown) == 0 {
					t.Errorf("%s (test) shows no connection details at all", e["code"])
				}
				continue
			}
			if len(shown) > 0 {
				t.Errorf("%s (%s) shows %v: %v", e["code"], e["tier"], shown, e)
			}
			if e["host"] == nil && e["urls"] == nil {
				t.Errorf("%s (%s) does not even say where it is: %v", e["code"], e["tier"], e)
			}
		}
	}
	if seen != 12 {
		t.Errorf("%d entries, want 12", seen)
	}
}

// A reference to nothing published is refused as request.invalid with one undefined-ref per
// problem, and each says where the resource names the code: the contract requires a field, and
// the console marks the form item with it.
func TestUndefinedReferenceSaysWhere(t *testing.T) {
	f := newCatalogAPI(t)
	f.register("here", "env", map[string]any{"name": "Here"}, map[string]any{"tier": "test"})
	refused := func(code, kind string, def map[string]any) []httpapi.FieldError {
		t.Helper()
		rec := f.call("PUT", "/api/v1/resources/"+code+"/draft", testAdmin, jsonBody(map[string]any{"kind": kind,
			"meta": map[string]any{"name": code, "when": "Always"}, "definition": def}), nil, http.StatusBadRequest)
		p := decode[httpapi.Problem](t, rec)
		if p.Code != "request.invalid" || p.Errors == nil {
			t.Fatalf("%s: %s", code, rec.Body)
		}
		return *p.Errors
	}
	for _, c := range []struct {
		code, kind string
		def        map[string]any
		field      string
	}{
		{"there-app", "server", map[string]any{"env": "nowhere", "host": "app.example.com"}, "env"},
		{"loop", "server", map[string]any{"env": "here", "host": "app.example.com", "via": "loop"}, "via"},
		{"far", "env", map[string]any{"tier": "test", "depends": []any{
			map[string]any{"name": "SMS sandbox", "url": "https://sms.example.com"}, map[string]any{"env": "nowhere"}}}, "depends[1].env"},
		{"here-db", "mcp", map[string]any{"env": "here", "database": "here", "server": map[string]any{"type": "stdio", "command": "db-mcp"}}, "database"},
		{"here-db", "mcp", map[string]any{"env": "here", "database": "gone", "server": map[string]any{"type": "stdio", "command": "db-mcp"}}, "database"},
	} {
		errs := refused(c.code, c.kind, c.def)
		if len(errs) != 1 || errs[0].Code != "undefined-ref" || errs[0].Field != c.field {
			t.Errorf("%s %s: %+v, want one undefined-ref at %q", c.kind, c.code, errs, c.field)
		}
	}
}

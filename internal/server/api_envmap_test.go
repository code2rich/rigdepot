// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package server

import (
	"context"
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

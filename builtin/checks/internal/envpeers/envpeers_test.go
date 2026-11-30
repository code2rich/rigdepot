// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envpeers

import (
	"errors"
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/check/checktest"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { checktest.Main(m) }

func entry(k, code string) *kind.MapEntry { return &kind.MapEntry{Kind: k, Code: code} }

func env(code string, tier resource.Tier, urls ...string) check.Peer {
	e := entry(resource.KindEnv, code)
	e.Env = &kind.EnvEntry{Tier: tier}
	for _, u := range urls {
		e.Env.URLs = append(e.Env.URLs, kind.MapLink{Name: u, URL: u})
	}
	return check.Peer{Ref: resource.Ref{Kind: resource.KindEnv, Code: code}, Map: e}
}

func server(code, env, host string) check.Peer {
	e := entry(resource.KindServer, code)
	e.Server = &kind.ServerEntry{Env: env, Host: host}
	return check.Peer{Ref: resource.Ref{Kind: resource.KindServer, Code: code}, Map: e}
}

func database(code, env, host string) check.Peer {
	e := entry(resource.KindDatabase, code)
	e.Database = &kind.DatabaseEntry{Env: env, Host: host}
	return check.Peer{Ref: resource.Ref{Kind: resource.KindDatabase, Code: code}, Map: e}
}

var peers = check.Peers{
	env("shop-test", resource.TierTest, "https://shop-test.example.com/admin"),
	env("shop-prod", resource.TierProd, "https://Shop.example.com/admin", "https://shop.example.com/", "not a url\x7f"),
	env("pay-prod", resource.TierProd),
	server("shop-test-app", "shop-test", "app01.shop-test.example.com"),
	server("shop-prod-app", "shop-prod", "APP01.shop.example.com."),
	server("shop-prod-bastion", "shop-prod", "app01.shop.example.com"),
	server("orphan", "nowhere", "orphan.example.com"),
	database("shop-prod-db", "shop-prod", "mysql.shop.example.com"),
	database("pay-prod-db", "pay-prod", ""),
	database("shop-test-db", "shop-test", "mysql.shop-test.example.com"),
	{Ref: resource.Ref{Kind: resource.KindEnv, Code: "web-env"}}, // published on the server: no entry
	{Ref: resource.Ref{Kind: resource.KindMCP, Code: "jira"}},
}

func TestIndex(t *testing.T) {
	x := New(peers)
	if x.Empty() || !New(nil).Empty() {
		t.Error("Empty is wrong")
	}
	for code, want := range map[string]resource.Tier{"shop-test": resource.TierTest, "shop-prod": resource.TierProd} {
		if got, ok := x.Tier(code); !ok || got != want {
			t.Errorf("Tier(%s) = %q, %v", code, got, ok)
		}
	}
	for _, code := range []string{"web-env", "shop-test-app", "jira", "missing"} {
		if got, ok := x.Tier(code); ok {
			t.Errorf("Tier(%s) = %q; it is not a known environment", code, got)
		}
	}
	if s, ok := x.Server("shop-test-app"); !ok || s.Host != "app01.shop-test.example.com" {
		t.Errorf("Server = %+v, %v", s, ok)
	}
	if _, ok := x.Server("shop-prod-db"); ok {
		t.Error("a database was taken for a server")
	}
	if d, ok := x.Database("shop-prod-db"); !ok || d.Env != "shop-prod" {
		t.Errorf("Database = %+v, %v", d, ok)
	}
	if _, ok := x.Database("shop-test-app"); ok {
		t.Error("a server was taken for a database")
	}
	if p, ok := x.Lookup("jira"); !ok || p.Ref.Kind != resource.KindMCP {
		t.Errorf("Lookup = %+v, %v", p, ok)
	}
}

func TestProduction(t *testing.T) {
	got := New(peers).Production()
	want := Production{
		Envs:  []string{"pay-prod", "shop-prod"},
		Hosts: []string{"app01.shop.example.com", "mysql.shop.example.com", "shop.example.com"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Production = %+v, want %+v", got, want)
	}
	if got := New(nil).Production(); len(got.Envs) != 0 || len(got.Hosts) != 0 {
		t.Errorf("alone: %+v", got)
	}
}

func TestRead(t *testing.T) {
	files := fstest.MapFS{"shop-db.yaml": {Data: []byte(`meta: {name: x}
env: shop-test
defaults: &d
  user: ai_ro
accounts:
  read: *d
  write: {user: app, ai: false}
tools:
  - {name: query, statement: sql}
  - name: execute
    writes: true
server:
  env:
    MYSQL_HOST: db
    PORT: 3306
`)}}
	f, err := Read(files, "shop-db")
	if err != nil || f == nil {
		t.Fatalf("Read = %v, %v", f, err)
	}
	r := f.Root
	if f.Name != "shop-db.yaml" || r.Get("env").String() != "shop-test" || r.Get("env").Line() != 2 {
		t.Errorf("env = %q at %d", r.Get("env").String(), r.Get("env").Line())
	}
	if u := r.Get("accounts", "read", "user"); u.String() != "ai_ro" {
		t.Errorf("an alias is not followed: %q", u.String())
	}
	if ai, ok := r.Get("accounts", "write", "ai").Bool(); !ok || ai {
		t.Errorf("ai = %v, %v", ai, ok)
	}
	if _, ok := r.Get("accounts", "write", "user").Bool(); ok {
		t.Error("a string read as a boolean")
	}
	tools := r.Get("tools").Items()
	if len(tools) != 2 || tools[1].Line() != 10 || tools[1].Get("name").String() != "execute" {
		t.Errorf("tools = %+v", tools)
	}
	if w, _ := tools[1].Get("writes").Bool(); !w {
		t.Error("writes: true not read")
	}
	pairs := r.Get("server", "env").Pairs()
	if len(pairs) != 2 || pairs[0].Key != "MYSQL_HOST" || pairs[1].Value.String() != "3306" || pairs[1].Value.Line() != 15 {
		t.Errorf("pairs = %+v", pairs)
	}
	missing := r.Get("nope", "deeper")
	if missing.Exists() || missing.Line() != 0 || missing.String() != "" || missing.Items() != nil || missing.Pairs() != nil {
		t.Error("a missing value is not empty")
	}
	if r.Get("tools", "name").Exists() || r.Get("env", "x").Exists() {
		t.Error("Get went into something that is not a mapping")
	}
	if r.Get("tools").String() != "" || r.Get("env").Items() != nil || r.Get("env").Pairs() != nil {
		t.Error("a value read as what it is not")
	}
}

func TestReadNothingToRead(t *testing.T) {
	for name, data := range map[string]string{"not YAML": "meta: [\n", "a list": "- a\n", "empty": "", "a scalar": "x\n"} {
		if f, err := Read(fstest.MapFS{"x.yaml": {Data: []byte(data)}}, "x"); f != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, f, err)
		}
	}
	if f, err := Read(fstest.MapFS{}, "x"); f != nil || err != nil {
		t.Errorf("no file: %+v, %v", f, err)
	}
	if _, err := Read(unreadable{}, "x"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("an unreadable file: %v", err)
	}
}

type unreadable struct{}

func (unreadable) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

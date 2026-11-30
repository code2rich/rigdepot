// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package database

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/kind/kindtest"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { kindtest.Main(m) }

func TestKind(t *testing.T) { kindtest.Run(t, New(), "testdata") }

func parse(t *testing.T, code string) spec {
	t.Helper()
	s, err := New().Parse(resource.Ref{Kind: resource.KindDatabase, Code: code}, os.DirFS("testdata/valid"))
	if err != nil {
		t.Fatal(err)
	}
	return s.(spec)
}

// parseText parses one file on its own, without the schema the core checks first, so that what
// Parse refuses by itself shows.
func parseText(text string) (kind.Spec, error) {
	return New().Parse(resource.Ref{Kind: resource.KindDatabase, Code: "db"}, fstest.MapFS{"db.yaml": {Data: []byte(text)}})
}

// The example of the design reaches the map in full, with the accounts by user name only.
func TestMapEntry(t *testing.T) {
	got := parse(t, "shop-test-mysql").MapEntry()
	want := kind.MapEntry{
		Kind:    resource.KindDatabase,
		Code:    "shop-test-mysql",
		Name:    "商城测试库",
		Summary: "商城的业务库（订单、商品、用户）",
		Database: &kind.DatabaseEntry{
			Env:      "shop-test",
			Engine:   kind.EngineMySQL,
			Version:  "8.0",
			Host:     "mysql.shop-test.example.com",
			Port:     3306,
			Database: "shop",
			Via:      "shop-test-bastion",
			Read:     &kind.DatabaseAccount{User: "ai_ro"},
			Write:    &kind.DatabaseAccount{User: "shop_app", NoAI: true},
			Notes: []string{
				"orders 按 user_id 分 16 张表：orders_00 到 orders_15",
				"金额字段都是「分」，整数",
				"软删除：deleted_at 不为空的行当作不存在",
			},
			Access: kind.DatabaseAccess{Level: kind.LevelRead, MaxRows: 200, Timeout: 30 * time.Second},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", *got.Database, *want.Database)
	}
}

// The entry is the caller's own: changing it changes nothing in the parsed database.
func TestMapEntryIsACopy(t *testing.T) {
	s := parse(t, "shop-test-mysql")
	e := s.MapEntry()
	e.Database.Notes[0] = "changed"
	e.Database.Read.User = "changed"
	e.Database.Write.NoAI = false
	again := s.MapEntry()
	if again.Database.Notes[0] == "changed" || again.Database.Read.User == "changed" || !again.Database.Write.NoAI {
		t.Errorf("changing an entry changed the database: %#v", *again.Database)
	}
}

// The environment and the jump host are references the core checks; the passwords' secrets are
// reported, and nothing else.
func TestRefsAndSecrets(t *testing.T) {
	for _, c := range []struct {
		code          string
		refs, secrets []string
	}{
		{"shop-test-mysql", []string{"shop-test", "shop-test-bastion"}, []string{"SHOP_TEST_DB_RO", "SHOP_TEST_DB_RW"}},
		{"shop-test-pg", []string{"shop-test"}, []string{"SHOP_TEST_DB_RO"}},
		{"shop-test-mongo", []string{"shop-test", "shop-test-bastion"}, nil},
		{"shop-dev-sqlite", []string{"shop-dev"}, nil},
	} {
		s := parse(t, c.code)
		if got := s.Refs(); !slices.Equal(got, c.refs) {
			t.Errorf("%s: Refs = %v, want %v", c.code, got, c.refs)
		}
		if got := s.Secrets(); !slices.Equal(got, c.secrets) {
			t.Errorf("%s: Secrets = %v, want %v", c.code, got, c.secrets)
		}
	}

	// The same secret twice is reported once; a password written as text is not a secret (the
	// rule envcreds reports it).
	s, err := parseText("meta: {name: x}\nenv: shop-test\nengine: postgres\naccounts:\n" +
		"  read: {user: a, password: \"${secret:SHOP_DB}\"}\n  write: {user: b, password: \"${secret:SHOP_DB}\", ai: false}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.(kind.SecretUser).Secrets(); !slices.Equal(got, []string{"SHOP_DB"}) {
		t.Errorf("the same secret twice: Secrets = %v", got)
	}
	s, err = parseText("meta: {name: x}\nenv: shop-test\nengine: postgres\naccounts:\n  read: {user: a, password: hunter2}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.(kind.SecretUser).Secrets(); got != nil {
		t.Errorf("a literal password: Secrets = %v", got)
	}
	if e := s.(kind.Mapper).MapEntry(); e.Database.Read.User != "a" {
		t.Errorf("a literal password: the read account is %#v", e.Database.Read)
	}
}

// Only postgres and mysql take a level left out from the tier. Every other engine is at none,
// whatever the tier, so the map never offers a read the gate could not keep.
func TestLevelLeftOut(t *testing.T) {
	for engine, want := range map[string]kind.Level{
		kind.EnginePostgres: "",
		kind.EngineMySQL:    "",
		kind.EngineSQLite:   kind.LevelNone,
		kind.EngineRedis:    kind.LevelNone,
		kind.EngineMongoDB:  kind.LevelNone,
		kind.EngineOther:    kind.LevelNone,
	} {
		s, err := parseText("meta: {name: x}\nenv: shop-test\nengine: " + engine + "\n")
		if err != nil {
			t.Fatalf("%s: %v", engine, err)
		}
		if got := s.(kind.Mapper).MapEntry().Database.Access.Level; got != want {
			t.Errorf("%s without a level: %q, want %q", engine, got, want)
		}
	}
	if got := parse(t, "shop-dev-sqlite").MapEntry().Database.Access.Level; got != kind.LevelNone {
		t.Errorf("shop-dev-sqlite: %q, want none", got)
	}
}

// Parse refuses on its own what the schema refuses before it, and what the schema cannot see:
// a secret reference outside the two passwords. Each refusal names its field.
func TestParseRefuses(t *testing.T) {
	const head = "meta: {name: x}\nenv: shop-test\n"
	for _, c := range []struct{ name, doc, field string }{
		{"read on redis", head + "engine: redis\naccess: {level: read}\n", "access.level"},
		{"write on sqlite", head + "engine: sqlite\naccess: {level: write}\n", "access.level"},
		{"read on other", head + "engine: other\naccess: {level: read}\n", "access.level"},
		{"a made-up level", head + "engine: mysql\naccess: {level: admin}\n", "access.level"},
		{"the level of a server", head + "engine: mysql\naccess: {level: exec}\n", "access.level"},
		{"no rows", head + "engine: mysql\naccess: {max_rows: 0}\n", "access.max_rows"},
		{"a timeout without a unit", head + "engine: mysql\naccess: {timeout: \"30\"}\n", "access.timeout"},
		{"a timeout in two units", head + "engine: mysql\naccess: {timeout: 1m30s}\n", "access.timeout"},
		{"an unknown engine", head + "engine: oracle\n", "engine"},
		{"no engine", head, "engine"},
		{"no environment", "meta: {name: x}\nengine: mysql\n", "env"},
		{"an environment by name", "meta: {name: x}\nenv: 商城测试\nengine: mysql\n", "env"},
		{"a jump host by name", head + "engine: mysql\nvia: 跳板机\n", "via"},
		{"no name", "meta: {}\nenv: shop-test\nengine: mysql\n", "meta.name"},
		{"a version as a number", head + "engine: mysql\nversion: 8.10\n", "version"},
		{"a host as a URL", head + "engine: mysql\nhost: mysql://db.example.com\n", "host"},
		{"a host with a user", head + "engine: mysql\nhost: ai_ro@db.example.com\n", "host"},
		{"a port too large", head + "engine: mysql\nport: 70000\n", "port"},
		{"an empty database name", head + "engine: mysql\ndatabase: \"\"\n", "database"},
		{"an account without a user", head + "engine: mysql\naccounts: {read: {password: \"${secret:X_RO}\"}}\n", "accounts.read.user"},
		{"a secret in a DSN", head + "engine: mysql\naccounts: {read: {user: a, password: \"mysql://a:${secret:X_RO}@db/shop\"}}\n", "accounts.read.password"},
		{"text after a secret", head + "engine: mysql\naccounts: {read: {user: a, password: \"${secret:X_RO}!\"}}\n", "accounts.read.password"},
		{"two secrets", head + "engine: mysql\naccounts: {write: {user: a, password: \"${secret:X_RO}${secret:X_RW}\"}}\n", "accounts.write.password"},
		{"a lower-case secret", head + "engine: mysql\naccounts: {read: {user: a, password: \"${secret:x_ro}\"}}\n", "accounts.read.password"},
		{"an unclosed secret", head + "engine: mysql\naccounts: {read: {user: a, password: \"${secret:X_RO\"}}\n", "accounts.read.password"},
		{"a secret in the host", head + "engine: mysql\nhost: \"${secret:X_HOST}\"\n", "host"},
		{"a secret in a note", head + "engine: mysql\nnotes: [ok, \"the password is ${secret:X_RO}\"]\n", "notes.1"},
		{"a secret in a user", head + "engine: mysql\naccounts: {read: {user: \"${secret:X_USER}\"}}\n", "accounts.read.user"},
		{"a secret in another account", head + "engine: mysql\naccounts: {admin: {user: a, password: \"${secret:X_RO}\"}}\n", "accounts.admin.password"},
		{"a secret in a field of its own", head + "engine: mysql\nx-dsn: \"mysql://a:${secret:X_RO}@db/shop\"\n", "x-dsn"},
		{"a secret as a key", head + "engine: mysql\nnotes: []\n\"${secret:X_RO}\": 1\n", "${secret:X_RO}"},
		{"a secret through an alias", head + "engine: mysql\naccounts: {read: {user: a, password: &pw \"${secret:X_RO}\"}}\nnotes: [*pw]\n", "notes.0"},
	} {
		_, err := parseText(c.doc)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), " "+c.field+": ") {
			t.Errorf("%s: the refusal does not name %s: %v", c.name, c.field, err)
		}
	}
}

// What the schema allows, Parse takes: each engine with level none, postgres and mysql with every
// level, a timeout in each unit.
func TestParseAccepts(t *testing.T) {
	const head = "meta: {name: x}\nenv: shop-test\n"
	for _, doc := range []string{
		head + "engine: redis\naccess: {level: none}\n",
		head + "engine: other\naccess: {level: none, max_rows: 1}\n",
		head + "engine: postgres\naccess: {level: write, timeout: 500ms}\n",
		head + "engine: mysql\naccess: {level: none, timeout: 2h}\n",
		head + "engine: mysql\nversion: \"8.0\"\nport: 1\nhost: 10.0.0.7\n",
		head + "engine: mysql\nx-team: payments\n",
	} {
		if _, err := parseText(doc); err != nil {
			t.Errorf("%q: %v", doc, err)
		}
	}
}

// The kind is reached through the environment map only.
func TestNoForms(t *testing.T) {
	if f := New().Forms(); len(f) != 0 {
		t.Errorf("Forms = %v; a database is not delivered on its own", f)
	}
	if l := New().Layout(); l != (kind.Layout{Dir: "databases", File: true, Ext: ".yaml"}) {
		t.Errorf("Layout = %#v", l)
	}
}

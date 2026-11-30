// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package repoformat

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
)

// bindKind is a single-file kind of this test: an environment, a database or an MCP server,
// each read from <dir>/<code>.yaml the way the built-in kinds read theirs, with only the fields
// a binding is about.
type bindKind struct{ id, dir string }

func (k bindKind) ID() string          { return k.id }
func (k bindKind) Layout() kind.Layout { return kind.Layout{Dir: k.dir, File: true, Ext: ".yaml"} }
func (bindKind) Forms() []kind.Form    { return nil }

func (bindKind) Schema() []byte {
	return []byte(`{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "required": ["meta"]}`)
}

func (k bindKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	data, err := fs.ReadFile(files, ref.Code+".yaml")
	if err != nil {
		return nil, err
	}
	var doc struct{ Env, Database, Tier string }
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	switch k.id {
	case resource.KindEnv:
		return bindMap{kind.MapEntry{Kind: k.id, Code: ref.Code, Env: &kind.EnvEntry{Tier: resource.Tier(doc.Tier)}}}, nil
	case resource.KindDatabase:
		return bindMap{kind.MapEntry{Kind: k.id, Code: ref.Code, Database: &kind.DatabaseEntry{Env: doc.Env}}}, nil
	}
	return bindChannel{env: doc.Env, database: doc.Database}, nil
}

// bindMap is an environment or a database: an entry of the environment map, and through its
// env, a database refers to its environment.
type bindMap struct{ e kind.MapEntry }

func (s bindMap) MapEntry() kind.MapEntry { return s.e }

func (s bindMap) Refs() []string {
	if s.e.Database != nil && s.e.Database.Env != "" {
		return []string{s.e.Database.Env}
	}
	return nil
}

// bindChannel is an MCP server bound to an environment and a database, as the MCP kind's Spec
// is: it refers to both and tells the core about them in its connection.
type bindChannel struct{ env, database string }

func (s bindChannel) Connection() kind.Connection {
	return kind.Connection{Transport: "stdio", Command: "x", Environment: s.env, Database: s.database}
}

func (s bindChannel) Refs() []string {
	var out []string
	for _, c := range []string{s.env, s.database} {
		if c != "" {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

var (
	_ kind.Mapper    = bindMap{}
	_ kind.Referrer  = bindMap{}
	_ kind.Connector = bindChannel{}
	_ kind.Referrer  = bindChannel{}
)

func bindKinds() *kind.Registry {
	r := kind.NewRegistry()
	r.Register(bindKind{resource.KindEnv, "envs"})
	r.Register(bindKind{resource.KindDatabase, "databases"})
	r.Register(bindKind{resource.KindMCP, "mcp"})
	return r
}

// bindRepo has two environments with a database each, a server that refers to
// nothing, a server bound to each environment, and shop-db, the channel to the database, bound as given.
func bindRepo(binding string) fstest.MapFS {
	return fstest.MapFS{
		brand.RepoConfig:                   {Data: []byte("schema: 1\n")},
		"envs/shop-test.yaml":              {Data: []byte("meta: {name: Shop test}\ntier: test\n")},
		"envs/pay-test.yaml":               {Data: []byte("meta: {name: Pay test}\ntier: test\n")},
		"databases/shop-test-mysql.yaml":   {Data: []byte("meta: {name: Shop test MySQL}\nenv: shop-test\n")},
		"mcp/jira.yaml":                    {Data: []byte("meta: {name: Jira}\n")},
		"mcp/shop-logs.yaml":               {Data: []byte("meta: {name: Shop logs}\nenv: shop-test\n")},
		"mcp/shop-db.yaml":                 {Data: []byte("meta: {name: Shop DB}\n" + binding)},
		"mcp/pay-test-also.yaml":           {Data: []byte("meta: {name: Pay}\nenv: pay-test\n")},
		"databases/pay-test-postgres.yaml": {Data: []byte("meta: {name: Pay test Postgres}\nenv: pay-test\n")},
	}
}

// A server that is the channel to a database has to be bound to that database's environment, and
// its env and database have to be an environment and a database. Otherwise the server fails, and
// nothing else does.
func TestReadChecksWhatAServerIsBoundTo(t *testing.T) {
	cases := []struct {
		name, binding, why string
	}{
		{"bound to the database's environment", "env: shop-test\ndatabase: shop-test-mysql\n", ""},
		{"bound to an environment only", "env: pay-test\n", ""},
		{"the database is in another environment", "env: pay-test\ndatabase: shop-test-mysql\n",
			`database: "shop-test-mysql" belongs to the environment "shop-test", not to "pay-test"`},
		{"the environment is a database", "env: shop-test-mysql\n", `env: "shop-test-mysql" is not an environment but of kind database`},
		{"the database is an environment", "env: shop-test\ndatabase: pay-test\n", `database: "pay-test" is not a database but of kind env`},
		{"the database is a server", "env: shop-test\ndatabase: jira\n", `database: "jira" is not a database but of kind mcp`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo, err := Read(bindRepo(c.binding), Options{Kinds: bindKinds()})
			if err != nil {
				t.Fatal(err)
			}
			var failed []string
			for _, f := range repo.Failed {
				failed = append(failed, f.Path)
				if len(f.Issues) != 1 || f.Issues[0].Code != CodeUndefinedRef || f.Issues[0].File != f.Path || !strings.Contains(f.Issues[0].Message, c.why) {
					t.Errorf("%s: %+v, want one %s issue saying %s", f.Path, f.Issues, CodeUndefinedRef, c.why)
				}
			}
			want := []string(nil)
			if c.why != "" {
				want = []string{"mcp/shop-db.yaml"}
			}
			if !slices.Equal(failed, want) {
				t.Errorf("failed %v, want %v", failed, want)
			}
			if len(repo.Resources)+len(repo.Failed) != 8 {
				t.Errorf("%d resources and %d failures, want 8 in all", len(repo.Resources), len(repo.Failed))
			}
		})
	}
}

// Read alone, a server's binding is not looked at: the other resources are not there.
func TestReadAloneDoesNotCheckBindings(t *testing.T) {
	repo, err := Read(bindRepo("env: pay-test\ndatabase: shop-test-mysql\n"), Options{Kinds: bindKinds(), Alone: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.Failed) != 0 {
		t.Errorf("read alone, failed: %+v", repo.Failed)
	}
}

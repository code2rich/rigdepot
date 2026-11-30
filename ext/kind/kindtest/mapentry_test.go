// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package kindtest

import (
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// envProbe is an environment kind that exists only here: envs/<code>.yaml with a tier, an admin
// address and a shared account. Like the built-in environment, server and database kinds it has
// no forms: it reaches the tools through the environment map.
type envProbe struct{}

type envProbeSpec struct {
	entry  kind.MapEntry
	secret string
}

func (s envProbeSpec) MapEntry() kind.MapEntry {
	e := s.entry
	env := *e.Env
	env.URLs = slices.Clone(env.URLs)
	env.Accounts = slices.Clone(env.Accounts)
	e.Env = &env
	return e
}

func (s envProbeSpec) Secrets() []string {
	if s.secret == "" {
		return nil
	}
	return []string{s.secret}
}

var (
	_ kind.Mapper     = envProbeSpec{}
	_ kind.SecretUser = envProbeSpec{}
)

func (envProbe) ID() string          { return resource.KindEnv }
func (envProbe) Layout() kind.Layout { return kind.Layout{Dir: "envs", File: true, Ext: ".yaml"} }
func (envProbe) Forms() []kind.Form  { return nil }

func (envProbe) Schema() []byte {
	return []byte(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["meta", "tier"],
  "properties": {
    "meta": { "$ref": "../meta.schema.json" },
    "tier": { "type": "string" },
    "admin": { "type": "string" },
    "user": { "type": "string" },
    "password": { "type": "string" }
  }
}`)
}

func (envProbe) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	data, err := fs.ReadFile(files, ref.Code+".yaml")
	if err != nil {
		return nil, err
	}
	s := envProbeSpec{entry: kind.MapEntry{Kind: ref.Kind, Code: ref.Code, Env: &kind.EnvEntry{}}}
	var user string
	for _, line := range strings.Split(string(data), "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.TrimSpace(value)
		if u, err := strconv.Unquote(value); err == nil {
			value = u
		}
		switch key {
		case "name":
			s.entry.Name = value
		case "summary":
			s.entry.Summary = value
		case "tier":
			s.entry.Env.Tier = resource.Tier(value)
		case "admin":
			s.entry.Env.URLs = append(s.entry.Env.URLs, kind.MapLink{Name: "admin", URL: value})
		case "user":
			user = value
		case "password":
			name, ok := strings.CutPrefix(value, "${secret:")
			name, ok2 := strings.CutSuffix(name, "}")
			if !ok || !ok2 {
				return nil, errors.New("password: is not a secret reference")
			}
			s.secret = name
		}
	}
	if !s.entry.Env.Tier.Valid() {
		return nil, errors.New("tier: is not one of dev, test, staging and prod")
	}
	if user != "" {
		s.entry.Env.Accounts = []kind.MapAccount{{Name: "operations", User: user}}
	}
	return s, nil
}

var _ kind.Kind = envProbe{}

// A kind without forms passes the suite when its resources are environment map entries.
func TestMapperKind(t *testing.T) {
	Run(t, envProbe{}, "testdata/mapper")
}

// brokenEnv is the environment probe with its entries changed.
type brokenEnv struct {
	envProbe
	entry func(kind.MapEntry) kind.MapEntry
}

type brokenEnvSpec struct {
	envProbeSpec
	entry func(kind.MapEntry) kind.MapEntry
}

func (s brokenEnvSpec) MapEntry() kind.MapEntry { return s.entry(s.envProbeSpec.MapEntry()) }

func (b brokenEnv) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	s, err := b.envProbe.Parse(ref, files)
	if err != nil {
		return nil, err
	}
	return brokenEnvSpec{s.(envProbeSpec), b.entry}, nil
}

func TestBrokenMapperKindsFailTheirAssertion(t *testing.T) {
	counter := 0
	cases := []struct {
		name  string
		entry func(kind.MapEntry) kind.MapEntry
		want  check
	}{
		{"its entry is another resource's", func(e kind.MapEntry) kind.MapEntry { e.Code = "shop-prod"; return e }, checkMap},
		{"its entry is of another kind", func(e kind.MapEntry) kind.MapEntry { e.Kind = resource.KindServer; return e }, checkMap},
		{"its entry is of a kind the map does not have", func(e kind.MapEntry) kind.MapEntry { e.Kind = "probe"; return e }, checkMap},
		{"its entry has a second part", func(e kind.MapEntry) kind.MapEntry {
			e.Database = &kind.DatabaseEntry{Env: e.Code}
			return e
		}, checkMap},
		{"its entry has no part", func(e kind.MapEntry) kind.MapEntry { e.Env = nil; return e }, checkMap},
		{"its entry has a made-up tier", func(e kind.MapEntry) kind.MapEntry { e.Env.Tier = "uat"; return e }, checkMap},
		{"its entry depends on something that is not a code", func(e kind.MapEntry) kind.MapEntry {
			e.Env.Depends = []kind.EnvDepend{{Env: "Pay Test"}}
			return e
		}, checkMap},
		{"its entry is not named as in the meta", func(e kind.MapEntry) kind.MapEntry { e.Name = "Something else"; return e }, checkMap},
		{"its entry carries a secret reference", func(e kind.MapEntry) kind.MapEntry {
			e.Env.Accounts = []kind.MapAccount{{Name: "operations", User: "ops:${secret:SHOP_TEST_OPS_PASSWORD}"}}
			return e
		}, checkSecrets},
		{"its entry is different every time", func(e kind.MapEntry) kind.MapEntry {
			counter++
			e.Env.Rules = []string{strconv.Itoa(counter)}
			return e
		}, checkDeterministic},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := newRecorder()
			rec.run("suite", func(r reporter) { runSuite(r, brokenEnv{entry: c.entry}, "testdata/mapper") })
			got := rec.checks()
			if got[c.want] == 0 {
				t.Errorf("[%s] did not fail; failed: %v\n%s", c.want, slices.Sorted(maps.Keys(got)), rec)
			}
		})
	}
}

// The levels a server and a database take differ: exec is a server's, write a database's.
func TestMapEntryLevelsByKind(t *testing.T) {
	cases := []struct {
		name  string
		entry kind.MapEntry
		ok    bool
	}{
		{"server, exec", kind.MapEntry{Kind: resource.KindServer, Server: &kind.ServerEntry{Env: "shop-test", Access: kind.ServerAccess{Level: kind.LevelExec}}}, true},
		{"server, unset", kind.MapEntry{Kind: resource.KindServer, Server: &kind.ServerEntry{Env: "shop-test"}}, true},
		{"server, write", kind.MapEntry{Kind: resource.KindServer, Server: &kind.ServerEntry{Env: "shop-test", Access: kind.ServerAccess{Level: kind.LevelWrite}}}, false},
		{"server without environment", kind.MapEntry{Kind: resource.KindServer, Server: &kind.ServerEntry{}}, false},
		{"database, write", kind.MapEntry{Kind: resource.KindDatabase, Database: &kind.DatabaseEntry{Env: "shop-test", Access: kind.DatabaseAccess{Level: kind.LevelWrite}}}, true},
		{"database, exec", kind.MapEntry{Kind: resource.KindDatabase, Database: &kind.DatabaseEntry{Env: "shop-test", Access: kind.DatabaseAccess{Level: kind.LevelExec}}}, false},
		{"database via something that is not a code", kind.MapEntry{Kind: resource.KindDatabase, Database: &kind.DatabaseEntry{Env: "shop-test", Via: "bastion host"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.entry.Code = "shop-thing"
			res := fixtureResource(c.entry.Kind, c.entry.Code)
			rec := newRecorder()
			rec.run("map", func(r reporter) { checkMapEntry(r, res, fixedEntry{c.entry}) })
			if failed := rec.checks()[checkMap] > 0; failed == c.ok {
				t.Errorf("[map] failed: %v, want %v\n%s", failed, !c.ok, rec)
			}
		})
	}
}

type fixedEntry struct{ e kind.MapEntry }

func (f fixedEntry) MapEntry() kind.MapEntry { return f.e }

func fixtureResource(kindID, code string) repoformat.Resource {
	return repoformat.Resource{Bundle: resource.Bundle{Ref: resource.Ref{Kind: kindID, Code: code}}}
}

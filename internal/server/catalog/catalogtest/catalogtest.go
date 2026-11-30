// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package catalogtest gives the catalog's tests resource kinds and check rules. The real ones
// live in builtin/, which the core must not import; these do the least a kind or a rule does,
// in the same shapes: a directory kind (skills/<code>/ with a SKILL.md), a one-document kind
// that refers to secrets and may be bound to an environment and a database (mcp/<code>.yaml), one
// that refers to other resources (workflows/<code>.yaml), and the three kinds of the environment
// map (envs/, servers/ and databases/<code>.yaml), whose Specs are kind.Mapper.
package catalogtest

import (
	"context"
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	extcheck "github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

// Kinds returns a registry with the test kinds.
func Kinds() *kind.Registry {
	r := kind.NewRegistry()
	r.Register(skill{})
	r.Register(mcp{})
	r.Register(workflow{})
	r.Register(env{})
	r.Register(server{})
	r.Register(database{})
	return r
}

// Rules returns rule set version 1: "secrets" (must fix, any line with "password="), the rule
// whose findings can be waived, and "description" (advisory, a resource without "when").
func Rules() extcheck.Ruleset {
	return extcheck.Ruleset{Version: 1, Rules: []extcheck.Rule{description{}, secrets{}}}
}

type skill struct{}

func (skill) ID() string          { return resource.KindSkill }
func (skill) Layout() kind.Layout { return kind.Layout{Dir: "skills"} }
func (skill) Schema() []byte      { return nil }
func (skill) Forms() []kind.Form  { return nil }
func (skill) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	if _, err := fs.Stat(files, "SKILL.md"); err != nil {
		return nil, errors.New("SKILL.md is missing")
	}
	return ref, nil
}

var secretRef = regexp.MustCompile(`\$\{secret:([A-Z][A-Z0-9_]+)\}`)

type mcp struct{}

type mcpSpec struct {
	secrets       []string
	env, database string
}

func (s mcpSpec) Secrets() []string { return s.secrets }

// Connection says what the server is bound to (kind.Connector); nothing else is needed here.
func (s mcpSpec) Connection() kind.Connection {
	return kind.Connection{Transport: "stdio", Environment: s.env, Database: s.database}
}

// Refs lists the environment and the database it is bound to (kind.Referrer).
func (s mcpSpec) Refs() []string {
	var out []string
	for _, c := range []string{s.env, s.database} {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func (mcp) ID() string          { return resource.KindMCP }
func (mcp) Layout() kind.Layout { return kind.Layout{Dir: "mcp", File: true, Ext: ".yaml"} }
func (mcp) Schema() []byte {
	return []byte(`{"type":"object","required":["meta","server"],"properties":{"server":{"type":"object","required":["type"]}}}`)
}
func (mcp) Forms() []kind.Form { return nil }
func (mcp) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	data, err := fs.ReadFile(files, ref.Code+".yaml")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range secretRef.FindAllSubmatch(data, -1) {
		out = append(out, string(m[1]))
	}
	slices.Sort(out)
	var doc struct {
		Env      string `yaml:"env"`
		Database string `yaml:"database"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return mcpSpec{secrets: slices.Compact(out), env: doc.Env, database: doc.Database}, nil
}

type workflow struct{}

type workflowSpec struct{ refs []string }

// Refs is what the catalog reads to list what a resource uses (kind.Referrer).
func (s workflowSpec) Refs() []string { return s.refs }

func (workflow) ID() string          { return resource.KindWorkflow }
func (workflow) Layout() kind.Layout { return kind.Layout{Dir: "workflows", File: true, Ext: ".yaml"} }
func (workflow) Schema() []byte      { return []byte(`{"type":"object","required":["meta","steps"]}`) }
func (workflow) Forms() []kind.Form  { return nil }
func (workflow) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	data, err := fs.ReadFile(files, ref.Code+".yaml")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Steps []struct {
			Use string `yaml:"use"`
		} `yaml:"steps"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var s workflowSpec
	for _, st := range doc.Steps {
		s.refs = append(s.refs, st.Use)
	}
	slices.Sort(s.refs)
	s.refs = slices.Compact(s.refs)
	return s, nil
}

// mapSpec is the Spec of the three kinds of the environment map: its entry, and the codes it
// refers to.
type mapSpec struct {
	entry kind.MapEntry
	refs  []string
}

func (s mapSpec) MapEntry() kind.MapEntry { return s.entry }
func (s mapSpec) Refs() []string          { return s.refs }

// mapDoc is what the environment kinds read: a little of each, enough for the catalog.
type mapDoc struct {
	Meta struct {
		Name    string `yaml:"name"`
		Summary string `yaml:"summary"`
	} `yaml:"meta"`
	Tier    string `yaml:"tier"`
	Env     string `yaml:"env"`
	Via     string `yaml:"via"`
	Host    string `yaml:"host"`
	Engine  string `yaml:"engine"`
	Name    string `yaml:"database"`
	Depends []struct {
		Env string `yaml:"env"`
	} `yaml:"depends"`
	Port     int       `yaml:"port"`
	Accounts yaml.Node `yaml:"accounts"` // a list for an environment, read and write for a database
	Login    struct {
		Method string `yaml:"method"`
		User   string `yaml:"user"`
	} `yaml:"login"`
	Access struct {
		Level   string `yaml:"level"`
		MaxRows int    `yaml:"max_rows"`
	} `yaml:"access"`
}

type account struct {
	Name string `yaml:"name"`
	User string `yaml:"user"`
	AI   *bool  `yaml:"ai"`
}

func readMapDoc(ref resource.Ref, files fs.FS) (mapDoc, error) {
	var doc mapDoc
	data, err := fs.ReadFile(files, ref.Code+".yaml")
	if err != nil {
		return doc, err
	}
	return doc, yaml.Unmarshal(data, &doc)
}

func codes(cs ...string) []string {
	var out []string
	for _, c := range cs {
		if c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

type env struct{}

func (env) ID() string          { return resource.KindEnv }
func (env) Layout() kind.Layout { return kind.Layout{Dir: "envs", File: true, Ext: ".yaml"} }
func (env) Schema() []byte {
	return []byte(`{"type":"object","required":["meta","tier"],"properties":{"tier":{"enum":["dev","test","staging","prod"]}}}`)
}
func (env) Forms() []kind.Form { return nil }
func (env) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	doc, err := readMapDoc(ref, files)
	if err != nil {
		return nil, err
	}
	e := &kind.EnvEntry{Tier: resource.Tier(doc.Tier)}
	var accounts []account
	_ = doc.Accounts.Decode(&accounts)
	for _, a := range accounts {
		e.Accounts = append(e.Accounts, kind.MapAccount{Name: a.Name, User: a.User})
	}
	var refs []string
	for _, d := range doc.Depends {
		e.Depends = append(e.Depends, kind.EnvDepend{Env: d.Env})
		refs = append(refs, d.Env)
	}
	return mapSpec{entry: kind.MapEntry{Kind: resource.KindEnv, Code: ref.Code, Name: doc.Meta.Name, Summary: doc.Meta.Summary, Env: e},
		refs: codes(refs...)}, nil
}

type server struct{}

func (server) ID() string          { return resource.KindServer }
func (server) Layout() kind.Layout { return kind.Layout{Dir: "servers", File: true, Ext: ".yaml"} }
func (server) Schema() []byte {
	return []byte(`{"type":"object","required":["meta","env","host"]}`)
}
func (server) Forms() []kind.Form { return nil }
func (server) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	doc, err := readMapDoc(ref, files)
	if err != nil {
		return nil, err
	}
	e := &kind.ServerEntry{Env: doc.Env, Host: doc.Host, Via: doc.Via, Access: kind.ServerAccess{Level: kind.Level(doc.Access.Level)},
		Login: kind.ServerLogin{Method: doc.Login.Method, User: doc.Login.User}}
	return mapSpec{entry: kind.MapEntry{Kind: resource.KindServer, Code: ref.Code, Name: doc.Meta.Name, Summary: doc.Meta.Summary, Server: e},
		refs: codes(doc.Env, doc.Via)}, nil
}

type database struct{}

func (database) ID() string          { return resource.KindDatabase }
func (database) Layout() kind.Layout { return kind.Layout{Dir: "databases", File: true, Ext: ".yaml"} }
func (database) Schema() []byte {
	return []byte(`{"type":"object","required":["meta","env","engine"]}`)
}
func (database) Forms() []kind.Form { return nil }
func (database) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	doc, err := readMapDoc(ref, files)
	if err != nil {
		return nil, err
	}
	e := &kind.DatabaseEntry{Env: doc.Env, Engine: doc.Engine, Host: doc.Host, Port: doc.Port, Database: doc.Name, Via: doc.Via,
		Access: kind.DatabaseAccess{Level: kind.Level(doc.Access.Level), MaxRows: doc.Access.MaxRows}}
	var accounts struct{ Read, Write *account }
	_ = doc.Accounts.Decode(&accounts)
	for _, a := range []struct {
		in  *account
		out **kind.DatabaseAccount
	}{{accounts.Read, &e.Read}, {accounts.Write, &e.Write}} {
		if a.in != nil {
			*a.out = &kind.DatabaseAccount{User: a.in.User, NoAI: a.in.AI != nil && !*a.in.AI}
		}
	}
	return mapSpec{entry: kind.MapEntry{Kind: resource.KindDatabase, Code: ref.Code, Name: doc.Meta.Name, Summary: doc.Meta.Summary, Database: e},
		refs: codes(doc.Env, doc.Via)}, nil
}

type secrets struct{}

func (secrets) ID() string                  { return "secrets" }
func (secrets) Severity() extcheck.Severity { return extcheck.MustFix }
func (secrets) Applies(string) bool         { return true }
func (secrets) Check(_ context.Context, in extcheck.Input) ([]extcheck.Finding, error) {
	var out []extcheck.Finding
	err := fs.WalkDir(in.Files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(in.Files, p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "password=") {
				out = append(out, extcheck.Finding{Rule: "secrets", Severity: extcheck.MustFix, File: p, Line: i + 1,
					Message: "check.secrets.assignment", Params: map[string]any{"key": "password", "length": 8}})
			}
		}
		return nil
	})
	return out, err
}

type description struct{}

func (description) ID() string                  { return "description" }
func (description) Severity() extcheck.Severity { return extcheck.Advisory }
func (description) Applies(string) bool         { return true }
func (description) Check(_ context.Context, in extcheck.Input) ([]extcheck.Finding, error) {
	if in.Meta.When != "" {
		return nil, nil
	}
	return []extcheck.Finding{{Rule: "description", Severity: extcheck.Advisory, Message: "check.description.no_when"}}, nil
}

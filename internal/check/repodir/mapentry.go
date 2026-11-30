// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package repodir

import (
	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

// The samples of the environment rules compare a resource with the environments, servers and
// databases next to it, which the rules see as Peer.Map. Programs get those entries from the
// kinds (kind.Mapper, through check.FromRepo); this package cannot reach the built-in kinds, so
// it fills in the fields the rules compare straight from the file. It does not validate
// anything: a sample that is not a valid environment simply gets the fields it has.

type mapLink struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

type mapEnv struct {
	Tier    resource.Tier `yaml:"tier"`
	URLs    []mapLink     `yaml:"urls"`
	Depends []struct {
		Env  string `yaml:"env"`
		Name string `yaml:"name"`
		URL  string `yaml:"url"`
		Note string `yaml:"note"`
	} `yaml:"depends"`
	Rules []string `yaml:"rules"`
}

type mapServer struct {
	Env   string `yaml:"env"`
	Host  string `yaml:"host"`
	OS    string `yaml:"os"`
	Role  string `yaml:"role"`
	Via   string `yaml:"via"`
	Login struct {
		Method string `yaml:"method"`
		User   string `yaml:"user"`
	} `yaml:"login"`
	Paths []struct {
		Path string `yaml:"path"`
		Note string `yaml:"note"`
	} `yaml:"paths"`
	Access struct {
		Level kind.Level `yaml:"level"`
		Allow []string   `yaml:"allow"`
	} `yaml:"access"`
}

type mapAccount struct {
	User string `yaml:"user"`
	AI   *bool  `yaml:"ai"`
}

type mapDatabase struct {
	Env      string `yaml:"env"`
	Engine   string `yaml:"engine"`
	Version  string `yaml:"version"`
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Database string `yaml:"database"`
	Via      string `yaml:"via"`
	Accounts struct {
		Read  *mapAccount `yaml:"read"`
		Write *mapAccount `yaml:"write"`
	} `yaml:"accounts"`
	Access struct {
		Level   kind.Level `yaml:"level"`
		MaxRows int        `yaml:"max_rows"`
	} `yaml:"access"`
}

// mapEntry returns the environment-map entry of an environment, a server or a database read
// from its file, or nil for other kinds and for a file that is not a YAML mapping.
func mapEntry(ref resource.Ref, meta resource.Meta, data []byte) *kind.MapEntry {
	e := &kind.MapEntry{Kind: ref.Kind, Code: ref.Code, Name: meta.Name, Summary: meta.Summary}
	switch ref.Kind {
	case resource.KindEnv:
		var f mapEnv
		if yaml.Unmarshal(data, &f) != nil {
			return nil
		}
		env := &kind.EnvEntry{Tier: f.Tier, Rules: f.Rules}
		for _, u := range f.URLs {
			env.URLs = append(env.URLs, kind.MapLink{Name: u.Name, URL: u.URL})
		}
		for _, d := range f.Depends {
			env.Depends = append(env.Depends, kind.EnvDepend{Env: d.Env, Name: d.Name, URL: d.URL, Note: d.Note})
		}
		e.Env = env
	case resource.KindServer:
		var f mapServer
		if yaml.Unmarshal(data, &f) != nil {
			return nil
		}
		e.Server = &kind.ServerEntry{
			Env: f.Env, Host: f.Host, OS: f.OS, Role: f.Role, Via: f.Via,
			Login:  kind.ServerLogin{Method: f.Login.Method, User: f.Login.User},
			Access: kind.ServerAccess{Level: f.Access.Level, Allow: f.Access.Allow},
		}
		for _, p := range f.Paths {
			e.Server.Paths = append(e.Server.Paths, kind.MapPath{Path: p.Path, Note: p.Note})
		}
	case resource.KindDatabase:
		var f mapDatabase
		if yaml.Unmarshal(data, &f) != nil {
			return nil
		}
		db := &kind.DatabaseEntry{
			Env: f.Env, Engine: f.Engine, Version: f.Version, Host: f.Host, Port: f.Port,
			Database: f.Database, Via: f.Via,
			Access: kind.DatabaseAccess{Level: f.Access.Level, MaxRows: f.Access.MaxRows},
		}
		for _, a := range []struct {
			in  *mapAccount
			out **kind.DatabaseAccount
		}{{f.Accounts.Read, &db.Read}, {f.Accounts.Write, &db.Write}} {
			if a.in != nil {
				*a.out = &kind.DatabaseAccount{User: a.in.User, NoAI: a.in.AI != nil && !*a.in.AI}
			}
		}
		e.Database = db
	default:
		return nil
	}
	return e
}

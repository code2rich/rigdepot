// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envref

import (
	"context"
	"net/url"
	"strings"

	"github.com/code2rich/rigdepot/builtin/checks/internal/envpeers"
	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/resource"
)

const id = "envref"

type rule struct{}

// New returns the rule.
func New() check.Rule { return rule{} }

func (rule) ID() string               { return id }
func (rule) Severity() check.Severity { return check.MustFix }
func (rule) Applies(k string) bool {
	switch k {
	case resource.KindEnv, resource.KindServer, resource.KindDatabase, resource.KindMCP:
		return true
	}
	return false
}

// ref is one code the file refers to, the field it is in and the kind it must be.
type ref struct {
	field string
	want  string
	at    envpeers.Node
}

func (r ref) code() string { return r.at.String() }

func (rule) Check(_ context.Context, in check.Input) ([]check.Finding, error) {
	f, err := envpeers.Read(in.Files, in.Ref.Code)
	if err != nil || f == nil {
		return nil, err
	}
	peers := envpeers.New(in.Peers)
	var found []check.Finding
	add := func(sev check.Severity, at envpeers.Node, problem string, params map[string]any) {
		found = append(found, check.Finding{Rule: id, Severity: sev, File: f.Name, Line: at.Line(), Message: "check." + id + "." + problem, Params: params})
	}

	refs := refsOf(in.Ref.Kind, f.Root)
	if !peers.Empty() {
		for _, r := range refs {
			code := r.code()
			if code == "" {
				continue
			}
			kind := in.Ref.Kind
			if code != in.Ref.Code {
				p, ok := peers.Lookup(code)
				if !ok {
					add(check.MustFix, r.at, "missing", map[string]any{"field": r.field, "code": code, "want": r.want})
					continue
				}
				kind = p.Ref.Kind
			}
			if kind != r.want {
				add(check.MustFix, r.at, "wrong_kind", map[string]any{"field": r.field, "code": code, "kind": kind, "want": r.want})
			}
		}
	}

	if in.Ref.Kind == resource.KindServer {
		if via := f.Root.Get("via"); via.String() != "" {
			if chain := cycle(in.Ref.Code, via.String(), peers); chain != "" {
				add(check.MustFix, via, "via_cycle", map[string]any{"chain": chain})
			}
		}
	}

	if in.Ref.Kind == resource.KindMCP {
		found = append(found, checkChannel(f, peers)...)
	}
	return found, nil
}

// refsOf returns the codes a file of the kind refers to.
func refsOf(kind string, root envpeers.Node) []ref {
	switch kind {
	case resource.KindEnv:
		var out []ref
		for _, d := range root.Get("depends").Items() {
			if env := d.Get("env"); env.Exists() {
				out = append(out, ref{field: "depends", want: resource.KindEnv, at: env})
			}
		}
		return out
	case resource.KindServer, resource.KindDatabase:
		return []ref{
			{field: "env", want: resource.KindEnv, at: root.Get("env")},
			{field: "via", want: resource.KindServer, at: root.Get("via")},
		}
	case resource.KindMCP:
		return []ref{
			{field: "env", want: resource.KindEnv, at: root.Get("env")},
			{field: "database", want: resource.KindDatabase, at: root.Get("database")},
		}
	}
	return nil
}

// cycle follows via from the server self, whose own via is first, through the servers among the
// peers. It returns the chain, "a → b → a", when it comes back to self, and "" when it ends, when
// a server on the way is not known, or when it goes round a circle self is not part of (that is
// reported on the servers of the circle).
func cycle(self, first string, peers envpeers.Index) string {
	chain := []string{self}
	seen := map[string]bool{self: true}
	for cur := first; cur != ""; {
		chain = append(chain, cur)
		if cur == self {
			return strings.Join(chain, " → ")
		}
		if seen[cur] {
			return ""
		}
		seen[cur] = true
		s, ok := peers.Server(cur)
		if !ok {
			return ""
		}
		cur = s.Via
	}
	return ""
}

// checkChannel compares an MCP server bound to a database with the database: the environment
// (must fix), and the host and database name its definition connects to (advisory).
func checkChannel(f *envpeers.File, peers envpeers.Index) []check.Finding {
	dbNode := f.Root.Get("database")
	db, ok := peers.Database(dbNode.String())
	if !ok {
		return nil
	}
	var found []check.Finding
	add := func(sev check.Severity, at envpeers.Node, problem string, params map[string]any) {
		found = append(found, check.Finding{Rule: id, Severity: sev, File: f.Name, Line: at.Line(), Message: "check." + id + "." + problem, Params: params})
	}
	env := f.Root.Get("env")
	if env.String() != "" && db.Env != "" && env.String() != db.Env {
		add(check.MustFix, env, "env_mismatch", map[string]any{"env": env.String(), "database": dbNode.String(), "database_env": db.Env})
	}
	hosts, names := connects(f.Root.Get("server"))
	if db.Host != "" && len(hosts) > 0 {
		match := false
		var other []value
		for _, h := range hosts {
			switch {
			case strings.EqualFold(h.text, db.Host):
				match = true
			case db.Via != "" && isLoopback(h.text):
				// Reached through a tunnel to the jump server: the address is local on purpose.
				match = true
			default:
				other = append(other, h)
			}
		}
		if !match {
			add(check.Advisory, other[0].at, "host_mismatch", map[string]any{"host": other[0].text, "database": dbNode.String(), "database_host": db.Host})
		}
	}
	if db.Database != "" && len(names) > 0 {
		match := false
		for _, n := range names {
			match = match || n.text == db.Database
		}
		if !match {
			add(check.Advisory, names[0].at, "name_mismatch", map[string]any{"name": names[0].text, "database": dbNode.String(), "database_name": db.Database})
		}
	}
	return found
}

// value is a host or database name found in an MCP server's definition, and where.
type value struct {
	text string
	at   envpeers.Node
}

// connects returns the hosts and database names an MCP server's definition (its server mapping)
// says it connects to: from environment variables named like MYSQL_HOST or PGDATABASE, from
// arguments such as --host=… or --database …, and from mysql://, postgres:// and similar
// addresses in either. Values with a ${…} reference in them are left out: they are not written
// in the file.
func connects(server envpeers.Node) (hosts, names []value) {
	addDSN := func(s string, at envpeers.Node) bool {
		h, n, ok := parseDSN(s)
		if !ok {
			return false
		}
		if h != "" {
			hosts = append(hosts, value{h, at})
		}
		if n != "" {
			names = append(names, value{n, at})
		}
		return true
	}
	for _, p := range server.Get("env").Pairs() {
		v := p.Value.String()
		if v == "" || strings.Contains(v, "${") || addDSN(v, p.Value) {
			continue
		}
		switch key := strings.ToUpper(p.Key); {
		case strings.HasSuffix(key, "HOST"), strings.HasSuffix(key, "HOSTNAME"):
			hosts = append(hosts, value{v, p.Value})
		case strings.HasSuffix(key, "DATABASE"), strings.HasSuffix(key, "DBNAME"), strings.HasSuffix(key, "DB_NAME"),
			key == "DB", strings.HasSuffix(key, "_DB"):
			names = append(names, value{v, p.Value})
		}
	}
	args := server.Get("args").Items()
	for i, a := range args {
		s := a.String()
		if s == "" || strings.Contains(s, "${") || addDSN(s, a) {
			continue
		}
		flag, v, inline := strings.Cut(s, "=")
		if !inline && i+1 < len(args) && strings.HasPrefix(flag, "--") {
			v = args[i+1].String()
		}
		if v == "" || strings.HasPrefix(v, "-") || strings.Contains(v, "${") {
			continue
		}
		switch flag {
		case "--host", "--hostname":
			hosts = append(hosts, value{v, a})
		case "--database", "--db", "--dbname":
			names = append(names, value{v, a})
		}
	}
	return hosts, names
}

// dsnSchemes are the address schemes of the two engines an MCP server can be the channel of,
// and their common spellings.
var dsnSchemes = map[string]bool{"mysql": true, "mariadb": true, "postgres": true, "postgresql": true}

// parseDSN reads the host and database name of an address such as mysql://ai_ro@db:3306/shop.
func parseDSN(s string) (host, name string, ok bool) {
	u, err := url.Parse(strings.TrimPrefix(s, "jdbc:"))
	if err != nil || !dsnSchemes[strings.ToLower(u.Scheme)] {
		return "", "", false
	}
	return u.Hostname(), strings.Trim(u.Path, "/"), true
}

func isLoopback(h string) bool {
	return h == "localhost" || h == "::1" || strings.HasPrefix(h, "127.")
}

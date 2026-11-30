// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package server

import (
	_ "embed"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

//go:embed schema.json
var schemaJSON []byte

// readCommands are the commands of the read level when a server does not narrow them: commands
// that show what is there and change nothing. Sorted.
var readCommands = []string{
	"cat", "df", "du", "free", "grep", "head", "hostname", "journalctl", "less", "ls",
	"ps", "stat", "tail", "uname", "uptime", "wc", "zcat", "zgrep",
}

// ReadCommands returns the built-in list of the read level's commands, sorted: what an AI may
// run on a server at the read level when the server's access.allow does not narrow it. The
// slice is the caller's own.
func ReadCommands() []string { return slices.Clone(readCommands) }

// New returns the server kind.
func New() kind.Kind { return serverKind{} }

type serverKind struct{}

func (serverKind) ID() string          { return resource.KindServer }
func (serverKind) Layout() kind.Layout { return kind.Layout{Dir: "servers", File: true, Ext: ".yaml"} }
func (serverKind) Schema() []byte      { return slices.Clone(schemaJSON) }

// Forms is empty: a server reaches the tools only through the environment map.
func (serverKind) Forms() []kind.Form { return nil }

// spec is a parsed server.
type spec struct {
	ref     resource.Ref
	entry   kind.ServerEntry
	name    string
	summary string
	secrets []string
}

var (
	_ kind.Referrer   = spec{}
	_ kind.SecretUser = spec{}
	_ kind.Mapper     = spec{}
)

// Refs implements kind.Referrer: the environment and the jump host.
func (s spec) Refs() []string {
	out := []string{s.entry.Env}
	if s.entry.Via != "" {
		out = append(out, s.entry.Via)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Secrets implements kind.SecretUser: the secrets login.key and login.password refer to.
func (s spec) Secrets() []string { return slices.Clone(s.secrets) }

// MapEntry implements kind.Mapper. The entry is a copy: changing it changes nothing here.
func (s spec) MapEntry() kind.MapEntry {
	e := s.entry
	e.Paths = slices.Clone(e.Paths)
	e.Access.Allow = slices.Clone(e.Access.Allow)
	return kind.MapEntry{
		Kind:    resource.KindServer,
		Code:    s.ref.Code,
		Name:    s.name,
		Summary: s.summary,
		Server:  &e,
	}
}

// file is servers/<code>.yaml as written. The schema has checked the shape before Parse runs.
type file struct {
	Meta struct {
		Name    string `yaml:"name"`
		Summary string `yaml:"summary"`
	} `yaml:"meta"`
	Env   string `yaml:"env"`
	Host  string `yaml:"host"`
	OS    string `yaml:"os"`
	Role  string `yaml:"role"`
	Via   string `yaml:"via"`
	Login *struct {
		Method   string  `yaml:"method"`
		User     string  `yaml:"user"`
		Key      *string `yaml:"key"`
		Password *string `yaml:"password"`
	} `yaml:"login"`
	Paths []struct {
		Path string `yaml:"path"`
		Note string `yaml:"note"`
	} `yaml:"paths"`
	Access struct {
		Level string    `yaml:"level"`
		Allow *[]string `yaml:"allow"`
	} `yaml:"access"`
}

// secretMark is how every reference to a secret starts.
const secretMark = "${secret:"

// Parse reads servers/<code>.yaml and checks what the schema cannot. Every problem is reported
// with its field.
func (serverKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	name := ref.Code + ".yaml"
	data, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("%s is not YAML: %w", name, err)
	}
	var problems []string
	walkScalars(&root, nil, func(path []string, isKey bool, value string) {
		if !strings.Contains(value, secretMark) || (!isKey && secretAllowed(path)) {
			return
		}
		problems = append(problems, fmt.Sprintf("%s: a ${secret:…} may only be the value of login.key or login.password; "+
			"anywhere else it would reach the environment map as text", strings.Join(path, ".")))
	})

	var f file
	if err := root.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	s := spec{
		ref:     ref,
		name:    f.Meta.Name,
		summary: f.Meta.Summary,
		entry: kind.ServerEntry{
			Env:    f.Env,
			Host:   f.Host,
			OS:     f.OS,
			Role:   f.Role,
			Via:    f.Via,
			Access: kind.ServerAccess{Level: kind.Level(f.Access.Level)},
		},
	}
	if s.name == "" {
		problems = append(problems, "meta.name: is missing")
	}
	if !resource.ValidCode(f.Env) {
		problems = append(problems, fmt.Sprintf("env: %q is not the code of an environment", f.Env))
	}
	switch {
	case f.Via == "":
	case !resource.ValidCode(f.Via):
		problems = append(problems, fmt.Sprintf("via: %q is not the code of a server", f.Via))
	case f.Via == ref.Code:
		problems = append(problems, "via: the server is its own jump host; a jump host is reached before the server, so it is another server")
	case f.Via == f.Env:
		problems = append(problems, fmt.Sprintf("via: %q is the server's environment; via names the server it is reached through", f.Via))
	}

	if l := f.Login; l != nil {
		s.entry.Login = kind.ServerLogin{Method: l.Method, User: l.User}
		// What belongs to another login method is a mistake, not something to ignore: the
		// server would not be what its author thinks.
		notFor := func(field string, set bool) {
			if set {
				problems = append(problems, fmt.Sprintf("login.%s: the login method is %s, which has no %s", field, l.Method, field))
			}
		}
		switch l.Method {
		case kind.LoginSSHKey, kind.LoginSSHCert:
			notFor("password", l.Password != nil)
		case kind.LoginPassword:
			notFor("key", l.Key != nil)
		case kind.LoginNone:
			notFor("user", l.User != "")
			notFor("key", l.Key != nil)
			notFor("password", l.Password != nil)
		default:
			problems = append(problems, fmt.Sprintf("login.method: %q is none of %s, %s, %s and %s",
				l.Method, kind.LoginSSHKey, kind.LoginSSHCert, kind.LoginPassword, kind.LoginNone))
		}
		for field, v := range map[string]*string{"key": l.Key, "password": l.Password} {
			if v == nil || !strings.Contains(*v, secretMark) {
				continue
			}
			n, err := secretName(*v)
			if err != nil {
				problems = append(problems, fmt.Sprintf("login.%s: %v", field, err))
				continue
			}
			if !slices.Contains(s.secrets, n) {
				s.secrets = append(s.secrets, n)
			}
		}
		slices.Sort(s.secrets)
	}

	for i, p := range f.Paths {
		switch {
		case strings.TrimSpace(p.Path) == "":
			problems = append(problems, fmt.Sprintf("paths.%d.path: is missing", i))
		case slices.ContainsFunc(s.entry.Paths, func(m kind.MapPath) bool { return m.Path == p.Path }):
			problems = append(problems, fmt.Sprintf("paths.%d.path: %q is listed twice", i, p.Path))
		}
		s.entry.Paths = append(s.entry.Paths, kind.MapPath{Path: p.Path, Note: p.Note})
	}

	switch s.entry.Access.Level {
	case "", kind.LevelNone, kind.LevelRead, kind.LevelExec:
	default:
		problems = append(problems, fmt.Sprintf("access.level: %q is none of %s, %s and %s", f.Access.Level, kind.LevelNone, kind.LevelRead, kind.LevelExec))
	}
	if f.Access.Allow != nil {
		allow := *f.Access.Allow
		if len(allow) == 0 {
			problems = append(problems, "access.allow: an empty list allows no command; write level: none for that, or leave allow out for the built-in list")
		}
		for i, c := range allow {
			switch {
			case !slices.Contains(readCommands, c):
				problems = append(problems, fmt.Sprintf("access.allow.%d: %q is not one of the read level's commands (%s); the list can be narrowed, not widened",
					i, c, strings.Join(readCommands, ", ")))
			case slices.Contains(allow[:i], c):
				problems = append(problems, fmt.Sprintf("access.allow.%d: %q is listed twice", i, c))
			}
		}
		s.entry.Access.Allow = slices.Clone(allow)
	}

	if len(problems) > 0 {
		slices.Sort(problems)
		return nil, fmt.Errorf("%s: %s", name, strings.Join(slices.Compact(problems), "; "))
	}
	return s, nil
}

// secretName returns the name of the secret a value refers to. The reference is the whole value:
// put inside a longer text, such as an address, the secret would end up in process lists and
// logs.
func secretName(v string) (string, error) {
	n, ok := strings.CutPrefix(v, secretMark)
	if !ok || !strings.HasSuffix(n, "}") || strings.Contains(n, secretMark) {
		return "", fmt.Errorf("a secret is written ${secret:NAME} as the whole value, and %q is not", v)
	}
	n = strings.TrimSuffix(n, "}")
	if !resource.ValidSecretName(n) {
		return "", fmt.Errorf("%q is not a secret name: an upper-case letter, then 1 to 63 upper-case letters, digits and underscores", n)
	}
	return n, nil
}

// secretAllowed reports whether a value at path may refer to a secret: login.key or
// login.password.
func secretAllowed(path []string) bool {
	return len(path) == 2 && path[0] == "login" && (path[1] == "key" || path[1] == "password")
}

// walkScalars calls fn for every scalar of a YAML document, keys included, with the path to it.
func walkScalars(n *yaml.Node, path []string, fn func(path []string, isKey bool, value string)) {
	switch n.Kind {
	case yaml.DocumentNode:
		for _, c := range n.Content {
			walkScalars(c, path, fn)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i]
			child := append(slices.Clone(path), key.Value)
			fn(child, true, key.Value)
			walkScalars(n.Content[i+1], child, fn)
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			walkScalars(c, append(slices.Clone(path), strconv.Itoa(i)), fn)
		}
	case yaml.ScalarNode:
		fn(path, false, n.Value)
	case yaml.AliasNode:
		if n.Alias != nil {
			walkScalars(n.Alias, path, fn)
		}
	}
}

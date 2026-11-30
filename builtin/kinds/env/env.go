// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package env

import (
	_ "embed"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

//go:embed schema.json
var schemaJSON []byte

// New returns the environment kind.
func New() kind.Kind { return envKind{} }

type envKind struct{}

func (envKind) ID() string          { return resource.KindEnv }
func (envKind) Layout() kind.Layout { return kind.Layout{Dir: "envs", File: true, Ext: ".yaml"} }
func (envKind) Schema() []byte      { return slices.Clone(schemaJSON) }

// Forms: none. An environment reaches the tools through the environment map, which the core
// renders from the entries of every environment, server and database a person gets.
func (envKind) Forms() []kind.Form { return nil }

// spec is a parsed environment.
type spec struct {
	entry   kind.MapEntry
	refs    []string
	secrets []string
}

var (
	_ kind.Mapper     = spec{}
	_ kind.Referrer   = spec{}
	_ kind.SecretUser = spec{}
)

// MapEntry implements kind.Mapper. The entry is the caller's own.
func (s spec) MapEntry() kind.MapEntry {
	e := s.entry
	env := *s.entry.Env
	env.URLs = slices.Clone(env.URLs)
	env.Accounts = slices.Clone(env.Accounts)
	env.Depends = slices.Clone(env.Depends)
	env.Rules = slices.Clone(env.Rules)
	e.Env = &env
	return e
}

// Refs implements kind.Referrer: the environments of the repository this one depends on.
func (s spec) Refs() []string { return slices.Clone(s.refs) }

// Secrets implements kind.SecretUser: the secrets the passwords of the accounts refer to.
func (s spec) Secrets() []string { return slices.Clone(s.secrets) }

// file is envs/<code>.yaml as written.
type file struct {
	Meta struct {
		Name    string `yaml:"name"`
		Summary string `yaml:"summary"`
	} `yaml:"meta"`
	Tier string `yaml:"tier"`
	URLs []struct {
		Name string `yaml:"name"`
		URL  string `yaml:"url"`
	} `yaml:"urls"`
	Accounts []struct {
		Name     string `yaml:"name"`
		User     string `yaml:"user"`
		Password string `yaml:"password"`
	} `yaml:"accounts"`
	Depends []struct {
		Env  string `yaml:"env"`
		Name string `yaml:"name"`
		URL  string `yaml:"url"`
		Note string `yaml:"note"`
	} `yaml:"depends"`
	Rules []string `yaml:"rules"`
}

// secretMark is how every reference to a secret starts. Text that has it anywhere a reference is
// not allowed is refused, also when the reference is malformed.
const secretMark = "${secret:"

// wholeRef is a value that is one reference to a secret and nothing else.
var wholeRef = regexp.MustCompile(`^\$\{secret:([^}]*)\}$`)

// Parse reads envs/<code>.yaml and checks what the schema cannot, and again what it can that the
// environment map depends on: the tier is one of the four, and a secret is only ever the whole
// password of an account. Every problem is reported with its field.
func (envKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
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
	problem := func(field, format string, args ...any) {
		problems = append(problems, field+": "+fmt.Sprintf(format, args...))
	}
	walkScalars(&root, nil, func(path []string, isKey bool, value string) {
		if !strings.Contains(value, secretMark) || (!isKey && isPassword(path)) {
			return
		}
		problem(strings.Join(path, "."), "a ${secret:…} may only be the password of an account (accounts[].password); "+
			"anywhere else it would reach the environment map, and the AI, as text")
	})

	var f file
	if err := root.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if strings.TrimSpace(f.Meta.Name) == "" {
		problem("meta.name", "is missing")
	}
	tier := resource.Tier(f.Tier)
	switch {
	case f.Tier == "":
		problem("tier", "is missing; an environment is one of %s", tierList())
	case !tier.Valid():
		problem("tier", "%q is none of %s; the four are fixed, because the checks decide by them whether something is production", f.Tier, tierList())
	}

	entry := kind.EnvEntry{Tier: tier, Rules: f.Rules}
	for i, u := range f.URLs {
		at := "urls." + strconv.Itoa(i)
		if strings.TrimSpace(u.Name) == "" {
			problem(at+".name", "is missing")
		}
		if err := checkURL(u.URL); err != nil {
			problem(at+".url", "%v", err)
		}
		entry.URLs = append(entry.URLs, kind.MapLink{Name: u.Name, URL: withoutPassword(u.URL)})
	}

	var secrets, accounts []string
	for i, a := range f.Accounts {
		at := "accounts." + strconv.Itoa(i)
		switch {
		case strings.TrimSpace(a.Name) == "":
			problem(at+".name", "is missing")
		case slices.Contains(accounts, a.Name):
			problem(at+".name", "the account %q is listed twice", a.Name)
		}
		accounts = append(accounts, a.Name)
		if strings.TrimSpace(a.User) == "" {
			problem(at+".user", "is missing")
		}
		if strings.Contains(a.Password, secretMark) {
			m := wholeRef.FindStringSubmatch(a.Password)
			switch {
			case m == nil:
				problem(at+".password", "a password refers to a secret as the whole value, \"${secret:NAME}\", never inside a longer text")
			case !resource.ValidSecretName(m[1]):
				problem(at+".password", "%q is not a secret name: an upper-case letter, then 1 to 63 upper-case letters, digits and underscores", m[1])
			case !slices.Contains(secrets, m[1]):
				secrets = append(secrets, m[1])
			}
		}
		// A password without a reference is a literal secret: the check envcreds reports it.
		// Either way it is not part of the entry.
		entry.Accounts = append(entry.Accounts, kind.MapAccount{Name: a.Name, User: a.User})
	}

	var refs []string
	for i, d := range f.Depends {
		at := "depends." + strconv.Itoa(i)
		switch {
		case d.Env != "" && d.Name != "":
			problem(at, "is either an environment of this repository (env) or something outside it (name), not both")
		case d.Env == "" && d.Name == "":
			problem(at, "needs env, the code of an environment of this repository, or name, for something outside it")
		case d.Env != "" && !resource.ValidCode(d.Env):
			problem(at+".env", "%q is not a resource code", d.Env)
		case d.Env == ref.Code:
			problem(at+".env", "an environment does not depend on itself")
		case d.Env != "" && slices.Contains(refs, d.Env):
			problem(at+".env", "the environment %q is listed twice", d.Env)
		case d.Env != "":
			refs = append(refs, d.Env)
		}
		if d.URL != "" {
			if err := checkURL(d.URL); err != nil {
				problem(at+".url", "%v", err)
			}
		}
		entry.Depends = append(entry.Depends, kind.EnvDepend{Env: d.Env, Name: d.Name, URL: withoutPassword(d.URL), Note: d.Note})
	}
	for i, r := range f.Rules {
		if strings.TrimSpace(r) == "" {
			problem("rules."+strconv.Itoa(i), "is empty")
		}
	}

	if len(problems) > 0 {
		slices.Sort(problems)
		return nil, fmt.Errorf("%s: %s", name, strings.Join(slices.Compact(problems), "; "))
	}
	slices.Sort(refs)
	slices.Sort(secrets)
	return spec{
		entry: kind.MapEntry{Kind: resource.KindEnv, Code: ref.Code, Name: f.Meta.Name, Summary: f.Meta.Summary, Env: &entry},
		refs:  refs, secrets: secrets,
	}, nil
}

// isPassword reports whether a value at path is the password of an account, the one field that
// may refer to a secret.
func isPassword(path []string) bool {
	return len(path) == 3 && path[0] == "accounts" && path[2] == "password"
}

func tierList() string {
	var s []string
	for _, t := range resource.Tiers() {
		s = append(s, string(t))
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// checkURL accepts an http or https address with a host.
func checkURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not an http or https address", s)
	}
	return nil
}

// withoutPassword returns the address without the password it may carry: an entry never holds
// one, whatever the checks say about the file. An address without a password is returned as
// written.
func withoutPassword(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.User == nil {
		return s
	}
	if _, set := u.User.Password(); !set {
		return s
	}
	u.User = url.User(u.User.Username())
	return u.String()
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

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package database

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

//go:embed schema.json
var schemaJSON []byte

// New returns the database kind.
func New() kind.Kind { return databaseKind{} }

type databaseKind struct{}

func (databaseKind) ID() string { return resource.KindDatabase }
func (databaseKind) Layout() kind.Layout {
	return kind.Layout{Dir: "databases", File: true, Ext: ".yaml"}
}
func (databaseKind) Schema() []byte { return slices.Clone(schemaJSON) }

// Forms is empty: a database reaches the tools through the environment map (kind.Mapper).
func (databaseKind) Forms() []kind.Form { return nil }

// spec is a parsed database.
type spec struct {
	ref           resource.Ref
	name, summary string
	entry         kind.DatabaseEntry
	secrets       []string
}

var (
	_ kind.Mapper     = spec{}
	_ kind.Referrer   = spec{}
	_ kind.SecretUser = spec{}
)

// MapEntry implements kind.Mapper.
func (s spec) MapEntry() kind.MapEntry {
	e := s.entry
	e.Notes = slices.Clone(e.Notes)
	if e.Read != nil {
		a := *e.Read
		e.Read = &a
	}
	if e.Write != nil {
		a := *e.Write
		e.Write = &a
	}
	return kind.MapEntry{
		Kind:     resource.KindDatabase,
		Code:     s.ref.Code,
		Name:     s.name,
		Summary:  s.summary,
		Database: &e,
	}
}

// Refs implements kind.Referrer: the environment, and the server it is reached through.
func (s spec) Refs() []string {
	out := []string{s.entry.Env}
	if s.entry.Via != "" {
		out = append(out, s.entry.Via)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Secrets implements kind.SecretUser: the secrets the accounts' passwords refer to.
func (s spec) Secrets() []string { return slices.Clone(s.secrets) }

// file is databases/<code>.yaml as written. Optional numbers are pointers, so that a zero
// written in the file is told from one left out.
type file struct {
	Meta struct {
		Name    string `yaml:"name"`
		Summary string `yaml:"summary"`
	} `yaml:"meta"`
	Env      string    `yaml:"env"`
	Engine   string    `yaml:"engine"`
	Version  yaml.Node `yaml:"version"`
	Host     *string   `yaml:"host"`
	Port     *int      `yaml:"port"`
	Database *string   `yaml:"database"`
	Via      string    `yaml:"via"`
	Accounts struct {
		Read  *account `yaml:"read"`
		Write *account `yaml:"write"`
	} `yaml:"accounts"`
	Notes  []string `yaml:"notes"`
	Access struct {
		Level   string `yaml:"level"`
		MaxRows *int   `yaml:"max_rows"`
		Timeout string `yaml:"timeout"`
	} `yaml:"access"`
}

type account struct {
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	AI       *bool  `yaml:"ai"`
}

// engines are the values of engine, in the order the schema lists them.
var engines = []string{kind.EnginePostgres, kind.EngineMySQL, kind.EngineSQLite, kind.EngineRedis, kind.EngineMongoDB, kind.EngineOther}

// gated reports whether a database of the engine can be given an access level other than
// none: only the statements of postgres and mysql can be classified as reading or writing.
func gated(engine string) bool {
	return engine == kind.EnginePostgres || engine == kind.EngineMySQL
}

// secretMark is how every reference to a secret starts. Text that has it anywhere a reference is
// not allowed is refused, also when the reference is malformed.
const secretMark = "${secret:"

// wholeRef is a value that is exactly one reference.
var wholeRef = regexp.MustCompile(`^\$\{secret:([^}]*)\}$`)

// timeoutPattern is how a timeout is written: a whole number and a unit, as the schema says.
var timeoutPattern = regexp.MustCompile(`^[1-9][0-9]*(ms|s|m|h)$`)

// Parse reads databases/<code>.yaml and checks it, including what the schema already checks,
// so that a database is never taken in a shape the environment map cannot use. Every problem
// is reported with its field.
func (databaseKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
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
		if !strings.Contains(value, secretMark) || (!isKey && secretAllowed(path)) {
			return
		}
		problem(strings.Join(path, "."), "a ${secret:…} may only be the whole value of accounts.read.password or accounts.write.password; "+
			"anywhere else it would end up in the environment map the AI reads")
	})

	var f file
	if err := root.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	s := spec{ref: ref, name: f.Meta.Name, summary: f.Meta.Summary}
	e := kind.DatabaseEntry{Env: f.Env, Engine: f.Engine, Via: f.Via, Notes: f.Notes}
	if s.name == "" {
		problem("meta.name", "is missing")
	}
	if !resource.ValidCode(f.Env) {
		problem("env", "%q is not the code of an environment", f.Env)
	}
	if f.Via != "" && !resource.ValidCode(f.Via) {
		problem("via", "%q is not the code of a server", f.Via)
	}
	if !slices.Contains(engines, f.Engine) {
		problem("engine", "%q is none of %s", f.Engine, strings.Join(engines, ", "))
	}

	switch v := f.Version; {
	case v.Kind == 0:
	case v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" || v.Value == "":
		// Unquoted, 8.10 would be the number 8.1.
		problem("version", "%q is not text; quote it, as in version: \"8.0\"", v.Value)
	default:
		e.Version = v.Value
	}
	if f.Host != nil {
		if h := *f.Host; h == "" || strings.ContainsAny(h, "/@") || strings.IndexFunc(h, unicode.IsSpace) >= 0 {
			problem("host", "%q is not a host name or address; write it without a scheme, a user name or a path, and the port under port", h)
		}
		e.Host = *f.Host
	}
	if f.Port != nil {
		if p := *f.Port; p < 1 || p > 65535 {
			problem("port", "%d is not a port: 1 to 65535", p)
		}
		e.Port = *f.Port
	}
	if f.Database != nil {
		if *f.Database == "" {
			problem("database", "is empty")
		}
		e.Database = *f.Database
	}
	for i, n := range f.Notes {
		if strings.TrimSpace(n) == "" {
			problem("notes."+strconv.Itoa(i), "is empty")
		}
	}

	var secrets []string
	readAccount := func(field string, a *account) *kind.DatabaseAccount {
		if a == nil {
			return nil
		}
		if strings.TrimSpace(a.User) == "" {
			problem(field+".user", "is missing")
		}
		if strings.Contains(a.Password, secretMark) {
			secret, err := parseRef(a.Password)
			if err != nil {
				problem(field+".password", "%v", err)
			} else {
				secrets = append(secrets, secret)
			}
		}
		return &kind.DatabaseAccount{User: a.User, NoAI: a.AI != nil && !*a.AI}
	}
	e.Read = readAccount("accounts.read", f.Accounts.Read)
	e.Write = readAccount("accounts.write", f.Accounts.Write)
	slices.Sort(secrets)
	s.secrets = slices.Compact(secrets)

	switch l := kind.Level(f.Access.Level); l {
	case "":
		if !gated(f.Engine) {
			// The tier's default would be read for dev and test; an engine without a gate has
			// none whatever the tier.
			e.Access.Level = kind.LevelNone
		}
	case kind.LevelNone, kind.LevelRead, kind.LevelWrite:
		if l != kind.LevelNone && !gated(f.Engine) {
			problem("access.level", "%q: a database of the engine %q can only be described, and its level is none; only postgres and mysql can be given read or write", l, f.Engine)
		}
		e.Access.Level = l
	default:
		problem("access.level", "%q is none of none, read and write", l)
	}
	if f.Access.MaxRows != nil {
		if *f.Access.MaxRows < 1 {
			problem("access.max_rows", "%d is not a number of rows; it is at least 1", *f.Access.MaxRows)
		}
		e.Access.MaxRows = *f.Access.MaxRows
	}
	if t := f.Access.Timeout; t != "" {
		d, err := time.ParseDuration(t)
		if !timeoutPattern.MatchString(t) || err != nil {
			problem("access.timeout", "%q is not a duration such as 30s or 2m", t)
		}
		e.Access.Timeout = d
	}

	if len(problems) > 0 {
		slices.Sort(problems)
		return nil, fmt.Errorf("%s: %s", name, strings.Join(slices.Compact(problems), "; "))
	}
	s.entry = e
	return s, nil
}

// secretAllowed reports whether the value at path may refer to a secret: the password of the
// read or the write account.
func secretAllowed(path []string) bool {
	return len(path) == 3 && path[0] == "accounts" && (path[1] == "read" || path[1] == "write") && path[2] == "password"
}

// parseRef reads a value that refers to a secret, which has to be exactly ${secret:NAME}, and
// returns the name.
func parseRef(v string) (string, error) {
	m := wholeRef.FindStringSubmatch(v)
	switch {
	case m == nil:
		return "", errors.New(`a password that refers to a secret is exactly "${secret:NAME}", nothing before or after it; ` +
			"spliced into a connection string it would end up in process lists and logs")
	case !resource.ValidSecretName(m[1]):
		return "", fmt.Errorf("%q is not a secret name: an upper-case letter, then 1 to 63 upper-case letters, digits and underscores", m[1])
	}
	return m[1], nil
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

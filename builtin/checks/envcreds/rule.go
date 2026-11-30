// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envcreds

import (
	"context"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/builtin/checks/internal/credshape"
	"github.com/code2rich/rigdepot/builtin/checks/internal/textlines"
	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/resource"
)

const id = "envcreds"

type rule struct{}

// New returns the rule.
func New() check.Rule { return rule{} }

func (rule) ID() string               { return id }
func (rule) Severity() check.Severity { return check.MustFix }

func (rule) Applies(kind string) bool {
	switch kind {
	case resource.KindEnv, resource.KindServer, resource.KindDatabase, resource.KindMCP:
		return true
	}
	return false
}

// wholeRef is a value that is exactly one reference to a secret.
var wholeRef = regexp.MustCompile(`^\$\{secret:` + strings.Trim(resource.SecretNamePattern, "^$") + `\}$`)

// anyRef is a reference to a secret anywhere in a text; the name is the first group.
var anyRef = regexp.MustCompile(`\$\{secret:([A-Z][A-Z0-9_]{1,63})\}`)

// urlUserinfo is the part of a URL between "scheme://" and "@": the second group. It stops at
// the first character that ends an authority, so an "@" further on in a path is not taken.
var urlUserinfo = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*)://([^/\s@?#"'<>]+)@`)

// mysqlDSN is the connection string of the Go MySQL driver: user:password@tcp(host)/db.
var mysqlDSN = regexp.MustCompile(`(?:^|[\s"'=,(\[])[^\s:/@"'=,(\[]+:[^\s@/"']+@(?:tcp|unix)\(`)

// envPassword is the name of an environment variable that holds a password.
var envPassword = regexp.MustCompile(`(?i)(password|passwd|pwd|(^|_)pass)$`)

// span is the lines of a value already reported, so that one credential gets one finding.
type span struct {
	file     string
	from, to int
}

type report struct {
	found []check.Finding
	spans []span
}

func (r *report) add(file string, line int, problem string, params map[string]any) {
	r.found = append(r.found, check.Finding{
		Rule:     id,
		Severity: check.MustFix,
		File:     file,
		Line:     line,
		Message:  "check." + id + "." + problem,
		Params:   params,
	})
}

func (r *report) covered(file string, line int) bool {
	return slices.ContainsFunc(r.spans, func(s span) bool { return s.file == file && s.from <= line && line <= s.to })
}

func (rule) Check(_ context.Context, in check.Input) ([]check.Finding, error) {
	var r report
	docs := map[string]*yaml.Node{} // the parsed files, by path; absent when not YAML
	err := fs.WalkDir(in.Files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(in.Files, p)
		if err != nil {
			return err
		}
		var doc yaml.Node
		if yaml.Unmarshal(data, &doc) == nil && len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode {
			docs[p] = doc.Content[0]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	bound := in.Ref.Kind != resource.KindMCP
	for _, root := range docs {
		if in.Ref.Kind == resource.KindMCP && (isText(value(root, "env")) || isText(value(root, "database"))) {
			bound = true
		}
	}

	// Credential fields, in the files that are YAML.
	for _, p := range sortedKeys(docs) {
		root := docs[p]
		switch {
		case in.Ref.Kind == resource.KindMCP && !bound:
			sharedInMeta(&r, p, root, in.Repo.SharedSecrets)
		case in.Ref.Kind == resource.KindMCP:
			for _, kv := range pairs(value(value(root, "server"), "env")) {
				if envPassword.MatchString(kv[0].Value) {
					field(&r, p, "server.env."+kv[0].Value, kv[1])
				}
			}
		default:
			walk(root, "", func(path string, key, val *yaml.Node) {
				name := strings.ToLower(key.Value)
				if name == "password" || name == "passwd" || (in.Ref.Kind == resource.KindServer && path == "login.key") {
					field(&r, p, path, val)
				}
			})
		}
	}

	// What can be seen line by line.
	err = textlines.Each(in.Files, func(file string, line int, text string) {
		if r.covered(file, line) {
			return
		}
		if !bound {
			for _, name := range refsTo(text, in.Repo.SharedSecrets) {
				r.add(file, line, "shared_unbound", map[string]any{"secret": name})
			}
		}
		if hasURLPassword(text) {
			r.add(file, line, "url_password", nil)
			return
		}
		if bound {
			for _, m := range credshape.Find(text) {
				r.add(file, line, "token_like", map[string]any{"kind": m.Kind, "masked": m.Prefix + "…", "length": m.End - m.Start})
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return r.found, nil
}

// field reports a credential field whose value is not exactly one reference. A field left empty
// holds nothing to leak; a mapping or a list there is the schema's to refuse.
func field(r *report, file, path string, val *yaml.Node) {
	if val == nil || val.Kind != yaml.ScalarNode || val.Tag == "!!null" || val.Value == "" {
		return
	}
	if wholeRef.MatchString(val.Value) {
		return
	}
	to := val.Line
	if val.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		// A block scalar starts on the line after its indicator.
		to += strings.Count(strings.TrimSuffix(val.Value, "\n"), "\n") + 1
	}
	r.spans = append(r.spans, span{file, val.Line, to})
	r.add(file, val.Line, "literal", map[string]any{"field": path})
}

// sharedInMeta reports shared secrets listed under meta.secrets of an MCP server that is not
// bound to an environment. References in the text are found line by line.
func sharedInMeta(r *report, file string, root *yaml.Node, shared []string) {
	list := value(value(root, "meta"), "secrets")
	if list == nil || list.Kind != yaml.SequenceNode {
		return
	}
	for _, item := range list.Content {
		if item.Kind == yaml.ScalarNode && slices.Contains(shared, item.Value) {
			r.add(file, item.Line, "shared_unbound", map[string]any{"secret": item.Value})
		}
	}
}

// refsTo returns the shared secrets a line refers to with ${secret:NAME}, each once, in order.
func refsTo(text string, shared []string) []string {
	if len(shared) == 0 {
		return nil
	}
	var out []string
	for _, m := range anyRef.FindAllStringSubmatch(text, -1) {
		if slices.Contains(shared, m[1]) && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// hasURLPassword reports whether a line has a URL whose user information carries a password, a
// reference among them, or a MySQL connection string with one.
func hasURLPassword(text string) bool {
	for _, m := range urlUserinfo.FindAllStringSubmatch(text, -1) {
		user, pass, ok := strings.Cut(m[2], ":")
		if strings.Contains(m[2], "${secret:") || (ok && pass != "" && user != "") {
			return true
		}
	}
	return mysqlDSN.MatchString(text)
}

// walk calls fn for every key of every mapping under n, with the key's dotted path; list items
// are numbered from 0.
func walk(n *yaml.Node, path string, fn func(path string, key, val *yaml.Node)) {
	join := func(name string) string {
		if path == "" {
			return name
		}
		return path + "." + name
	}
	switch n.Kind {
	case yaml.MappingNode:
		for _, kv := range pairs(n) {
			p := join(kv[0].Value)
			fn(p, kv[0], kv[1])
			walk(kv[1], p, fn)
		}
	case yaml.SequenceNode:
		for i, item := range n.Content {
			walk(item, join(strconv.Itoa(i)), fn)
		}
	}
}

// pairs returns the key and value nodes of a mapping; nothing for anything else.
func pairs(m *yaml.Node) [][2]*yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	out := make([][2]*yaml.Node, 0, len(m.Content)/2)
	for i := 0; i+1 < len(m.Content); i += 2 {
		out = append(out, [2]*yaml.Node{m.Content[i], m.Content[i+1]})
	}
	return out
}

// value returns the value of a key in a mapping, or nil.
func value(m *yaml.Node, key string) *yaml.Node {
	for _, kv := range pairs(m) {
		if kv[0].Value == key {
			return kv[1]
		}
	}
	return nil
}

func isText(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag != "!!null" && strings.TrimSpace(n.Value) != ""
}

func sortedKeys(m map[string]*yaml.Node) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

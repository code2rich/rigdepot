// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/code2rich/rigdepot/ext/kind"
)

// The contract spells out the definitions of the three environment kinds (EnvDefinition,
// ServerDefinition, DatabaseDefinition) so that the console and the server have their shape. The
// repository Schema of each kind (builtin/kinds/<kind>/schema.json, published under
// schema/repo/v1/kinds/) is the original; the tests
// here compare the two field by field, and compare the environment map's entries with the Go
// entries (ext/kind.MapEntry) the server builds them from.

// envKinds maps each kind to its definition in the contract.
var envKinds = map[string]string{"env": "EnvDefinition", "server": "ServerDefinition", "database": "DatabaseDefinition"}

// shape is what both sides say about a value, normalised so that they can be compared: what a
// JSON Schema and an OpenAPI schema can both say, without descriptions and without the
// combinators (oneOf, if/then) that the contract states in words instead.
type shape struct {
	Type        string            `json:"type,omitempty"`
	Secret      bool              `json:"secret,omitempty"` // a whole ${secret:NAME} reference
	Enum        []string          `json:"enum,omitempty"`
	Pattern     string            `json:"pattern,omitempty"`
	MinLength   uint64            `json:"min_length,omitempty"`
	MaxLength   uint64            `json:"max_length,omitempty"`
	Minimum     *float64          `json:"minimum,omitempty"`
	Maximum     *float64          `json:"maximum,omitempty"`
	UniqueItems bool              `json:"unique_items,omitempty"`
	Required    []string          `json:"required,omitempty"`
	Props       map[string]*shape `json:"props,omitempty"`
	Items       *shape            `json:"items,omitempty"`
}

// repoSchemas reads a kind's repository Schema and the metadata Schema it refers to.
type repoSchemas struct {
	docs map[string]map[string]any // by file name
}

func readJSON(t *testing.T, file string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(file))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return doc
}

const metaSchemaFile = "../schema/repo/v1/meta.schema.json"

// kindSchemaFile is the published copy of a kind's Schema, which gen keeps identical to the
// original in builtin/kinds/<kind>/schema.json; its $refs are relative to where it is published.
func kindSchemaFile(k string) string { return "../schema/repo/v1/kinds/" + k + ".schema.json" }

// resolve follows a $ref inside doc (file) and merges the referring node's other keywords over
// the target, as draft 2020-12 applies both. It returns the node and the file it lives in.
func (r repoSchemas) resolve(t *testing.T, file string, node map[string]any) (map[string]any, string, string) {
	t.Helper()
	ref, _ := node["$ref"].(string)
	if ref == "" {
		return node, file, ""
	}
	target, pointer, _ := strings.Cut(ref, "#")
	if target != "" {
		file = filepath.ToSlash(filepath.Join(filepath.Dir(file), target))
	}
	doc, ok := r.docs[file]
	if !ok {
		t.Fatalf("%s: unknown schema file", file)
	}
	var cur any = doc
	for _, part := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		if part == "" {
			continue
		}
		m, _ := cur.(map[string]any)
		cur = m[part]
	}
	m, ok := cur.(map[string]any)
	if !ok {
		t.Fatalf("%s: $ref %s does not resolve", file, ref)
	}
	resolved, file, _ := r.resolve(t, file, m)
	merged := maps.Clone(resolved)
	for k, v := range node {
		if k != "$ref" {
			merged[k] = v
		}
	}
	return merged, file, pointer
}

func (r repoSchemas) shape(t *testing.T, file string, node map[string]any) *shape {
	t.Helper()
	node, file, pointer := r.resolve(t, file, node)
	if strings.HasSuffix(pointer, "/secretValue") {
		return &shape{Type: "string", Secret: true}
	}
	s := &shape{}
	s.Type, _ = node["type"].(string)
	for _, v := range asSlice(node["enum"]) {
		s.Enum = append(s.Enum, fmt.Sprint(v))
	}
	if s.Type == "" && len(s.Enum) > 0 {
		s.Type = "string"
	}
	s.Pattern, _ = node["pattern"].(string)
	s.MinLength = uint64(number(node["minLength"]))
	s.MaxLength = uint64(number(node["maxLength"]))
	if v, ok := node["minimum"].(float64); ok {
		s.Minimum = &v
	}
	if v, ok := node["maximum"].(float64); ok {
		s.Maximum = &v
	}
	s.UniqueItems, _ = node["uniqueItems"].(bool)
	for _, v := range asSlice(node["required"]) {
		s.Required = append(s.Required, fmt.Sprint(v))
	}
	if props, ok := node["properties"].(map[string]any); ok {
		s.Props = map[string]*shape{}
		for name, p := range props {
			s.Props[name] = r.shape(t, file, p.(map[string]any))
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		s.Items = r.shape(t, file, items)
	}
	return s.normal()
}

func asSlice(v any) []any { s, _ := v.([]any); return s }

func number(v any) float64 { f, _ := v.(float64); return f }

func openAPIShape(ref *openapi3.SchemaRef) *shape {
	if strings.HasSuffix(ref.Ref, "/SecretRef") {
		return &shape{Type: "string", Secret: true}
	}
	v := ref.Value
	s := &shape{Pattern: v.Pattern, MinLength: v.MinLength, Minimum: v.Min, Maximum: v.Max, UniqueItems: v.UniqueItems, Required: slices.Clone(v.Required)}
	if v.Type != nil && len(*v.Type) == 1 {
		s.Type = (*v.Type)[0]
	}
	if v.MaxLength != nil {
		s.MaxLength = *v.MaxLength
	}
	for _, e := range v.Enum {
		s.Enum = append(s.Enum, fmt.Sprint(e))
	}
	if len(v.Properties) > 0 {
		s.Props = map[string]*shape{}
		for name, p := range v.Properties {
			s.Props[name] = openAPIShape(p)
		}
	}
	if v.Items != nil {
		s.Items = openAPIShape(v.Items)
	}
	return s.normal()
}

func (s *shape) normal() *shape {
	slices.Sort(s.Enum)
	slices.Sort(s.Required)
	return s
}

// diffShapes lists every difference between the repository's shape and the contract's, by path.
func diffShapes(at string, repo, api *shape) []string {
	var out []string
	if (repo == nil) != (api == nil) {
		return []string{fmt.Sprintf("%s: in the repository Schema %v, in the contract %v", at, repo != nil, api != nil)}
	}
	if repo == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(repo.Props)) {
		if _, ok := api.Props[name]; !ok {
			out = append(out, fmt.Sprintf("%s.%s: in the repository Schema, not in the contract", at, name))
			continue
		}
		out = append(out, diffShapes(at+"."+name, repo.Props[name], api.Props[name])...)
	}
	for _, name := range slices.Sorted(maps.Keys(api.Props)) {
		if _, ok := repo.Props[name]; !ok {
			out = append(out, fmt.Sprintf("%s.%s: in the contract, not in the repository Schema", at, name))
		}
	}
	out = append(out, diffShapes(at+"[]", repo.Items, api.Items)...)
	r, a := *repo, *api
	r.Props, a.Props, r.Items, a.Items = nil, nil, nil, nil
	if !reflect.DeepEqual(r, a) {
		rj, _ := json.Marshal(r)
		aj, _ := json.Marshal(a)
		out = append(out, fmt.Sprintf("%s: repository Schema says %s, contract says %s", at, rj, aj))
	}
	return out
}

func loadRepoSchemas(t *testing.T) repoSchemas {
	t.Helper()
	r := repoSchemas{docs: map[string]map[string]any{metaSchemaFile: readJSON(t, metaSchemaFile)}}
	for k := range envKinds {
		r.docs[kindSchemaFile(k)] = readJSON(t, kindSchemaFile(k))
	}
	return r
}

// TestEnvDefinitionsMatchRepositorySchemas compares each definition in the contract with the
// kind's repository Schema: the same fields at every depth, the same required ones, the same
// types, enumerations, patterns and bounds. The repository Schema is the original. Two
// differences are deliberate and allowed: the contract has no meta (it is a field of its own in
// putDraft), and a field the repository writes as a secretValue is a SecretRef in the contract,
// which refuses a literal secret outright where the repository leaves it to the envcreds check.
func TestEnvDefinitionsMatchRepositorySchemas(t *testing.T) {
	doc := load(t, Spec)
	repo := loadRepoSchemas(t)
	for _, k := range slices.Sorted(maps.Keys(envKinds)) {
		file := kindSchemaFile(k)
		root := repo.shape(t, file, repo.docs[file])
		delete(root.Props, "meta")
		root.Required = slices.DeleteFunc(root.Required, func(s string) bool { return s == "meta" })
		api := openAPIShape(doc.Components.Schemas[envKinds[k]])
		if len(root.Props) < 5 {
			t.Fatalf("%s: only %d fields read from the repository Schema", k, len(root.Props))
		}
		for _, d := range diffShapes(envKinds[k], root, api) {
			t.Error(d)
		}
	}
}

// TestShapeDiffCatchesDrift keeps the comparison above from passing by accident: a renamed
// field, a lost enumeration value and a changed pattern are each reported.
func TestShapeDiffCatchesDrift(t *testing.T) {
	doc := load(t, Spec)
	repo := loadRepoSchemas(t)
	file := kindSchemaFile("database")
	base := func() *shape {
		s := repo.shape(t, file, repo.docs[file])
		delete(s.Props, "meta")
		s.Required = slices.DeleteFunc(s.Required, func(s string) bool { return s == "meta" })
		return s
	}
	api := openAPIShape(doc.Components.Schemas["DatabaseDefinition"])
	if d := diffShapes("db", base(), api); len(d) != 0 {
		t.Fatalf("the unchanged schemas differ: %v", d)
	}
	renamed := base()
	renamed.Props["hostname"] = renamed.Props["host"]
	delete(renamed.Props, "host")
	lostEnum := base()
	lostEnum.Props["engine"].Enum = lostEnum.Props["engine"].Enum[1:]
	pattern := base()
	pattern.Props["access"].Props["timeout"].Pattern = "^[0-9]+s$"
	secret := base()
	secret.Props["accounts"].Props["read"].Props["password"].Secret = false
	for name, s := range map[string]*shape{"renamed": renamed, "lost enum": lostEnum, "pattern": pattern, "secret": secret} {
		if d := diffShapes("db", s, api); len(d) == 0 {
			t.Errorf("%s: no difference reported", name)
		}
	}
}

// TestEnvRegistrationExamplesPassRepositorySchemas checks the registration examples of putDraft
// against the repository Schemas themselves: what the console sends must be a file the
// repository would accept.
func TestEnvRegistrationExamplesPassRepositorySchemas(t *testing.T) {
	doc := load(t, Spec)
	repo := loadRepoSchemas(t)
	c := jsonschema.NewCompiler()
	ids := map[string]string{}
	for file, d := range repo.docs {
		id, _ := d["$id"].(string)
		if err := c.AddResource(id, d); err != nil {
			t.Fatal(err)
		}
		ids[file] = id
	}
	examples := examplesOf(findOperation(t, doc, "putDraft").op.RequestBody.Value.Content.Get("application/json"))
	for k := range envKinds {
		sch, err := c.Compile(ids[kindSchemaFile(k)])
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		body, _ := normalize(t, examples[k]).(map[string]any)
		file, _ := body["definition"].(map[string]any)
		file = maps.Clone(file)
		file["meta"] = body["meta"]
		if err := sch.Validate(file); err != nil {
			t.Errorf("putDraft example %s is not a valid %s file: %v", k, k, err)
		}
	}
}

// goFieldName is the JSON name the contract gives a field of the Go map entries.
func goFieldName(name string) string {
	switch name {
	case "URLs":
		return "urls"
	case "URL":
		return "url"
	case "OS":
		return "os"
	case "NoAI":
		return "ai" // the contract states it positively: ai is !NoAI
	}
	var b strings.Builder
	for i, r := range name {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// diffGo lists the differences between a Go struct of the map entries and the contract's object:
// every Go field must be in the contract, and every field of the contract must be in Go or in
// extra (what the server adds: scope, the caller's access…), keyed by path.
func diffGo(at string, typ reflect.Type, ref *openapi3.SchemaRef, extra map[string]bool, moved map[string]string) []string {
	var out []string
	props := ref.Value.Properties
	seen := map[string]bool{}
	for f := range typ.Fields() {
		name := goFieldName(f.Name)
		if to, ok := moved[at+"."+f.Name]; ok {
			name = to
		}
		path := at + "." + name
		prop := lookup(props, name)
		if prop == nil {
			out = append(out, fmt.Sprintf("%s (Go %s.%s): not in the contract", path, typ.Name(), f.Name))
			continue
		}
		seen[name] = true
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice {
			if ft.Kind() == reflect.Slice {
				prop = prop.Value.Items
			}
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct && ft.PkgPath() == typ.PkgPath() {
			out = append(out, diffGo(path, ft, prop, extra, moved)...)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if !seen[name] && !extra[at+"."+name] && !movedParent(moved, at+"."+name) {
			out = append(out, fmt.Sprintf("%s.%s: in the contract, not in the Go entry", at, name))
		}
	}
	return out
}

// lookup finds a field by a dotted name ("accounts.read") in nested properties.
func lookup(props openapi3.Schemas, name string) *openapi3.SchemaRef {
	head, rest, nested := strings.Cut(name, ".")
	p := props[head]
	if !nested || p == nil {
		return p
	}
	return lookup(p.Value.Properties, rest)
}

func movedParent(moved map[string]string, path string) bool {
	for from, to := range moved {
		if path == from[:strings.LastIndex(from, ".")]+"."+strings.Split(to, ".")[0] {
			return true
		}
	}
	return false
}

// TestEnvMapMatchesGoEntries compares the environment map of the contract with ext/kind's map
// entries, which ENV1-01 defined and the server turns into the answer of getMyEnvMap.
func TestEnvMapMatchesGoEntries(t *testing.T) {
	doc := load(t, Spec)
	s := doc.Components.Schemas
	common := []string{"Code", "Name", "Summary"}
	for _, c := range common {
		if _, ok := reflect.TypeFor[kind.MapEntry]().FieldByName(c); !ok {
			t.Errorf("kind.MapEntry has no %s", c)
		}
	}
	// What the server adds to every entry, and what it works out from other resources.
	added := []string{"code", "name", "summary", "scope", "origin", "my_access"}
	for _, c := range []struct {
		schema string
		typ    reflect.Type
		extra  []string
	}{
		{"EnvMapEnv", reflect.TypeFor[kind.EnvEntry](), nil},
		{"EnvMapServer", reflect.TypeFor[kind.ServerEntry](), []string{"tier"}},
		{"EnvMapDatabase", reflect.TypeFor[kind.DatabaseEntry](), []string{"tier", "channels"}},
	} {
		extra := map[string]bool{}
		for _, e := range slices.Concat(added, c.extra) {
			extra[c.schema+"."+e] = true
		}
		moved := map[string]string{"EnvMapDatabase.Read": "accounts.read", "EnvMapDatabase.Write": "accounts.write"}
		for _, d := range diffGo(c.schema, c.typ, s[c.schema], extra, moved) {
			t.Error(d)
		}
	}
	if d := diffGo("EnvMapServer", reflect.TypeFor[struct{ Hostname string }](), s["EnvMapServer"], nil, nil); len(d) == 0 {
		t.Error("a Go field missing from the contract is not reported")
	}
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package kindtest

import (
	"reflect"
	"slices"
	"strings"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// checkMapEntry checks the environment map entry of a resource whose Spec is a kind.Mapper: it
// is the resource's own, exactly the part for its kind is set, the codes, tier and levels are
// well formed, it is the same every time, and it carries no secret reference as text.
func checkMapEntry(r reporter, res repoformat.Resource, m kind.Mapper) {
	e := m.MapEntry()
	if again := m.MapEntry(); !reflect.DeepEqual(e, again) {
		r.fail(checkDeterministic, "MapEntry gave different entries: %#v, then %#v", e, again)
	}
	if e.Kind != res.Ref.Kind || e.Code != res.Ref.Code {
		r.fail(checkMap, "the entry is for %s/%s, want the resource's own, %s", e.Kind, e.Code, res.Ref)
	}
	if e.Name != res.Meta.Name || e.Summary != res.Meta.Summary {
		r.fail(checkMap, "the entry's name and summary are %q and %q, want the meta's, %q and %q", e.Name, e.Summary, res.Meta.Name, res.Meta.Summary)
	}
	set := map[string]bool{resource.KindEnv: e.Env != nil, resource.KindServer: e.Server != nil, resource.KindDatabase: e.Database != nil}
	if _, known := set[e.Kind]; !known {
		r.fatal(checkMap, "the entry's kind is %q; an entry of the environment map is an %q, a %q or a %q", e.Kind, resource.KindEnv, resource.KindServer, resource.KindDatabase)
	}
	for k, ok := range set {
		if ok != (k == e.Kind) {
			r.fail(checkMap, "the entry is of kind %q, and its %s part is set: %v; exactly the part for its kind is", e.Kind, k, ok)
		}
	}
	code := func(what, c string, optional bool) {
		if (c != "" || !optional) && !resource.ValidCode(c) {
			r.fail(checkMap, "%s is %q, which is not a resource code", what, c)
		}
	}
	level := func(l kind.Level, allowed ...kind.Level) {
		if l != "" && !slices.Contains(allowed, l) {
			r.fail(checkMap, "the access level is %q; for a %s it is empty or one of %v", l, e.Kind, allowed)
		}
	}
	switch {
	case e.Env != nil:
		if !e.Env.Tier.Valid() {
			r.fail(checkMap, "the environment's tier is %q, want one of %v", e.Env.Tier, resource.Tiers())
		}
		for _, d := range e.Env.Depends {
			code("a dependency's environment", d.Env, true)
		}
	case e.Server != nil:
		code("the server's environment", e.Server.Env, false)
		code("the server's via", e.Server.Via, true)
		level(e.Server.Access.Level, kind.LevelNone, kind.LevelRead, kind.LevelExec)
	case e.Database != nil:
		code("the database's environment", e.Database.Env, false)
		code("the database's via", e.Database.Via, true)
		level(e.Database.Access.Level, kind.LevelNone, kind.LevelRead, kind.LevelWrite)
	}
	walkStrings(reflect.ValueOf(e), "entry", func(where, s string) {
		if strings.Contains(s, secretRef) {
			r.fail(checkSecrets, "the map entry's %s holds %q; an entry describes and never carries a secret, not even as a reference", where, s)
		}
	})
}

// walkStrings calls fn with every string in v, with a path that says where it is.
func walkStrings(v reflect.Value, where string, fn func(where, s string)) {
	switch v.Kind() {
	case reflect.String:
		fn(where, v.String())
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walkStrings(v.Elem(), where, fn)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			walkStrings(v.Field(i), where+"."+v.Type().Field(i).Name, fn)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			walkStrings(v.Index(i), where+"[]", fn)
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			walkStrings(iter.Key(), where+" key", fn)
			walkStrings(iter.Value(), where+"[]", fn)
		}
	}
}

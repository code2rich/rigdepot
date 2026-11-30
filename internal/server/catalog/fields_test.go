// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package catalog

import (
	"maps"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// layoutOnly is a kind of which refPaths needs only the layout.
type layoutOnly struct {
	kind.Kind
	layout kind.Layout
}

func (k layoutOnly) Layout() kind.Layout { return k.layout }

// Where a resource names a code, as FieldError.Field: the path in a single-file kind's document,
// the file and the path for a directory; never the resource's own identity, never empty.
func TestRefPaths(t *testing.T) {
	file := repoformat.Resource{
		Bundle: resource.Bundle{Ref: resource.Ref{Kind: "env", Code: "shop-test"}, Files: fstest.MapFS{
			"shop-test.yaml": {Data: []byte("meta:\n  name: shop-test\ntier: test\ndepends:\n  - { name: SMS, url: https://sms.example.com }\n  - { env: pay-test }\n")},
		}},
		Kind: layoutOnly{layout: kind.Layout{Dir: "envs", File: true, Ext: ".yaml"}},
	}
	if got, want := refPaths(file), map[string]string{"test": "tier", "SMS": "depends[0].name", "https://sms.example.com": "depends[0].url", "pay-test": "depends[1].env"}; !maps.Equal(got, want) {
		t.Errorf("a document: %v, want %v", got, want)
	}

	dir := repoformat.Resource{
		Bundle: resource.Bundle{Ref: resource.Ref{Kind: "agent", Code: "backend"}, Files: fstest.MapFS{
			"meta.yaml":  {Data: []byte("name: unit-testing\n")},
			"agent.yaml": {Data: []byte("id: backend\nbinds: [unit-testing, eng-handbook]\nmcp: [gitlab]\n")},
			"AGENT.md":   {Data: []byte("unit-testing\n")},
		}},
		Kind: layoutOnly{layout: kind.Layout{Dir: "agents"}},
	}
	if got, want := refPaths(dir), map[string]string{"unit-testing": "agent.yaml#binds[0]", "eng-handbook": "agent.yaml#binds[1]", "gitlab": "agent.yaml#mcp[0]"}; !maps.Equal(got, want) {
		t.Errorf("a directory: %v, want %v", got, want)
	}

	for _, c := range []struct {
		layout            kind.Layout
		file, inner, want string
	}{
		{kind.Layout{File: true, Ext: ".yaml"}, "", "", "x.yaml"},
		{kind.Layout{File: true, Ext: ".yaml"}, "", "meta.stages.1", "meta.stages.1"},
		{kind.Layout{}, "", "", "."},
		{kind.Layout{}, "SKILL.md", "", "SKILL.md"},
		{kind.Layout{}, "agent.yaml", "binds[0]", "agent.yaml#binds[0]"},
	} {
		if got := fieldAt(c.layout, "x", c.file, c.inner); got != c.want {
			t.Errorf("fieldAt(%v, %q, %q) = %q, want %q", c.layout, c.file, c.inner, got, c.want)
		}
	}
}

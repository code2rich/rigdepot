// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package frontmatter

import (
	"context"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/check/checktest"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { checktest.Main(m) }

func TestRule(t *testing.T) { checktest.Run(t, New(), "testdata") }

// The finding names the entry and the keys that reach no tool, and blocks nothing.
func TestFinding(t *testing.T) {
	files := fstest.MapFS{
		"agent.yaml": {Data: []byte("id: bug-fixer\n")},
		"AGENT.md":   {Data: []byte("---\nname: bug-fixer\ndescription: Fixes bugs.\ntools: Read, Grep\nmodel: sonnet\n---\n\n# Bug fixer\n")},
	}
	got, err := New().Check(context.Background(), check.Input{Ref: resource.Ref{Kind: resource.KindAgent, Code: "bug-fixer"}, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	want := []check.Finding{{Rule: id, Severity: check.Advisory, File: "AGENT.md", Line: 1, Message: "check.frontmatter.agent_entry",
		Params: map[string]any{"file": "AGENT.md", "keys": "name, description, tools, model"}}}
	if len(got) != 1 || got[0].File != want[0].File || got[0].Severity != check.Advisory || got[0].Message != want[0].Message ||
		got[0].Params["keys"] != want[0].Params["keys"] || got[0].Line != 1 {
		t.Errorf("findings %+v, want %+v", got, want)
	}
}

// The same test the agent kind uses to leave the block out.
func TestFrontMatterKeys(t *testing.T) {
	for _, c := range []struct {
		in   string
		keys []string
		ok   bool
	}{
		{"---\nname: x\ntools: Read\n---\n\n# Role\n", []string{"name", "tools"}, true},
		{"\uFEFF---\r\nmodel: sonnet\r\n---\r\n# Role\r\n", []string{"model"}, true},
		{"---\nname: x\n---", []string{"name"}, true},
		{"---\n---\n# Role\n", nil, false},                   // empty: nothing is lost
		{"# Role\n---\nname: x\n---\n", nil, false},          // not at the top
		{"---\nname: x\n# Role\n", nil, false},               // never closed
		{"---\nJust a paragraph.\n---\nmore\n", nil, false},  // a scalar
		{"---\n- a list\n---\n# Role\n", nil, false},         // a list
		{"---\n# only a comment\n---\n# Role\n", nil, false}, // nothing in it
		{"---\nkey: [unclosed\n---\n# Role\n", nil, false},   // not YAML
	} {
		keys, ok := frontMatterKeys(c.in)
		if ok != c.ok || !slices.Equal(keys, c.keys) {
			t.Errorf("frontMatterKeys(%q) = %v, %v; want %v, %v", c.in, keys, ok, c.keys, c.ok)
		}
	}
}

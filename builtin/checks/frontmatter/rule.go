// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package frontmatter

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/resource"
)

const id = "frontmatter"

// The agent's files, as the agent kind reads them.
const (
	agentFile    = "agent.yaml"
	defaultEntry = "AGENT.md"
)

type rule struct{}

// New returns the rule.
func New() check.Rule { return rule{} }

func (rule) ID() string               { return id }
func (rule) Severity() check.Severity { return check.Advisory }

func (rule) Applies(kind string) bool { return kind == resource.KindAgent }

func (rule) Check(_ context.Context, in check.Input) ([]check.Finding, error) {
	data, err := fs.ReadFile(in.Files, agentFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // the agent cannot be read at all; reading the repository says so
	}
	if err != nil {
		return nil, err
	}
	var a struct {
		Entry string `yaml:"entry"`
	}
	if yaml.Unmarshal(data, &a) != nil {
		return nil, nil // reading the repository reports it
	}
	entry := a.Entry
	if entry == "" {
		entry = defaultEntry
	}
	if !fs.ValidPath(entry) || path.Clean(entry) != entry {
		return nil, nil // reading the repository reports it
	}
	text, err := fs.ReadFile(in.Files, entry)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	keys, ok := frontMatterKeys(string(text))
	if !ok {
		return nil, nil
	}
	return []check.Finding{{
		Rule:     id,
		Severity: check.Advisory,
		File:     entry,
		Line:     1,
		Message:  "check." + id + ".agent_entry",
		Params:   map[string]any{"file": entry, "keys": strings.Join(keys, ", ")},
	}}, nil
}

// frontMatterKeys returns the keys of the YAML front matter text starts with, in their order,
// and whether there is one with keys: a first line "---", a closing line "---", and a YAML
// mapping between them. It is the agent kind's test for what it leaves out.
func frontMatterKeys(text string) ([]string, bool) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\uFEFF"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, false
	}
	if strings.HasPrefix(rest, "---\n") {
		return nil, false // an empty block: it is left out, and nothing in it is lost
	}
	front, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		if front, ok = strings.CutSuffix(rest, "\n---"); !ok {
			return nil, false
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return nil, false
	}
	if len(doc.Content) == 0 {
		return nil, false
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, false
	}
	keys := []string{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		keys = append(keys, root.Content[i].Value)
	}
	return keys, true
}

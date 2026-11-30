// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envpeers

import (
	"errors"
	"io/fs"
	"strconv"

	"go.yaml.in/yaml/v4"
)

// File is the checked resource's own file: envs/<code>.yaml, servers/<code>.yaml,
// databases/<code>.yaml or mcp/<code>.yaml, which a rule sees as <code>.yaml.
type File struct {
	// Name is the file's path in Input.Files, for findings.
	Name string
	// Root is the file's top-level mapping.
	Root Node
}

// Read reads the file of the resource with the code. It returns nil and no error when there is
// no such file or it is not a YAML mapping: that is the structure rule's to report. The error is
// for a file that is there but cannot be read.
func Read(files fs.FS, code string) (*File, error) {
	name := code + ".yaml"
	data, err := fs.ReadFile(files, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil
	}
	return &File{Name: name, Root: node(root)}, nil
}

// Node is one value of the file. The zero Node is a value that is not there: its methods return
// empty results. An alias stands for the value it names.
type Node struct{ n *yaml.Node }

func node(n *yaml.Node) Node {
	for i := 0; n != nil && n.Kind == yaml.AliasNode && i < 8; i++ {
		n = n.Alias
	}
	return Node{n}
}

// Exists reports whether the value is there.
func (n Node) Exists() bool { return n.n != nil }

// Line is the line of the value, counted from 1; 0 when it is not there.
func (n Node) Line() int {
	if n.n == nil {
		return 0
	}
	return n.n.Line
}

// Get returns the value of a key of a mapping, following the keys in turn.
func (n Node) Get(keys ...string) Node {
	cur := n.n
	for _, k := range keys {
		if cur == nil || cur.Kind != yaml.MappingNode {
			return Node{}
		}
		var next *yaml.Node
		for i := 0; i+1 < len(cur.Content); i += 2 {
			if cur.Content[i].Value == k {
				next = cur.Content[i+1]
			}
		}
		cur = node(next).n
	}
	return Node{cur}
}

// String returns a scalar's text; "" for anything else.
func (n Node) String() string {
	if n.n == nil || n.n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.n.Value
}

// Bool returns a boolean scalar's value; ok is false for anything else.
func (n Node) Bool() (value, ok bool) {
	if n.n == nil || n.n.Kind != yaml.ScalarNode || n.n.ShortTag() != "!!bool" {
		return false, false
	}
	v, err := strconv.ParseBool(n.n.Value)
	return v, err == nil
}

// Items returns the values of a sequence; nothing for anything else.
func (n Node) Items() []Node {
	if n.n == nil || n.n.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]Node, len(n.n.Content))
	for i, c := range n.n.Content {
		out[i] = node(c)
	}
	return out
}

// Pair is one key of a mapping and its value.
type Pair struct {
	Key   string
	Value Node
}

// Pairs returns the keys of a mapping and their values, in the file's order; nothing for
// anything else.
func (n Node) Pairs() []Pair {
	if n.n == nil || n.n.Kind != yaml.MappingNode {
		return nil
	}
	out := make([]Pair, 0, len(n.n.Content)/2)
	for i := 0; i+1 < len(n.n.Content); i += 2 {
		out = append(out, Pair{Key: n.n.Content[i].Value, Value: node(n.n.Content[i+1])})
	}
	return out
}

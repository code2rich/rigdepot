// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package catalog

import (
	"io/fs"
	"path"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// Where a problem with a resource that came alone (a document registered on the web, an
// upload) is, as FieldError.Field. The contract asks for a field on every error, so it is
// never empty:
//
//   - in the document of a single-file kind (mcp/<code>.yaml, envs/<code>.yaml): the path in
//     it, as a JSON path ("env", "via", "depends[0].env"), or the file's name ("jira.yaml")
//     when the problem is with the document as a whole;
//   - in a directory (a skill, an agent): the file relative to the directory, with the path in
//     it after a "#" ("agent.yaml#binds[1]"), or "." for the directory as a whole.

// fieldAt is where in the resource of this layout and code a problem is: file is relative to
// the resource ("" for its document, or the directory as a whole), inner the path in the file.
func fieldAt(layout kind.Layout, code, file, inner string) string {
	if layout.File {
		if inner != "" {
			return inner
		}
		return code + layout.Ext
	}
	if file == "" {
		file = "."
	}
	if inner != "" {
		return file + "#" + inner
	}
	return file
}

// refPaths finds where the resource's own YAML files name each code: the first place, as a
// FieldError.Field, by code. The resource's identity (the top-level meta, id, name and code)
// is not looked at, so a resource referring to itself is found where it refers.
func refPaths(res repoformat.Resource) map[string]string {
	out := map[string]string{}
	if res.Kind == nil || res.Files == nil {
		return out
	}
	layout := res.Kind.Layout()
	read := func(name, file string) {
		data, err := fs.ReadFile(res.Files, name)
		if err != nil {
			return
		}
		var doc yaml.Node
		if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
			return
		}
		walkScalars(doc.Content[0], "", true, func(at, value string) {
			if _, seen := out[value]; !seen {
				out[value] = fieldAt(layout, res.Ref.Code, file, at)
			}
		})
	}
	if layout.File {
		read(res.Ref.Code+layout.Ext, "")
		return out
	}
	_ = fs.WalkDir(res.Files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == "meta.yaml" {
			return nil
		}
		if ext := path.Ext(p); ext == ".yaml" || ext == ".yml" {
			read(p, p)
		}
		return nil
	})
	return out
}

// identity are the top-level keys that say what a resource is, never what it refers to.
var identity = map[string]bool{"meta": true, "id": true, "name": true, "code": true}

// walkScalars calls found with the JSON path and value of every string scalar under n.
func walkScalars(n *yaml.Node, at string, top bool, found func(at, value string)) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i].Value
			if top && identity[key] {
				continue
			}
			next := key
			if at != "" {
				next = at + "." + key
			}
			walkScalars(n.Content[i+1], next, false, found)
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			walkScalars(c, at+"["+strconv.Itoa(i)+"]", false, found)
		}
	case yaml.ScalarNode:
		if at != "" && strings.TrimSpace(n.Value) != "" {
			found(at, n.Value)
		}
	case yaml.AliasNode:
		if n.Alias != nil {
			walkScalars(n.Alias, at, top, found)
		}
	}
}

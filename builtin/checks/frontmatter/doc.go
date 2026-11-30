// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package frontmatter is the check rule for Markdown that brings YAML front matter of its own
// where the delivered file's front matter is written from meta.yaml. Advisory.
//
// An agent's entry (AGENT.md, or what agent.yaml names) becomes the body of a sub-agent or a
// skill, and both start with front matter written from meta.yaml. An entry copied from a tool's
// own agent file starts with that tool's front matter (name, description, tools, model …). The
// agent kind leaves it out, so that the delivered file has one block, not two; this rule tells
// the author that its keys reach no tool. Name and description belong in meta.yaml (name,
// summary, when). Keys for one tool are not carried over: another tool would misread them.
//
// A first line "---" without a closing one, or a block that is not a YAML mapping, is not front
// matter, and the entry is delivered as it is written.
//
// Message keys, all under check.frontmatter.:
//
//	agent_entry  the agent's entry starts with front matter    {file, keys}
package frontmatter

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package mcprun

import (
	"fmt"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
)

// Hidden is why the single entry and rgd mcp call do not give the AI a tool of a server bound to
// an environment. The empty Hidden means the tool is given.
//
// Version 0.2 filters by the tier alone; there is no access to grant yet (docs: 14-environments,
// "数据库和服务器的工具：经单一入口"):
//
//   - a server not bound to an environment, or bound to a dev one: every tool, as before;
//   - bound to a test environment: only the tools the repository lists with a statement and
//     without writes. A tool that writes is hidden, and so is one the repository does not mark
//     either way, or does not list at all: not knowing what it does, take it that it writes;
//   - bound to a staging or production environment, or to one whose tier is not known: none.
type Hidden string

const (
	// HiddenTier: the server's environment is staging or production (or of a tier not known),
	// where no tool is given until access can be granted.
	HiddenTier Hidden = "tier"
	// HiddenWrites: the repository marks the tool with writes: true, and the environment is a
	// test one.
	HiddenWrites Hidden = "writes"
	// HiddenUnmarked: the repository marks the tool neither with a statement nor with writes, or
	// does not list it, and the environment is a test one.
	HiddenUnmarked Hidden = "unmarked"
)

// Hidden returns why the AI is not given the tool named tool (the server's own name for it), or
// the empty Hidden when it is.
func (s Server) Hidden(tool string) Hidden {
	t := s.GuardTier()
	switch {
	case t.AtLeast(resource.TierStaging):
		return HiddenTier
	case !t.AtLeast(resource.TierTest):
		return ""
	}
	why := HiddenUnmarked
	for _, d := range s.Tools {
		switch {
		case d.Name != tool:
		case d.Writes:
			return HiddenWrites
		case d.Statement == "":
			return HiddenUnmarked
		default:
			why = ""
		}
	}
	return why
}

// HidesAll reports whether the AI is given none of the server's tools: its environment is
// staging or production, or it is a test one and the repository lists no tool that is given.
// Such a server is not started at all.
func (s Server) HidesAll() bool {
	if !s.GuardTier().AtLeast(resource.TierTest) {
		return false // not bound, or a dev environment: the server's own tools, whatever they are
	}
	for _, t := range s.Tools {
		if s.Hidden(t.Name) == "" {
			return false
		}
	}
	return true
}

// HiddenError is a tool, or every tool of a server, the AI is not given.
type HiddenError struct {
	Server Server
	// Tool is the server's own name of the tool; empty when the server's tools were asked for.
	Tool   string
	Reason Hidden
}

func (e *HiddenError) Error() string {
	s := e.Server
	where := fmt.Sprintf("the MCP server %s is bound to the environment %s (tier %s)", s.Code, s.Environment, s.GuardTier())
	switch {
	case e.Reason == HiddenTier:
		return where + ": none of its tools is given to the AI until access to the environment can be granted"
	case e.Tool == "":
		return fmt.Sprintf("%s: the repository marks none of its tools as one that takes a statement (statement:) and does not write, "+
			"and only such tools are given to the AI in a %s environment", where, s.GuardTier())
	case e.Reason == HiddenWrites:
		return fmt.Sprintf("%s: its tool %q writes, and a tool that writes is not given to the AI in a %s environment", where, e.Tool, s.GuardTier())
	}
	return fmt.Sprintf("%s: its tool %q is not marked in the repository as one that takes a statement (statement:) or as one that writes (writes:), "+
		"and a tool not marked is not given to the AI in a %s environment", where, e.Tool, s.GuardTier())
}

// GuardedError is a server rgd mcp run does not start: it is bound to an environment of test or
// above, or of a tier not known, and Run, which passes every message through, cannot hide the
// tools the AI is not given there.
type GuardedError struct{ Server Server }

func (e *GuardedError) Error() string {
	s := e.Server
	return fmt.Sprintf("the MCP server %s is bound to the environment %s (tier %s), and %s mcp run, which starts a server with all its tools, "+
		"does not start it: the tools the AI is given in a %s environment are reached through the single entry (%s mcp serve) or %s mcp call; "+
		"run %q in a terminal to have the AI tools reach it that way",
		s.Code, s.Environment, s.GuardTier(), brand.CLI, s.GuardTier(), brand.CLI, brand.CLI, brand.CLI+" sync")
}

// hiddenError returns the *HiddenError for tool of s, or nil when the tool is given.
func (s Server) hiddenError(tool string) error {
	if why := s.Hidden(tool); why != "" {
		return &HiddenError{Server: s, Tool: tool, Reason: why}
	}
	return nil
}

// allHidden returns the *HiddenError for a server whose tools are all hidden (HidesAll), or nil.
func (s Server) allHidden() error {
	if !s.HidesAll() {
		return nil
	}
	why := HiddenUnmarked
	if s.GuardTier().AtLeast(resource.TierStaging) {
		why = HiddenTier
	}
	return &HiddenError{Server: s, Reason: why}
}

// offeredTools returns tools, as a server listed them, without the ones the AI is not given.
func (s Server) offeredTools(tools []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		if name, _ := t["name"].(string); s.Hidden(name) == "" {
			out = append(out, t)
		}
	}
	return out
}

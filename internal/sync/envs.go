// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package sync

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/envmap"
	"github.com/code2rich/rigdepot/internal/i18n/msg"
	"github.com/code2rich/rigdepot/internal/mcprun"
)

// This file is what a sync makes of the environments, servers and databases a person gets:
//
//   - The environment map: the map entries (kind.Mapper) of every one of them, rendered by
//     internal/envmap into one skill, <prefix>environments, written into every tool that takes
//     skills and recorded under the virtual resource env/<entry> (envmap.Resource). It belongs to
//     no resource of the repository, so it has no version, and it is rewritten only when what it
//     says changes. Without any entry there is no map, and one written before is undone.
//   - The MCP servers bound to an environment of test or above (guarded): the AI gets their tools
//     only through the single entry or rgd mcp call, which filter them by the tier
//     (mcprun.Server.Hidden). Such a server is never connected to a tool natively, nor through
//     rgd mcp run, which filters nothing and refuses it; where it would be (mcp.mode native-env
//     or direct, or a tool that cannot start the single entry), it is delivered as the skill of
//     on-demand delivery instead, listing only the tools the AI is given. A server whose tools
//     are all hidden is not delivered at all. Plan.Hidden lists what is hidden and why.

// EnvMap is the environment map of a plan.
type EnvMap struct {
	// Tiers counts the environments of the map by tier, in the order dev, test, staging, prod,
	// then the environments whose tier is not known (Tier empty); tiers without any are left out.
	Tiers []TierCount
	// Err says why the map is not written this time: it could not be rendered, or an
	// environment, server or database could not be read, so what the map should say is not
	// known. What was written for it before stays as it is.
	Err error
}

// Envs is the number of environments in the map.
func (m *EnvMap) Envs() int {
	n := 0
	for _, t := range m.Tiers {
		n += t.Count
	}
	return n
}

// TierCount is how many environments of the map have one tier.
type TierCount struct {
	Tier  resource.Tier
	Count int
}

// HiddenTool is a tool of an MCP server bound to an environment that the AI is not given, or,
// with Tool empty, all of a server's tools.
type HiddenTool struct {
	Resource    resource.Ref
	Environment string
	// Tier is the tier the server is guarded by (mcprun.Server.GuardTier): production when the
	// environment's tier is not known.
	Tier resource.Tier
	// Tool is the server's own name of the tool; empty when none of its tools is given.
	Tool   string
	Reason mcprun.Hidden
}

// NoteEnvOnDemand is the message key of the explanation for an MCP server that is delivered as
// the skill of on-demand delivery because it is bound to an environment of test or above.
const NoteEnvOnDemand = msg.SyncEnvOnDemand

// envs is what a plan works out once from the desired state, for every tool.
type envs struct {
	// dir is the rendered map; nil without one.
	dir *adapter.SkillDir
	// info is the map as the plan shows it; nil when there are no entries.
	info *EnvMap
	// guarded are the MCP servers bound to an environment of test or above, by code, as the
	// command line guards them.
	guarded map[string]mcprun.Server
	// hidden is what the AI is not given of the guarded servers.
	hidden []HiddenTool
	// mapped is the kind of every environment, server and database of the source, by code,
	// delivered or not: what reaches the tools only in the map (kind.RenderOptions.Mapped).
	mapped map[string]string
}

// environments renders the environment map of st and finds the guarded MCP servers.
func (e *Engine) environments(st *desired.State, opt Options) envs {
	out := envs{guarded: map[string]mcprun.Server{}, mapped: mappedKinds(st)}
	for _, r := range st.Resources {
		c, ok := r.Spec.(kind.Connector)
		if !ok {
			continue
		}
		if srv, guarded := guardOf(r.Ref.Code, c.Connection(), st); guarded {
			out.guarded[r.Ref.Code] = srv
			out.hidden = append(out.hidden, hiddenOf(r.Ref, srv)...)
		}
	}
	entries, err := MapEntries(st)
	if err != nil {
		out.info = &EnvMap{Err: err}
		return out
	}
	if len(entries) == 0 {
		return out
	}
	out.info = &EnvMap{}
	dir, err := envmap.Render(entries, cmp.Or(st.Locale, opt.Locale), e.renderOptions())
	if err == nil {
		out.info.Tiers, err = countTiers(entries)
	}
	switch {
	case errors.Is(err, envmap.ErrEmpty):
		out.info = nil
	case err != nil:
		out.info.Err = err
	default:
		out.dir = &dir
	}
	return out
}

// MapEntries returns the entries of the environment map of st, as a sync renders it: every
// delivered environment, server and database, a server's and a database's tier from st.Tier,
// and a database's channels, the delivered MCP servers bound to it (database:) that give the AI
// at least one tool, with the secrets they need that st.Unset says are not set. rgd env lists
// the same entries, so it never says more or other than the map.
//
// The error is not nil when an environment, a server or a database of st could not be read:
// what the map should say is not known then. The entries of what could be read come with it.
func MapEntries(st *desired.State) ([]envmap.Entry, error) {
	channels := map[string][]string{} // database → the codes of the servers that reach it
	needs := map[string][]string{}    // database → the secrets those servers need
	for _, r := range st.Resources {
		c, ok := r.Spec.(kind.Connector)
		if !ok {
			continue
		}
		conn := c.Connection()
		srv, guarded := guardOf(r.Ref.Code, conn, st)
		if conn.Database == "" || (guarded && srv.HidesAll()) {
			continue // not a channel the AI can use
		}
		channels[conn.Database] = append(channels[conn.Database], r.Ref.Code)
		for _, m := range []map[string]adapter.Value{conn.Env, conn.Headers} {
			for _, v := range m {
				if v.Secret != "" {
					needs[conn.Database] = append(needs[conn.Database], v.Secret)
				}
			}
		}
	}

	var entries []envmap.Entry
	for _, r := range st.Resources {
		m, ok := r.Spec.(kind.Mapper)
		if !ok {
			continue
		}
		en := envmap.Entry{MapEntry: m.MapEntry()}
		switch {
		case en.Server != nil:
			en.Tier = st.Tier(en.Server.Env)
		case en.Database != nil:
			en.Tier = st.Tier(en.Database.Env)
			en.Channels = channels[en.Code]
			for _, s := range needs[en.Code] {
				if slices.Contains(st.Unset, s) && !slices.Contains(en.MissingSecrets, s) {
					en.MissingSecrets = append(en.MissingSecrets, s)
				}
			}
		}
		entries = append(entries, en)
	}
	for _, f := range st.Failed {
		if f.Ref.Kind == resource.KindEnv || f.Ref.Kind == resource.KindServer || f.Ref.Kind == resource.KindDatabase {
			return entries, fmt.Errorf("%s could not be read", f.Ref)
		}
	}
	return entries, nil
}

// guardOf returns the server as the single entry guards it, and whether it is guarded at all:
// bound to an environment of test or above, or to one whose tier is not known.
func guardOf(code string, conn kind.Connection, st *desired.State) (mcprun.Server, bool) {
	if conn.Environment == "" {
		return mcprun.Server{}, false
	}
	s := mcprun.Server{Code: code, Environment: conn.Environment, Tier: cmp.Or(conn.Tier, st.Tier(conn.Environment))}
	for _, t := range conn.Tools {
		s.Tools = append(s.Tools, mcprun.Tool{Name: t.Name, Summary: t.Summary, Writes: t.Writes, Statement: t.Statement})
	}
	return s, s.GuardTier().AtLeast(resource.TierTest)
}

// hiddenOf lists what the AI is not given of a guarded server: all of it in staging and
// production, otherwise each tool the repository lists that is hidden, or the whole server when
// it lists none.
func hiddenOf(ref resource.Ref, s mcprun.Server) []HiddenTool {
	h := HiddenTool{Resource: ref, Environment: s.Environment, Tier: s.GuardTier()}
	if h.Tier.AtLeast(resource.TierStaging) {
		h.Reason = mcprun.HiddenTier
		return []HiddenTool{h}
	}
	if len(s.Tools) == 0 {
		h.Reason = mcprun.HiddenUnmarked
		return []HiddenTool{h}
	}
	var out []HiddenTool
	for _, t := range s.Tools {
		if why := s.Hidden(t.Name); why != "" {
			h.Tool, h.Reason = t.Name, why
			out = append(out, h)
		}
	}
	return out
}

// countTiers counts the environments of the map by tier: an environment's own entry, or the
// environment its servers and databases name, with the tier envmap.Resolve gave it.
func countTiers(entries []envmap.Entry) ([]TierCount, error) {
	resolved, err := envmap.Resolve(entries)
	if err != nil {
		return nil, err
	}
	tierOf := map[string]resource.Tier{}
	for _, r := range resolved {
		env := r.Entry.Code
		switch {
		case r.Entry.Server != nil:
			env = r.Entry.Server.Env
		case r.Entry.Database != nil:
			env = r.Entry.Database.Env
		}
		if _, seen := tierOf[env]; !seen || r.Entry.Env != nil {
			tierOf[env] = r.Tier
		}
	}
	var out []TierCount
	for _, t := range append(resource.Tiers(), "") {
		n := 0
		for _, got := range tierOf {
			if got == t || (t == "" && !got.Valid()) {
				n++
			}
		}
		if n > 0 {
			out = append(out, TierCount{Tier: t, Count: n})
		}
	}
	return out, nil
}

// mappedKinds returns the kind of every environment, server and database st knows of, by code:
// delivered, not delivered, or not readable, and every environment with a tier (State.Tiers).
// Codes are unique across kinds, so a code found here is no other resource.
func mappedKinds(st *desired.State) map[string]string {
	out := map[string]string{}
	for code := range st.Tiers {
		out[code] = resource.KindEnv
	}
	add := func(ref resource.Ref) {
		switch ref.Kind {
		case resource.KindEnv, resource.KindServer, resource.KindDatabase:
			out[ref.Code] = ref.Kind
		}
	}
	for _, r := range st.Resources {
		add(r.Ref)
	}
	for _, x := range st.Excluded {
		add(x.Ref)
	}
	for _, f := range st.Failed {
		add(f.Ref)
	}
	return out
}

// renderOptions adds to opt what a kind needs to know of the environment map for a tool with
// caps: which codes are environments, servers and databases, which reach the tools only in the
// map, and the name of the map's skill when the tool gets the map.
func (ev envs) renderOptions(opt kind.RenderOptions, caps adapter.Capabilities) kind.RenderOptions {
	if len(ev.mapped) > 0 {
		opt.Mapped = func(code string) string { return ev.mapped[code] }
	}
	if ev.dir != nil && (kind.Needs{Skills: true}).SatisfiedBy(caps) {
		opt.Map = ev.dir.DirName
	}
	return opt
}

// addMap puts the environment map into what a tool gets: the skill when the tool takes skills,
// otherwise a skip. A map that is not known (EnvMap.Err) is a skip, and what was written for it
// before stays as it is.
func (ev envs) addMap(r *rendered, caps adapter.Capabilities) {
	switch {
	case ev.info == nil:
	case ev.info.Err != nil:
		r.skips = append(r.skips, adapter.Skip{Resource: envmap.Resource, Reason: adapter.Unsupported,
			Detail: "the environment map is not written this time: " + ev.info.Err.Error()})
	case kind.Needs{Skills: true}.SatisfiedBy(caps):
		r.artifacts = append(r.artifacts, *ev.dir)
	default:
		r.skips = append(r.skips, adapter.Skip{Resource: envmap.Resource, Reason: adapter.Unsupported,
			Detail: "the environment map is a skill, and the tool takes none"})
	}
}

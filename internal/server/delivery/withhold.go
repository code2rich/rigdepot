// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package delivery

import (
	"context"
	"slices"

	"github.com/code2rich/rigdepot/ext/resource"
)

// Withheld is an MCP server WithholdGuarded left out of a desired state: its code, the
// environment it is bound to and that environment's tier (empty when the environment is not
// published).
type Withheld struct {
	Code string
	Env  string
	Tier resource.Tier
}

// WithholdGuarded returns st without the MCP servers bound to an environment of tier test or
// above, or to an environment that is not published (whose tier is unknown and therefore counts
// as production), and without what only they brought along (their environment and database,
// delivered as dependencies). The secrets are those of what is left. withheld lists the servers
// left out, sorted by code.
//
// It is for a command line that does not know environments (before 0.2.0): it would install such
// a server like any other, with every tool, where a command line that knows them gives the AI
// none of a staging or production server's tools and only the read tools of a test server. An
// MCP server bound to a development environment, or to none, is delivered as before.
func (s *Service) WithholdGuarded(ctx context.Context, st State) (State, []Withheld, error) {
	bound := false
	for _, it := range st.Items {
		if it.Resource.Kind == resource.KindMCP && it.Resource.Meta.Env != "" {
			bound = true
			break
		}
	}
	if !bound {
		return st, nil, nil
	}
	tiers, err := s.catalog.EnvTiers(ctx)
	if err != nil {
		return st, nil, err
	}
	gone := map[string]bool{}
	var withheld []Withheld
	for _, it := range st.Items {
		r := it.Resource
		if r.Kind != resource.KindMCP || r.Meta.Env == "" {
			continue
		}
		tier := tiers[r.Meta.Env]
		if tier == resource.TierDev {
			continue
		}
		gone[r.Code] = true
		withheld = append(withheld, Withheld{Code: r.Code, Env: r.Meta.Env, Tier: tier})
	}
	if len(withheld) == 0 {
		return st, nil, nil
	}
	// What came along only for what is gone goes too, and so on: a dependency is delivered for
	// the resources that need it (RequiredBy), and one that no delivered resource needs any more
	// would not have been chosen.
	items := slices.Clone(st.Items)
	for changed := true; changed; {
		changed = false
		kept := items[:0]
		for _, it := range items {
			if gone[it.Resource.Code] {
				changed = true
				continue
			}
			if it.Reason == ReasonDependency {
				it.RequiredBy = slices.DeleteFunc(slices.Clone(it.RequiredBy), func(code string) bool { return gone[code] })
				if len(it.RequiredBy) == 0 {
					gone[it.Resource.Code] = true
					changed = true
					continue
				}
			}
			kept = append(kept, it)
		}
		items = kept
	}
	out := State{UserID: st.UserID, Items: items, Secrets: []string{}}
	for _, it := range items {
		for _, name := range it.Resource.Meta.Secrets {
			if !slices.Contains(out.Secrets, name) {
				out.Secrets = append(out.Secrets, name)
			}
		}
	}
	slices.Sort(out.Secrets)
	return out, withheld, nil
}

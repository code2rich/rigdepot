// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package delivery

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/envmap"
	"github.com/code2rich/rigdepot/internal/server/access"
	"github.com/code2rich/rigdepot/internal/server/catalog"
)

// EnvEntry is one environment, server or database of a person's environment map, with what the
// person can do with it.
type EnvEntry struct {
	// Resource is the published resource, with its metadata in force.
	Resource catalog.Resource
	// Resolved is its map entry (named and summarised as the resource is), its tier and the
	// person's access, worked out by envmap.Resolve.
	envmap.Resolved
	// Channels are, for a database, the MCP servers the person sees that are its channel
	// (database: is this one), by code; none when the entry must not say how one connects
	// (envmap.Connects).
	Channels []catalog.Resource
}

// EnvMap returns the environment map of the actor: the environments, servers and databases
// they see (the organisation's, their products', their own; the same visibility as the
// catalog), ordered by tier (dev, test, staging, prod) and code, each with what they can do
// with it. configured says which secrets the person has set, by name; a database whose channel
// needs one they have not set is "needs_secret".
//
// The tier of a server or a database is its environment's, which the server knows even when
// the person does not see that environment; one whose environment is not published counts as
// production. Nothing in the map comes from the resources' files beyond their map entries, so
// it holds no password, key or ${secret:NAME} reference; an entry the AI must not connect to
// (staging and production in this version) says nothing of how one would (envmap.Redact), the
// same as the environment map skill.
func (s *Service) EnvMap(ctx context.Context, a access.Actor, configured map[string]bool) ([]EnvEntry, error) {
	if a.UserID == "" {
		return nil, ErrDenied
	}
	rs, err := s.catalog.Catalog(ctx, a, catalog.CatalogFilter{})
	if err != nil {
		return nil, err
	}
	tiers, err := s.catalog.EnvTiers(ctx)
	if err != nil {
		return nil, err
	}
	channels := map[string][]catalog.Resource{}
	for _, r := range rs {
		if r.Kind == resource.KindMCP && r.Meta.Database != "" {
			channels[r.Meta.Database] = append(channels[r.Meta.Database], r)
		}
	}
	byCode := map[string]catalog.Resource{}
	var entries []envmap.Entry
	for _, r := range rs {
		m := r.Meta.Map
		if m == nil || m.Kind != r.Kind {
			continue
		}
		e := envmap.Entry{MapEntry: *m}
		e.Code, e.Name, e.Summary = r.Code, r.Name, r.Summary
		switch {
		case m.Server != nil:
			e.Tier = tiers[m.Server.Env]
		case m.Database != nil:
			e.Tier = tiers[m.Database.Env]
			for _, ch := range channels[r.Code] {
				e.Channels = append(e.Channels, ch.Code)
				for _, name := range ch.Meta.Secrets {
					if !configured[name] {
						e.MissingSecrets = append(e.MissingSecrets, name)
					}
				}
			}
		}
		byCode[r.Code] = r
		entries = append(entries, e)
	}
	resolved, err := envmap.Resolve(entries)
	if errors.Is(err, envmap.ErrEmpty) {
		return []EnvEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]EnvEntry, len(resolved))
	for i, r := range resolved {
		// The channels the entry still names: none where the map must not say how one connects
		// (envmap.Redact).
		var ch []catalog.Resource
		for _, c := range channels[r.Entry.Code] {
			if slices.Contains(r.Entry.Channels, c.Code) {
				ch = append(ch, c)
			}
		}
		slices.SortFunc(ch, func(x, y catalog.Resource) int { return cmp.Compare(x.Code, y.Code) })
		out[i] = EnvEntry{Resource: byCode[r.Entry.Code], Resolved: r, Channels: ch}
	}
	return out, nil
}

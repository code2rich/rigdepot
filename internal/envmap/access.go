// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envmap

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

// State says what a person can do with an entry of the map. The values are those of
// EnvMyAccess.state in the API, so the map, the console and rgd env say the same thing.
type State string

const (
	// StateAllowed: the AI may use it through the product's tools, up to Access.Level.
	StateAllowed State = "allowed"
	// StateNeedsSecret: the same as StateAllowed once the person sets Access.MissingSecrets.
	StateNeedsSecret State = "needs_secret"
	// StateNoChannel: nothing connects the AI to it; it is only described.
	StateNoChannel State = "no_channel"
	// StateNotGranted: the person has no grant. Every staging entry, until there are grants.
	StateNotGranted State = "not_granted"
	// StateForbidden: the AI must never connect. Every production entry, and every entry whose
	// level is none.
	StateForbidden State = "forbidden"
)

// rank orders the states from the least to the most the AI may do.
func (s State) rank() int {
	switch s {
	case StateNotGranted:
		return 1
	case StateNoChannel:
		return 2
	case StateNeedsSecret:
		return 3
	case StateAllowed:
		return 4
	}
	return 0 // forbidden, and anything unknown
}

// Access is what a person can do with an entry of the map.
type Access struct {
	State State
	// Level is what the AI may do, with StateAllowed and StateNeedsSecret: kind.LevelRead,
	// kind.LevelWrite (databases) or kind.LevelExec (servers).
	Level kind.Level
	// MissingSecrets are the secrets to set first, with StateNeedsSecret; sorted.
	MissingSecrets []string
}

// Entry is one entry of the map with what decides what the person can do with it.
type Entry struct {
	kind.MapEntry
	// Tier is, for a server or a database, the tier of its environment as the caller knows it.
	// The environment's own entry wins when it is in the map. Otherwise the servers and
	// databases of that environment all get the most guarded tier any of them was given, and
	// one given none counts as production. Not used for an environment, whose entry has its
	// tier.
	Tier resource.Tier
	// Channels are, for a database, the codes of the MCP servers the person gets that are its
	// channel (their database: is this one).
	Channels []string
	// MissingSecrets are the secrets the channels need that the person has not set.
	MissingSecrets []string
	// Access is what the person can do with it when someone else has decided that, such as the
	// server's answer to GET /me/envmap. When its State is empty the access follows from the
	// tier and the level alone (the rule of this version, which has no grants): see Resolve.
	Access Access
}

// Resolved is an entry with its tier and what the person can do with it.
type Resolved struct {
	Entry Entry
	// Tier is the entry's tier: an environment's own, or the one of a server's or database's
	// environment. Empty when nothing says; such an entry is treated as production.
	Tier   resource.Tier
	Access Access
}

// ErrEmpty is returned for a map without entries. There is nothing to write then, and the
// caller writes no map at all.
var ErrEmpty = errors.New("envmap: the map has no entries")

// Resolve works out the tier of every entry and what the person can do with it, and returns
// the entries ordered by tier (dev, test, staging, prod, then anything unknown) and code. An
// entry that comes with its Access keeps it. Without one, in this version (no grants yet):
//
//   - production, or an unknown tier: StateForbidden;
//   - staging: StateNotGranted;
//   - dev and test: StateForbidden when the level is none; a server StateNoChannel (no channel
//     reaches servers yet); a database without a channel StateNoChannel, with one
//     StateNeedsSecret when secrets are missing, otherwise StateAllowed. The level is always
//     read: until the gate exists, nothing more is promised.
//
// An environment gets the most any of its servers and databases allows, or, without any,
// StateForbidden for production, StateNotGranted for staging and StateNoChannel otherwise.
//
// Every entry comes back as Redact leaves it under its access: one the AI must not connect to
// (Connects is false) says nothing of how one would.
func Resolve(entries []Entry) ([]Resolved, error) {
	if len(entries) == 0 {
		return nil, ErrEmpty
	}
	tiers := map[string]resource.Tier{}
	seen := map[string]bool{}
	for _, e := range entries {
		if err := validate(e.MapEntry); err != nil {
			return nil, err
		}
		if seen[e.Code] {
			return nil, fmt.Errorf("envmap: %s is in the map twice", e.Code)
		}
		seen[e.Code] = true
		if e.Env != nil {
			tiers[e.Code] = e.Env.Tier
		}
	}
	// An environment that is not in the map gets the most guarded tier its servers and
	// databases were given, so they all say the same; one that was given none counts as
	// production.
	said := map[string]resource.Tier{}
	for _, e := range entries {
		env := parent(e.MapEntry)
		if _, ok := tiers[env]; ok || env == "" {
			continue
		}
		if t, ok := said[env]; !ok || tierRank(e.Tier) > tierRank(t) {
			said[env] = e.Tier
		}
	}
	maps.Copy(tiers, said)
	out := make([]Resolved, len(entries))
	children := map[string][]Access{}
	for i, e := range entries {
		r := Resolved{Entry: e}
		switch {
		case e.Env != nil:
			r.Tier = e.Env.Tier
		case e.Server != nil:
			r.Tier = tiers[e.Server.Env]
			r.Access = e.Access
			if r.Access.State == "" {
				r.Access = phaseOne(r.Tier, e.Server.Access.Level, false, nil)
			}
			children[e.Server.Env] = append(children[e.Server.Env], r.Access)
		case e.Database != nil:
			r.Tier = tiers[e.Database.Env]
			r.Access = e.Access
			if r.Access.State == "" {
				r.Access = phaseOne(r.Tier, e.Database.Access.Level, len(e.Channels) > 0, e.MissingSecrets)
			}
			children[e.Database.Env] = append(children[e.Database.Env], r.Access)
		}
		out[i] = r
	}
	for i, r := range out {
		if r.Entry.Env != nil {
			out[i].Access = r.Entry.Access
			if out[i].Access.State == "" {
				out[i].Access = envAccess(r.Tier, children[r.Entry.Code])
			}
		}
	}
	for i, r := range out {
		out[i].Entry = Redact(r.Entry, r.Access)
	}
	slices.SortStableFunc(out, func(a, b Resolved) int {
		return cmp.Or(cmp.Compare(tierRank(a.Tier), tierRank(b.Tier)), cmp.Compare(a.Entry.Code, b.Entry.Code))
	})
	return out, nil
}

// parent returns the code of the environment of a server or a database; empty for an
// environment.
func parent(e kind.MapEntry) string {
	switch {
	case e.Server != nil:
		return e.Server.Env
	case e.Database != nil:
		return e.Database.Env
	}
	return ""
}

// guarded reports whether a tier is production, or treated as it: empty or unknown.
func guarded(t resource.Tier) bool {
	return t == resource.TierProd || !t.Valid()
}

func phaseOne(tier resource.Tier, level kind.Level, channel bool, missing []string) Access {
	switch {
	case guarded(tier):
		return Access{State: StateForbidden}
	case tier == resource.TierStaging:
		return Access{State: StateNotGranted}
	}
	if level == "" {
		level = kind.DefaultLevel(tier)
	}
	switch {
	case level == kind.LevelNone:
		return Access{State: StateForbidden}
	case !channel:
		return Access{State: StateNoChannel}
	case len(missing) > 0:
		return Access{State: StateNeedsSecret, Level: kind.LevelRead, MissingSecrets: sortedSet(missing)}
	}
	return Access{State: StateAllowed, Level: kind.LevelRead}
}

func envAccess(tier resource.Tier, children []Access) Access {
	switch {
	case guarded(tier):
		return Access{State: StateForbidden}
	case tier == resource.TierStaging:
		return Access{State: StateNotGranted}
	case len(children) == 0:
		return Access{State: StateNoChannel}
	}
	best := children[0]
	for _, c := range children[1:] {
		if c.State.rank() > best.State.rank() {
			best = c
		}
	}
	return best
}

// tierRank orders tiers as the API lists them: dev, test, staging, prod, then anything else,
// the empty tier included: whatever is not one of the four is treated as production or stricter.
func tierRank(t resource.Tier) int {
	if i := slices.Index(resource.Tiers(), t); i >= 0 {
		return i
	}
	return len(resource.Tiers())
}

func validate(e kind.MapEntry) error {
	if !resource.ValidCode(e.Code) {
		return fmt.Errorf("envmap: %q is not a resource code", e.Code)
	}
	set := map[string]bool{resource.KindEnv: e.Env != nil, resource.KindServer: e.Server != nil, resource.KindDatabase: e.Database != nil}
	if _, ok := set[e.Kind]; !ok {
		return fmt.Errorf("envmap: %s is of kind %q, which has no place in the map", e.Code, e.Kind)
	}
	for k, ok := range set {
		if ok != (k == e.Kind) {
			return fmt.Errorf("envmap: %s/%s: exactly the part for its kind must be set", e.Kind, e.Code)
		}
	}
	if e.Env != nil {
		return nil
	}
	if env := parent(e); !resource.ValidCode(env) {
		return fmt.Errorf("envmap: %s/%s: its environment %q is not a resource code", e.Kind, e.Code, env)
	}
	return nil
}

func sortedSet(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return slices.Compact(out)
}

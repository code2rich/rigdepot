// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package envpeers is what the check rules about environments know beyond the resource they
// check: the environments, servers and databases among Input.Peers, read from their entries in
// the environment map (Peer.Map). It answers "what tier is this environment", "which server is
// that" and "which hosts are production"; the rules envref and envtier, and the prod_target key
// of dangerous, share it.
//
// A resource checked on its own has no peers, and a peer whose entry is not known (Peer.Map is
// nil) cannot be compared with. Either way the answer is "not known", never a guess: a rule then
// reports nothing that needs comparing.
//
// The package also reads the checked resource's own file (File), because a rule only gets its
// files: environments, servers, databases and MCP servers are single YAML files, and a finding
// needs the line of the value it is about.
package envpeers

import (
	"net/url"
	"slices"
	"strings"

	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

// Index finds peers by code.
type Index struct {
	byCode map[string]check.Peer
}

// New indexes the peers.
func New(peers check.Peers) Index {
	x := Index{byCode: make(map[string]check.Peer, len(peers))}
	for _, p := range peers {
		x.byCode[p.Ref.Code] = p
	}
	return x
}

// Empty reports whether there are no peers at all: the resource is checked on its own, and
// nothing can be said about what it refers to, not even that it is missing.
func (x Index) Empty() bool { return len(x.byCode) == 0 }

// Lookup returns the peer with the code, of any kind.
func (x Index) Lookup(code string) (check.Peer, bool) {
	p, ok := x.byCode[code]
	return p, ok
}

// Tier returns the tier of the environment with the code. It is false when there is no such
// environment among the peers or when its entry is not known.
func (x Index) Tier(env string) (resource.Tier, bool) {
	p, ok := x.byCode[env]
	if !ok || p.Ref.Kind != resource.KindEnv || p.Map == nil || p.Map.Env == nil {
		return "", false
	}
	return p.Map.Env.Tier, true
}

// Server returns the entry of the server with the code, when it is among the peers and known.
func (x Index) Server(code string) (*kind.ServerEntry, bool) {
	p, ok := x.byCode[code]
	if !ok || p.Ref.Kind != resource.KindServer || p.Map == nil || p.Map.Server == nil {
		return nil, false
	}
	return p.Map.Server, true
}

// Database returns the entry of the database with the code, when it is among the peers and
// known.
func (x Index) Database(code string) (*kind.DatabaseEntry, bool) {
	p, ok := x.byCode[code]
	if !ok || p.Ref.Kind != resource.KindDatabase || p.Map == nil || p.Map.Database == nil {
		return nil, false
	}
	return p.Map.Database, true
}

// Production is what the peers say is production.
type Production struct {
	// Envs are the codes of the environments of tier prod, sorted.
	Envs []string
	// Hosts are the host names of the production servers and databases and of the production
	// environments' addresses, in lower case, sorted, each once.
	Hosts []string
}

// Production returns the production environments among the peers and their hosts. A server or
// database counts when the environment it belongs to is a production one among the peers.
func (x Index) Production() Production {
	var out Production
	hosts := map[string]bool{}
	add := func(h string) {
		if h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), ".")); h != "" {
			hosts[h] = true
		}
	}
	for code, p := range x.byCode {
		if p.Map == nil {
			continue
		}
		switch {
		case p.Map.Env != nil && p.Map.Env.Tier == resource.TierProd:
			out.Envs = append(out.Envs, code)
			for _, l := range p.Map.Env.URLs {
				if u, err := url.Parse(l.URL); err == nil {
					add(u.Hostname())
				}
			}
		case p.Map.Server != nil && x.isProd(p.Map.Server.Env):
			add(p.Map.Server.Host)
		case p.Map.Database != nil && x.isProd(p.Map.Database.Env):
			add(p.Map.Database.Host)
		}
	}
	slices.Sort(out.Envs)
	for h := range hosts {
		out.Hosts = append(out.Hosts, h)
	}
	slices.Sort(out.Hosts)
	return out
}

func (x Index) isProd(env string) bool {
	t, ok := x.Tier(env)
	return ok && t == resource.TierProd
}

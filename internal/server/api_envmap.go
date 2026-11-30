// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package server

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/envmap"
	"github.com/code2rich/rigdepot/internal/server/catalog"
	"github.com/code2rich/rigdepot/internal/server/delivery"
	"github.com/code2rich/rigdepot/internal/server/httpapi"
)

// GetMyEnvMap answers GET /me/envmap: the environments, servers and databases the caller sees,
// with what they can do with each (delivery.Service.EnvMap). Only the map entries go out: never
// a password, a key or a ${secret:NAME} reference.
func (d *deliveryAPI) GetMyEnvMap(ctx context.Context, _ httpapi.GetMyEnvMapRequestObject) (httpapi.GetMyEnvMapResponseObject, error) {
	a, err := deliveryCaller(ctx)
	if err != nil {
		return nil, err
	}
	configured := map[string]bool{}
	if f := d.hooks.secretsConfigured; f != nil {
		if configured, err = f(ctx, a.UserID); err != nil {
			return nil, err
		}
	}
	entries, err := d.svc.EnvMap(ctx, a, configured)
	if err != nil {
		return nil, deliveryError(ctx, err)
	}
	out := httpapi.EnvMap{Envs: []httpapi.EnvMapEnv{}, Servers: []httpapi.EnvMapServer{}, Databases: []httpapi.EnvMapDatabase{}}
	for _, e := range entries {
		switch m := e.Entry.MapEntry; {
		case m.Env != nil:
			out.Envs = append(out.Envs, envMapEnv(e, m.Env))
		case m.Server != nil:
			out.Servers = append(out.Servers, envMapServer(e, m.Server))
		case m.Database != nil:
			out.Databases = append(out.Databases, envMapDatabase(e, m.Database))
		}
	}
	return httpapi.GetMyEnvMap200JSONResponse(out), nil
}

// envTier is the tier of an entry as the contract writes it: one whose tier nothing says (its
// environment is not published) is treated as production, and said to be.
func envTier(t resource.Tier) httpapi.EnvTier {
	if !t.Valid() {
		return httpapi.EnvTier(resource.TierProd)
	}
	return httpapi.EnvTier(t)
}

func envMyAccess(a envmap.Access) httpapi.EnvMyAccess {
	out := httpapi.EnvMyAccess{State: httpapi.EnvMyAccessState(a.State)}
	if a.Level != "" && (a.State == envmap.StateAllowed || a.State == envmap.StateNeedsSecret) {
		l := httpapi.EnvMyAccessLevel(a.Level)
		out.Level = &l
	}
	if a.State == envmap.StateNeedsSecret && len(a.MissingSecrets) > 0 {
		names := slices.Clone(a.MissingSecrets)
		out.MissingSecrets = &names
	}
	return out
}

func envOrigin(r catalog.Resource) *httpapi.Origin {
	if r.Origin == "" {
		return nil
	}
	o := httpapi.Origin(r.Origin)
	return &o
}

func optCode(code string) *httpapi.ResourceCode {
	if code == "" {
		return nil
	}
	return &code
}

func envMapEnv(e delivery.EnvEntry, m *kind.EnvEntry) httpapi.EnvMapEnv {
	out := httpapi.EnvMapEnv{Code: e.Resource.Code, Name: e.Resource.Name, Summary: optStr(e.Resource.Summary),
		Scope: string(e.Resource.Scope), Origin: envOrigin(e.Resource), Tier: envTier(e.Tier),
		Urls: []httpapi.EnvMapLink{}, Accounts: []httpapi.EnvMapAccount{}, Depends: []httpapi.EnvDependency{},
		Rules: strs(slices.Clone(m.Rules)), MyAccess: envMyAccess(e.Access)}
	for _, u := range m.URLs {
		out.Urls = append(out.Urls, httpapi.EnvMapLink{Name: u.Name, Url: u.URL})
	}
	for _, ac := range m.Accounts {
		out.Accounts = append(out.Accounts, httpapi.EnvMapAccount{Name: ac.Name, User: ac.User})
	}
	for _, dep := range m.Depends {
		out.Depends = append(out.Depends, httpapi.EnvDependency{Env: optCode(dep.Env), Name: optStr(dep.Name), Url: optStr(dep.URL), Note: optStr(dep.Note)})
	}
	return out
}

func envMapServer(e delivery.EnvEntry, m *kind.ServerEntry) httpapi.EnvMapServer {
	out := httpapi.EnvMapServer{Code: e.Resource.Code, Name: e.Resource.Name, Summary: optStr(e.Resource.Summary),
		Scope: string(e.Resource.Scope), Origin: envOrigin(e.Resource), Env: m.Env, Tier: envTier(e.Tier), Host: m.Host,
		Role: optStr(m.Role), Via: optCode(m.Via), Paths: []httpapi.ServerPath{}, MyAccess: envMyAccess(e.Access)}
	if m.OS != "" {
		os := httpapi.ServerOS(m.OS)
		out.Os = &os
	}
	if m.Login.Method != "" {
		out.Login = &httpapi.EnvMapServerLogin{Method: httpapi.ServerLoginMethod(m.Login.Method), User: optStr(m.Login.User)}
	}
	for _, p := range m.Paths {
		out.Paths = append(out.Paths, httpapi.ServerPath{Path: p.Path, Note: optStr(p.Note)})
	}
	if m.Access.Level != "" || len(m.Access.Allow) > 0 {
		acc := &httpapi.ServerAccess{}
		if m.Access.Level != "" {
			l := httpapi.ServerAccessLevel(m.Access.Level)
			acc.Level = &l
		}
		if len(m.Access.Allow) > 0 {
			allow := slices.Clone(m.Access.Allow)
			acc.Allow = &allow
		}
		out.Access = acc
	}
	return out
}

func envMapDatabase(e delivery.EnvEntry, m *kind.DatabaseEntry) httpapi.EnvMapDatabase {
	out := httpapi.EnvMapDatabase{Code: e.Resource.Code, Name: e.Resource.Name, Summary: optStr(e.Resource.Summary),
		Scope: string(e.Resource.Scope), Origin: envOrigin(e.Resource), Env: m.Env, Tier: envTier(e.Tier),
		Engine: httpapi.DatabaseEngine(m.Engine), Version: optStr(m.Version), Host: optStr(m.Host), Database: optStr(m.Database),
		Via: optCode(m.Via), Notes: strs(slices.Clone(m.Notes)), Channels: []httpapi.ResourceRef{}, MyAccess: envMyAccess(e.Access)}
	if m.Port > 0 {
		port := m.Port
		out.Port = &port
	}
	if m.Read != nil || m.Write != nil {
		acc := &httpapi.EnvMapDatabaseAccounts{}
		if m.Read != nil {
			acc.Read = &httpapi.EnvMapDatabaseAccount{User: m.Read.User, Ai: !m.Read.NoAI}
		}
		if m.Write != nil {
			acc.Write = &httpapi.EnvMapDatabaseAccount{User: m.Write.User, Ai: !m.Write.NoAI}
		}
		out.Accounts = acc
	}
	if m.Access.Level != "" || m.Access.MaxRows > 0 || m.Access.Timeout > 0 {
		acc := &httpapi.DatabaseAccess{}
		if m.Access.Level != "" {
			l := httpapi.DatabaseAccessLevel(m.Access.Level)
			acc.Level = &l
		}
		if m.Access.MaxRows > 0 {
			n := m.Access.MaxRows
			acc.MaxRows = &n
		}
		if m.Access.Timeout > 0 {
			t := durationText(m.Access.Timeout)
			acc.Timeout = &t
		}
		out.Access = acc
	}
	for _, ch := range e.Channels {
		out.Channels = append(out.Channels, httpapi.ResourceRef{Code: ch.Code, Kind: ch.Kind, Name: ch.Name})
	}
	return out
}

// durationText writes a duration the way the repository does (DatabaseAccess.timeout): a
// whole number of the largest unit that divides it, "2m", "30s", "1500ms".
func durationText(d time.Duration) string {
	for _, u := range []struct {
		unit time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}} {
		if d%u.unit == 0 {
			return fmt.Sprintf("%d%s", d/u.unit, u.name)
		}
	}
	return fmt.Sprintf("%dms", max(d/time.Millisecond, 1))
}

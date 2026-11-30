// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	extcheck "github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// Environments, servers and databases are resources like the others: imported, registered on
// the web, checked, published. What is particular to them lives here: a resource registered on
// its own refers to published resources, an MCP server's database belongs to its environment,
// personal ones are dev only, and the tiers the environment map is guarded by.

// envCredsRule is the rule about credentials in environments, servers, databases and MCP
// servers (builtin/checks/envcreds). Like secretsRule, the catalog knows it by its identifier.
const envCredsRule = "envcreds"

// plaintextCredential reports whether a finding is a credential an environment, a server or a
// database would store in plain text: a password or key that is not a whole ${secret:NAME}, a
// string shaped like a token, a password in an address. The contract types those fields as
// secret references, so the web refuses them instead of storing them as a draft. A shared
// secret used where it should not be (shared_unbound) is no plaintext: it stays a finding.
func plaintextCredential(kindID string, f Finding) bool {
	switch kindID {
	case resource.KindEnv, resource.KindServer, resource.KindDatabase:
	default:
		return false
	}
	switch f.Message {
	case "check." + envCredsRule + ".literal", "check." + envCredsRule + ".token_like", "check." + envCredsRule + ".url_password":
		return f.Rule == envCredsRule
	}
	return false
}

// refIssues checks a resource that came alone against the published resources the way the
// repository reader checks one against the rest of its repository (repoformat, checkRefs): every
// code it refers to is a published resource other than itself, and an MCP server's env is an
// environment and its database a database of that environment. It returns one field error per
// problem, with the reader's code for them (undefined-ref, repoformat.CodeUndefinedRef) and, as
// the field, where the resource names the code ("env", "depends[0].env", "via"; see fields.go).
func refIssues(c candidate, peers extcheck.Peers) []FieldError {
	byCode := make(map[string]extcheck.Peer, len(peers))
	for _, p := range peers {
		byCode[p.Ref.Code] = p
	}
	where := refPaths(c.Resource)
	var out []FieldError
	bad := func(field, format string, args ...any) {
		if field == "" {
			field = fieldAt(c.Resource.Kind.Layout(), c.Ref.Code, "", "")
		}
		out = append(out, FieldError{Field: field, Code: repoformat.CodeUndefinedRef, Detail: fmt.Sprintf(format, args...)})
	}
	for _, code := range c.Meta.References {
		if code == c.Ref.Code {
			bad(where[code], "refers to itself (%q)", code)
		} else if _, ok := byCode[code]; !ok {
			bad(where[code], "refers to %q, which is not a published resource", code)
		}
	}
	if len(out) > 0 {
		return out
	}
	if env, ok := byCode[c.Meta.Env]; ok && env.Ref.Kind != resource.KindEnv {
		bad("env", "env: %q is not an environment but of kind %s", c.Meta.Env, env.Ref.Kind)
	}
	db, ok := byCode[c.Meta.Database]
	switch {
	case !ok:
	case db.Ref.Kind != resource.KindDatabase:
		bad("database", "database: %q is not a database but of kind %s", c.Meta.Database, db.Ref.Kind)
	case db.Map != nil && db.Map.Database != nil && db.Map.Database.Env != c.Meta.Env:
		bad("database", "database: %q belongs to the environment %q, not to %q, the server's env", c.Meta.Database, db.Map.Database.Env, c.Meta.Env)
	}
	return out
}

// checkPersonal refuses an environment, a server or a database in the "me" scope (as its
// metadata says, or because the resource was created there) unless it is, or belongs to, an
// environment of tier dev: a person's own environment is something like a virtual machine on
// their computer, never a shared test system or production.
func (s *Service) checkPersonal(ctx context.Context, c candidate) error {
	m := c.Meta.Map
	if m == nil {
		return nil
	}
	personal := c.Meta.Scope == resource.ScopeMe
	if !personal {
		row, found, err := s.findRow(ctx, s.db, c.Ref.Code)
		if err != nil {
			return err
		}
		personal = found && row.Scope == resource.ScopeMe
	}
	if !personal {
		return nil
	}
	var tier resource.Tier
	var env string
	switch {
	case m.Env != nil:
		tier = m.Env.Tier
	case m.Server != nil:
		env = m.Server.Env
	case m.Database != nil:
		env = m.Database.Env
	}
	if env != "" {
		tiers, err := s.EnvTiers(ctx)
		if err != nil {
			return err
		}
		tier = tiers[env]
	}
	if tier == resource.TierDev {
		return nil
	}
	params := map[string]any{"tier": string(tier)}
	if env != "" {
		params["env"] = env
	}
	return ErrPersonalEnvNotDev.with(params)
}

// EnvTiers returns the tier of every published environment, by code, whoever may see it: the
// tier of a server or a database is its environment's, even for someone who does not see the
// environment itself.
func (s *Service) EnvTiers(ctx context.Context) (map[string]resource.Tier, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code, meta FROM resources WHERE status = 'published' AND kind = ?`, resource.KindEnv)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]resource.Tier{}
	for rows.Next() {
		var code, meta string
		if err := rows.Scan(&code, &meta); err != nil {
			return nil, err
		}
		var m Meta
		if err := json.Unmarshal([]byte(meta), &m); err != nil {
			return nil, fmt.Errorf("catalog: meta of %s: %w", code, err)
		}
		if m.Map != nil && m.Map.Env != nil {
			out[code] = m.Map.Env.Tier
		}
	}
	return out, rows.Err()
}

// sharedSecrets returns the names of the shared secrets, sorted (Options.SharedSecrets).
func (s *Service) sharedSecrets(ctx context.Context) ([]string, error) {
	if s.shared == nil {
		return nil, nil
	}
	names, err := s.shared(ctx)
	if err != nil {
		return nil, fmt.Errorf("catalog: the shared secrets: %w", err)
	}
	names = slices.Clone(names)
	slices.Sort(names)
	return slices.Compact(names), nil
}

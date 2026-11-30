// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envtier

import (
	"context"
	"strconv"
	"strings"

	"github.com/code2rich/rigdepot/builtin/checks/internal/envpeers"
	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
)

const id = "envtier"

// minRGD is the first version of rgd that knows env on an MCP server and keeps to its tier.
var minRGD = [3]int{0, 2, 0}

type rule struct{}

// New returns the rule.
func New() check.Rule { return rule{} }

func (rule) ID() string               { return id }
func (rule) Severity() check.Severity { return check.MustFix }
func (rule) Applies(k string) bool {
	return k == resource.KindServer || k == resource.KindDatabase || k == resource.KindMCP
}

func (rule) Check(_ context.Context, in check.Input) ([]check.Finding, error) {
	f, err := envpeers.Read(in.Files, in.Ref.Code)
	if err != nil || f == nil {
		return nil, err
	}
	c := checker{f: f}
	env := f.Root.Get("env")
	tier, known := envpeers.New(in.Peers).Tier(env.String())
	switch in.Ref.Kind {
	case resource.KindServer, resource.KindDatabase:
		c.access(in.Ref.Kind, tier, known)
	case resource.KindMCP:
		if known && tier.AtLeast(resource.TierStaging) {
			c.boundAbove(env, tier, in.Repo)
		}
	}
	return c.found, nil
}

type checker struct {
	f     *envpeers.File
	found []check.Finding
}

func (c *checker) add(sev check.Severity, at envpeers.Node, problem string, params map[string]any) {
	c.found = append(c.found, check.Finding{Rule: id, Severity: sev, File: c.f.Name, Line: at.Line(), Message: "check." + id + "." + problem, Params: params})
}

// access checks the level and accounts of a server or a database against its tier, when known.
func (c *checker) access(k string, tier resource.Tier, known bool) {
	root := c.f.Root
	levelNode := root.Get("access", "level")
	level := kind.Level(levelNode.String())
	if known {
		switch {
		case tier == resource.TierProd && level != "" && level != kind.LevelNone:
			c.add(check.MustFix, levelNode, "prod_level", map[string]any{"level": string(level)})
		case tier == resource.TierStaging && (level == kind.LevelWrite || level == kind.LevelExec):
			c.add(check.MustFix, levelNode, "staging_level", map[string]any{"level": string(level)})
		}
	}
	if k != resource.KindDatabase {
		return
	}
	if write := root.Get("accounts", "write"); write.Exists() && known {
		if ai, ok := write.Get("ai").Bool(); !ok || ai {
			sev := check.Advisory
			if tier.AtLeast(resource.TierStaging) {
				sev = check.MustFix
			}
			c.add(sev, write, "write_account_ai", map[string]any{"user": write.Get("user").String(), "tier": string(tier)})
		}
	}
	at := levelNode
	if level == "" {
		// The level is the tier's default, and only the two engines whose statements can be
		// classified can be read at all.
		engine := root.Get("engine").String()
		if !known || (engine != kind.EngineMySQL && engine != kind.EnginePostgres) {
			return
		}
		level, at = kind.DefaultLevel(tier), root.Get("env")
	}
	if level == kind.LevelRead && !root.Get("accounts", "read").Exists() {
		c.add(check.MustFix, at, "read_without_account", nil)
	}
}

// boundAbove checks an MCP server bound to a staging or production environment.
func (c *checker) boundAbove(env envpeers.Node, tier resource.Tier, repo check.Repo) {
	for _, t := range c.f.Root.Get("tools").Items() {
		if w, _ := t.Get("writes").Bool(); w {
			c.add(check.MustFix, t, "write_tool", map[string]any{"tool": t.Get("name").String(), "env": env.String(), "tier": string(tier)})
		}
	}
	if repo.Known && !atLeast(repo.RequiresRGD, minRGD) {
		c.add(check.MustFix, env, "requires_rgd", map[string]any{"env": env.String(), "tier": string(tier), "min": version(minRGD)})
	}
}

// atLeast reports whether a requirement written ">=1.2.3" asks for min or later. Anything that
// cannot be read does not.
func atLeast(req string, min [3]int) bool {
	v, ok := strings.CutPrefix(strings.TrimSpace(req), ">=")
	if !ok {
		return false
	}
	v, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(v), "v"), "-")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	var got [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return false
		}
		got[i] = n
	}
	for i := range got {
		if got[i] != min[i] {
			return got[i] > min[i]
		}
	}
	return true
}

func version(v [3]int) string {
	return strconv.Itoa(v[0]) + "." + strconv.Itoa(v[1]) + "." + strconv.Itoa(v[2])
}

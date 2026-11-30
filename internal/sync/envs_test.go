// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package sync

import (
	"bytes"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/envmap"
	"github.com/code2rich/rigdepot/internal/executor"
	"github.com/code2rich/rigdepot/internal/manifest"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// The kinds of these tests stand in for builtin/kinds/env, database and mcp, which the core must
// not import:
//
//   - envs/<code>/env.txt holds the tier: an environment, a map entry;
//   - databases/<code>/db.txt holds the code of its environment: a database, a map entry;
//   - bound/<code>/bound.txt is an MCP server (kind.Connector), one "key=value" per line: env,
//     database, secret (the secret its environment refers to) and tool=<name>[:statement|:writes].
//     It is delivered natively, or as a skill that lists its tools (honouring
//     RenderOptions.Hidden) where the tool takes no MCP servers.

type mapSpec struct{ e kind.MapEntry }

func (s mapSpec) MapEntry() kind.MapEntry { return s.e }

type envKind struct{}

func (envKind) ID() string          { return resource.KindEnv }
func (envKind) Layout() kind.Layout { return kind.Layout{Dir: "envs"} }
func (envKind) Schema() []byte      { return nil }
func (envKind) Forms() []kind.Form  { return nil }
func (envKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	tier, err := fs.ReadFile(files, "env.txt")
	return mapSpec{kind.MapEntry{Kind: resource.KindEnv, Code: ref.Code, Name: ref.Code + " env",
		Env: &kind.EnvEntry{Tier: resource.Tier(strings.TrimSpace(string(tier)))}}}, err
}

type dbKind struct{}

func (dbKind) ID() string          { return resource.KindDatabase }
func (dbKind) Layout() kind.Layout { return kind.Layout{Dir: "databases"} }
func (dbKind) Schema() []byte      { return nil }
func (dbKind) Forms() []kind.Form  { return nil }
func (dbKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	env, err := fs.ReadFile(files, "db.txt")
	return mapSpec{kind.MapEntry{Kind: resource.KindDatabase, Code: ref.Code,
		Database: &kind.DatabaseEntry{Env: strings.TrimSpace(string(env)), Engine: kind.EngineMySQL, Host: ref.Code + ".example.com"}}}, err
}

type boundSpec struct {
	ref  resource.Ref
	conn kind.Connection
}

func (s boundSpec) Connection() kind.Connection { return s.conn }

type boundKind struct{}

func (boundKind) ID() string          { return resource.KindMCP }
func (boundKind) Layout() kind.Layout { return kind.Layout{Dir: "bound"} }
func (boundKind) Schema() []byte      { return nil }
func (boundKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	raw, err := fs.ReadFile(files, "bound.txt")
	if err != nil {
		return nil, err
	}
	s := boundSpec{ref: ref, conn: kind.Connection{Transport: "stdio", Command: ref.Code + "-mcp"}}
	for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		k, v, _ := strings.Cut(ln, "=")
		switch k {
		case "env":
			s.conn.Environment = v
		case "database":
			s.conn.Database = v
		case "secret":
			s.conn.Env = map[string]adapter.Value{"PASSWORD": {Secret: v}}
		case "tool":
			name, mark, _ := strings.Cut(v, ":")
			t := kind.ConnectionTool{Name: name, Writes: mark == "writes"}
			if mark == "statement" {
				t.Statement = "sql"
			}
			s.conn.Tools = append(s.conn.Tools, t)
		}
	}
	return s, nil
}
func (boundKind) Forms() []kind.Form {
	return []kind.Form{
		{Needs: kind.Needs{MCP: true}, Render: func(sp kind.Spec, _ adapter.Capabilities, opt kind.RenderOptions) ([]adapter.Artifact, error) {
			s := sp.(boundSpec)
			return []adapter.Artifact{adapter.MCPServer{Resource: s.ref, EntryName: opt.Prefix + s.ref.Code, Transport: adapter.Stdio, Command: s.conn.Command}}, nil
		}},
		{Needs: kind.Needs{Skills: true}, Degraded: "mcp.as_skill", Render: func(sp kind.Spec, _ adapter.Capabilities, opt kind.RenderOptions) ([]adapter.Artifact, error) {
			s := sp.(boundSpec)
			body := "---\nname: " + opt.Prefix + s.ref.Code + "\ndescription: call it\n---\n"
			for _, t := range s.conn.Tools {
				if opt.Hidden == nil || !opt.Hidden(t.Name) {
					body += "- " + t.Name + "\n"
				}
			}
			return []adapter.Artifact{adapter.SkillDir{Resource: s.ref, DirName: opt.Prefix + s.ref.Code,
				Files: []adapter.File{{Path: "SKILL.md", Data: []byte(body)}}}}, nil
		}},
	}
}

func envKinds() *kind.Registry {
	r := kind.NewRegistry()
	r.Register(skillKind{})
	r.Register(envKind{})
	r.Register(dbKind{})
	r.Register(boundKind{})
	return r
}

func (r repo) env(code string, tier resource.Tier) repo {
	r["envs/"+code+"/env.txt"] = string(tier) + "\n"
	r["envs/"+code+"/meta.yaml"] = "name: " + code + "\n"
	return r
}

func (r repo) database(code, env string) repo {
	r["databases/"+code+"/db.txt"] = env + "\n"
	r["databases/"+code+"/meta.yaml"] = "name: " + code + "\n"
	return r
}

func (r repo) bound(code string, lines ...string) repo {
	r["bound/"+code+"/bound.txt"] = strings.Join(lines, "\n") + "\n"
	r["bound/"+code+"/meta.yaml"] = "name: " + code + "\n"
	return r
}

// envState reads r with the kinds of these tests.
func (r repo) envState(t *testing.T) *desired.State {
	t.Helper()
	fsys := fstest.MapFS{}
	for p, s := range r {
		fsys[p] = &fstest.MapFile{Data: []byte(s)}
	}
	read, err := repoformat.Read(fsys, repoformat.Options{Kinds: envKinds(), Alone: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range read.Failed {
		t.Fatalf("%s could not be read: %+v", f.Path, f.Issues)
	}
	return desired.FromRepo(read, desired.Source{Type: desired.SourceRepo, URL: "https://git.example.com/resources.git"}, desired.Filter{})
}

// thirdAI takes skills only, in a directory nobody else reads.
func thirdAI() adapter.Adapter {
	return adapter.FromProfile(adapter.Profile{
		ID: "thirdai", Name: "Third AI",
		Detect:   adapter.Detect{Dirs: []string{"{config}"}},
		Roots:    map[string]adapter.Root{"config": {Default: "~/.thirdai"}},
		Verified: verified,
		Skills:   &adapter.SkillsTarget{Dir: "{config}/skills", Layout: adapter.LayoutDir},
	})
}

// mcpOnly takes MCP servers only.
func mcpOnly() adapter.Adapter {
	return adapter.FromProfile(adapter.Profile{
		ID: "mcponly", Name: "MCP Only",
		Detect:   adapter.Detect{Dirs: []string{"{config}"}},
		Roots:    map[string]adapter.Root{"config": {Default: "~/.mcponly"}},
		Verified: verified,
		MCP:      &adapter.MCPTarget{Files: []string{"{config}/mcp.json"}, Format: adapter.JSON, Path: []string{"servers"}},
	})
}

var mapDir = brand.Prefix + envmap.Name

func shopRepo() repo {
	return newRepo().skill("unit-testing", "v1\n").
		env("shop-test", resource.TierTest).env("shop-prod", resource.TierProd).
		database("shop-test-db", "shop-test")
}

// mapItems returns the plan's items of the environment map, by tool.
func mapItems(p *Plan) map[string]Item {
	out := map[string]Item{}
	for _, it := range p.Items {
		if it.Resource == envmap.Resource || (it.Resource.Code == envmap.Resource.Code && it.Target.Op == manifest.OpTree) {
			out[it.Tool] = it
		}
	}
	return out
}

// The environments, servers and databases a person gets become one skill, written into every
// tool that takes skills, the same in each, under the virtual resource env/rigdepot. The kinds'
// own resources are not delivered (and not reported as skipped). Uninstalling removes it.
func TestTheEnvironmentMapReachesEveryTool(t *testing.T) {
	w := newWorld(t, fakeCode(), otherAI(), thirdAI())
	initial := w.snapshot()
	st := shopRepo().envState(t)

	p, _ := w.run(st, Options{}, ConsentInput{})
	if p.Map == nil || p.Map.Err != nil || p.Map.Envs() != 2 ||
		!slices.Equal(p.Map.Tiers, []TierCount{{resource.TierTest, 1}, {resource.TierProd, 1}}) {
		t.Fatalf("the map: %+v", p.Map)
	}
	items := mapItems(p)
	if len(items) != 2 || items["fakecode"].Action != ActionCreate || items["thirdai"].Action != ActionCreate {
		t.Fatalf("the map's items: %+v", items)
	}
	if it := items["fakecode"]; it.Resource != envmap.Resource || it.Resource.Version != 0 || !slices.Equal(it.SharedWith, []string{"otherai"}) {
		t.Errorf("the map is recorded as %v, shared with %v", it.Resource, it.SharedWith)
	}
	for _, tl := range p.Tools {
		for _, sk := range tl.Skips {
			t.Errorf("%s skipped %v: %s", tl.ID, sk.Resource, sk.Detail)
		}
	}

	skill := w.read("~/.fakecode/skills/" + mapDir + "/SKILL.md")
	if !strings.HasPrefix(skill, "---\nname: \""+mapDir+"\"") || !strings.Contains(skill, "shop-test") || !strings.Contains(skill, "shop-prod") {
		t.Errorf("SKILL.md:\n%s", skill)
	}
	for _, f := range []string{"SKILL.md", "references/shop-test.md", "references/shop-prod.md"} {
		if a, b := w.read("~/.fakecode/skills/"+mapDir+"/"+f), w.read("~/.thirdai/skills/"+mapDir+"/"+f); a != b {
			t.Errorf("%s differs between the tools", f)
		}
	}
	if w.exists("~/.otherai/skills/" + mapDir) {
		t.Error("Other AI got its own copy although it reads Fake Code's directory")
	}
	for _, code := range []string{"shop-test", "shop-prod", "shop-test-db"} {
		if w.exists("~/.fakecode/skills/"+brand.Prefix+code) || w.exists("~/.thirdai/skills/"+brand.Prefix+code) {
			t.Errorf("%s was delivered on its own", code)
		}
	}
	var entries []string
	for _, en := range w.manifest().Entries {
		if en.Resource == envmap.Resource.Code {
			entries = append(entries, en.Tool)
			if en.Version != 0 {
				t.Errorf("the map's entry has version %d", en.Version)
			}
		}
	}
	if !slices.Equal(entries, []string{"fakecode", "thirdai"}) {
		t.Errorf("the map's manifest entries: %v", entries)
	}

	// Again: nothing to do.
	if p := w.plan(st, Options{}); len(p.Changes()) != 0 {
		t.Errorf("a second sync changes %+v", p.Changes())
	}

	up, err := w.eng.PlanUninstall(ctx, UninstallOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range up.Items {
		if it.Resource.Code == envmap.Resource.Code && it.Resource != envmap.Resource {
			t.Errorf("uninstall undoes the map as %v", it.Resource)
		}
	}
	s, err := w.eng.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if _, err := s.Apply(ctx, up, up.Approve(ConsentInput{}, fixedNow())); err != nil {
		t.Fatal(err)
	}
	if d := changes(initial, w.snapshot()); len(d) > 0 {
		t.Errorf("after uninstall the home directory differs: %v", d)
	}
}

// The map is rewritten only when what it says changes: a new version of another resource, or a
// change to an environment the map does not show, leaves it alone; a new tier rewrites it. When
// no environment, server or database is left, the map is undone.
func TestTheEnvironmentMapIsRewrittenOnlyWhenItChanges(t *testing.T) {
	w := newWorld(t)
	r := shopRepo()
	w.run(r.envState(t), Options{}, ConsentInput{})
	before := w.read("~/.fakecode/skills/" + mapDir + "/SKILL.md")

	r.skill("unit-testing", "v2\n")
	r["envs/shop-test/meta.yaml"] = "name: shop-test\nmaintainers: [someone-else]\n"
	p, _ := w.run(r.envState(t), Options{}, ConsentInput{})
	if it := mapItems(p)["fakecode"]; it.Action != ActionNone {
		t.Errorf("the map is %s although nothing it says changed", it.Action)
	}
	if it := item(t, p, "fakecode", "~/.fakecode/skills/"+brand.Prefix+"unit-testing"); it.Action != ActionUpdate {
		t.Errorf("the skill: %s", it.Action)
	}

	r.env("shop-test", resource.TierStaging)
	p, _ = w.run(r.envState(t), Options{}, ConsentInput{})
	if it := mapItems(p)["fakecode"]; it.Action != ActionUpdate {
		t.Errorf("a new tier: the map is %s", it.Action)
	}
	if after := w.read("~/.fakecode/skills/" + mapDir + "/SKILL.md"); after == before {
		t.Error("the map still says what it said before the tier changed")
	}

	for _, code := range []string{"shop-test", "shop-prod", "shop-test-db"} {
		r.without(code)
	}
	p, _ = w.run(r.envState(t), Options{}, ConsentInput{})
	if p.Map != nil {
		t.Errorf("without any environment there is a map: %+v", p.Map)
	}
	if it := mapItems(p)["fakecode"]; it.Action != ActionRevert {
		t.Errorf("the map is %s once no environment is left", it.Action)
	}
	if w.exists("~/.fakecode/skills/" + mapDir) {
		t.Error("the map is still there")
	}
}

// A repository without environments writes no map at all.
func TestNoEnvironmentsNoMap(t *testing.T) {
	w := newWorld(t, fakeCode(), thirdAI())
	p, _ := w.run(newRepo().skill("unit-testing", "v1\n").envState(t), Options{}, ConsentInput{})
	if p.Map != nil || len(mapItems(p)) != 0 || w.exists("~/.fakecode/skills/"+mapDir) || w.exists("~/.thirdai/skills/"+mapDir) {
		t.Errorf("a map without environments: %+v %+v", p.Map, mapItems(p))
	}
}

// The map is in the repository's language, else in the one the options give; a database with a
// channel says which secret is missing when the source tells which are unset.
func TestTheEnvironmentMapsLanguageAndSecrets(t *testing.T) {
	w := newWorld(t)
	r := shopRepo().bound("shop-db", "env=shop-test", "database=shop-test-db", "secret=SHOP_DB_RO", "tool=query:statement")
	r[brand.RepoConfig] = "schema: 1\nlocale: zh-CN\n"
	st := r.envState(t)
	st.Unset = []string{"SHOP_DB_RO"}
	w.run(st, Options{Locale: "en"}, ConsentInput{})
	skill := w.read("~/.fakecode/skills/" + mapDir + "/SKILL.md")
	if !strings.Contains(skill, "环境") || !strings.Contains(skill, "SHOP_DB_RO") {
		t.Errorf("SKILL.md in the repository's language, with the missing secret:\n%s", skill)
	}

	st.Locale = ""
	st.Unset = nil
	p, _ := w.run(st, Options{Locale: "en"}, ConsentInput{})
	skill = w.read("~/.fakecode/skills/" + mapDir + "/SKILL.md")
	if mapItems(p)["fakecode"].Action != ActionUpdate || strings.Contains(skill, "环境") || strings.Contains(skill, "SHOP_DB_RO") {
		t.Errorf("SKILL.md in the person's language, nothing missing:\n%s", skill)
	}
}

// A map that cannot be rendered is unknown, not empty: what was written for it stays.
func TestAMapThatCannotBeRenderedKeepsTheOneBefore(t *testing.T) {
	w := newWorld(t)
	r := shopRepo()
	w.run(r.envState(t), Options{}, ConsentInput{})
	r.database("lost-db", "") // a database that names no environment: not a valid map entry
	p := w.plan(r.envState(t), Options{})
	if p.Map == nil || p.Map.Err == nil {
		t.Fatalf("the map: %+v", p.Map)
	}
	for _, it := range p.Items {
		if it.Resource.Code == envmap.Resource.Code && it.Action.Changes() {
			t.Errorf("the map is %s although it could not be rendered", it.Action)
		}
	}
	tl := toolOf(t, p, "fakecode")
	if !slices.Contains(tl.Held, envmap.Resource.Code) ||
		!slices.ContainsFunc(tl.Skips, func(s adapter.Skip) bool { return s.Resource == envmap.Resource }) {
		t.Errorf("held %v, skips %+v", tl.Held, tl.Skips)
	}
}

// An environment that cannot be read leaves the map unknown, not smaller: it is not rewritten.
func TestAnUnreadableEnvironmentKeepsTheMap(t *testing.T) {
	w := newWorld(t)
	w.run(shopRepo().envState(t), Options{}, ConsentInput{})
	st := shopRepo().envState(t)
	st.Resources = slices.DeleteFunc(st.Resources, func(r desired.Resource) bool { return r.Ref.Code == "shop-prod" })
	st.Failed = append(st.Failed, desired.Failed{Ref: resource.Ref{Kind: resource.KindEnv, Code: "shop-prod"}, Path: "envs/shop-prod"})
	p := w.plan(st, Options{})
	if p.Map == nil || p.Map.Err == nil || !strings.Contains(p.Map.Err.Error(), "env/shop-prod") {
		t.Fatalf("the map: %+v", p.Map)
	}
	if it := mapItems(p)["fakecode"]; it.Action.Changes() {
		t.Errorf("the map is %s while an environment cannot be read", it.Action)
	}
}

// An MCP server bound to a test environment is never connected natively when the command line
// does not stand in between (native-env): it arrives as the skill, listing only the tools the AI
// is given. Bound to staging or production, nothing of it is delivered. Bound to dev, or to
// nothing, it is as before. Plan.Hidden says what is hidden and why.
func TestGuardedServersInNativeMode(t *testing.T) {
	w := newWorld(t)
	r := newRepo().env("shop-dev", resource.TierDev).env("shop-test", resource.TierTest).env("shop-staging", resource.TierStaging).
		bound("dev-db", "env=shop-dev", "tool=execute:writes").
		bound("test-db", "env=shop-test", "tool=query:statement", "tool=list", "tool=execute:writes").
		bound("stage-db", "env=shop-staging", "tool=query:statement").
		bound("lost-db", "env=nowhere", "tool=query:statement").
		bound("notes", "tool=search")
	st := r.envState(t)
	yes := ConsentInput{YesGlobal: true}
	p, _ := w.run(st, Options{}, yes)

	got := w.servers()
	if _, ok := got[brand.Prefix+"dev-db"]; !ok || len(got) != 2 {
		t.Errorf("natively connected: %v; want dev-db and notes only", got)
	}
	if _, ok := got[brand.Prefix+"notes"]; !ok {
		t.Errorf("a server bound to nothing is not connected: %v", got)
	}
	skill := w.read("~/.fakecode/skills/" + brand.Prefix + "test-db/SKILL.md")
	if !strings.Contains(skill, "- query\n") || strings.Contains(skill, "list") || strings.Contains(skill, "execute") {
		t.Errorf("the test database's skill lists other tools than the ones the AI is given:\n%s", skill)
	}
	for _, code := range []string{"stage-db", "lost-db"} {
		if w.exists("~/.fakecode/skills/" + brand.Prefix + code) {
			t.Errorf("%s was delivered", code)
		}
	}
	tl := toolOf(t, p, "fakecode")
	if !slices.Equal(tl.Degraded, []Degraded{{Resource: resource.Ref{Kind: resource.KindMCP, Code: "test-db"}, Note: NoteEnvOnDemand}}) {
		t.Errorf("degraded: %+v", tl.Degraded)
	}
	if len(tl.Skips) != 0 || len(tl.Held) != 0 {
		t.Errorf("skips %+v, held %v", tl.Skips, tl.Held)
	}
	var hidden []string
	for _, h := range p.Hidden {
		hidden = append(hidden, h.Resource.Code+"/"+h.Tool+" "+string(h.Tier)+" "+string(h.Reason))
	}
	want := []string{"lost-db/ prod tier", "stage-db/ staging tier", "test-db/list test unmarked", "test-db/execute test writes"}
	if !slices.Equal(hidden, want) {
		t.Errorf("hidden:\n  %s\nwant:\n  %s", strings.Join(hidden, "\n  "), strings.Join(want, "\n  "))
	}

	// The test environment becomes staging: the skill goes too.
	r.env("shop-test", resource.TierStaging)
	w.run(r.envState(t), Options{}, yes)
	if w.exists("~/.fakecode/skills/" + brand.Prefix + "test-db") {
		t.Error("the skill of a server bound to staging stayed")
	}
}

// A server that was connected natively goes from the tool's configuration once its environment
// is guarded, also from a tool that cannot take the skill instead: it is not held back as a
// resource the tool merely could not take.
func TestAGuardedServerLeavesTheToolsConfiguration(t *testing.T) {
	w := newWorld(t, fakeCode(), mcpOnly())
	r := newRepo().env("shop-test", resource.TierDev).bound("test-db", "env=shop-test", "tool=query:statement", "tool=execute:writes")
	yes := ConsentInput{YesGlobal: true}
	w.run(r.envState(t), Options{}, yes)
	if !strings.Contains(w.read("~/.mcponly/mcp.json"), brand.Prefix+"test-db") {
		t.Fatalf("bound to dev, the server is connected natively:\n%s", w.read("~/.mcponly/mcp.json"))
	}

	r.env("shop-test", resource.TierTest)
	p, _ := w.run(r.envState(t), Options{}, yes)
	if w.exists("~/.mcponly/mcp.json") {
		// The sync made the file; undoing its only key takes the file away again.
		t.Errorf("bound to test, the server is still connected natively:\n%s", w.read("~/.mcponly/mcp.json"))
	}
	if _, ok := w.servers()[brand.Prefix+"test-db"]; ok || !w.exists("~/.fakecode/skills/"+brand.Prefix+"test-db") {
		t.Errorf("Fake Code: servers %v; the skill is there: %v", w.servers(), w.exists("~/.fakecode/skills/"+brand.Prefix+"test-db"))
	}
	tl := toolOf(t, p, "mcponly")
	refused := slices.ContainsFunc(tl.Skips, func(s adapter.Skip) bool {
		return s.Resource.Code == "test-db" && strings.Contains(s.Detail, "only reached through "+brand.CLI)
	})
	if !refused || slices.Contains(tl.Held, "test-db") {
		t.Errorf("MCP Only: skips %+v, held %v", tl.Skips, tl.Held)
	}
}

// Where the command line stands in between, a guarded server stays behind the single entry (which
// filters its tools), unless the AI is given none of them.
func TestGuardedServersBehindTheSingleEntry(t *testing.T) {
	w := newWorld(t)
	r := newRepo().env("shop-test", resource.TierTest).env("shop-prod", resource.TierProd).
		bound("test-db", "env=shop-test", "tool=query:statement", "tool=execute:writes").
		bound("prod-db", "env=shop-prod", "tool=query:statement")
	p, _ := w.run(r.envState(t), Options{MCPMode: adapter.MCPSingleEntry}, ConsentInput{YesGlobal: true})
	tl := toolOf(t, p, "fakecode")
	if !slices.Equal(tl.BehindEntry, []resource.Ref{{Kind: resource.KindMCP, Code: "test-db"}}) || len(tl.Degraded) != 0 {
		t.Errorf("behind the entry %v, degraded %+v", tl.BehindEntry, tl.Degraded)
	}
	if got := w.servers(); len(got) != 1 || got[brand.MCPEntry] == nil {
		t.Errorf("servers %v", got)
	}

	// Without any server whose tools the AI gets, there is no single entry.
	r.env("shop-test", resource.TierStaging)
	w.run(r.envState(t), Options{MCPMode: adapter.MCPSingleEntry}, ConsentInput{YesGlobal: true})
	if got := w.servers(); len(got) != 0 {
		t.Errorf("servers %v", got)
	}
}

// In direct mode (mcp.mode = direct) every server's entry starts "rgd mcp run <code>", which
// passes every message through and filters nothing. So a server bound to test or above gets no
// entry: a test one arrives as the skill, listing only the tools the AI is given (its calls go
// through rgd mcp call, which filters), staging and production arrive not at all. Bound to dev,
// or to nothing, a server keeps its rgd mcp run entry. An entry written while the environment
// was dev goes once it is test.
func TestGuardedServersInDirectMode(t *testing.T) {
	w := newWorld(t)
	const launcher = "/opt/example/bin/" + brand.CLI
	direct := Options{MCPMode: adapter.MCPLauncher, Launcher: launcher}
	yes := ConsentInput{YesGlobal: true}
	r := newRepo().env("shop-dev", resource.TierDev).env("shop-test", resource.TierDev).env("shop-staging", resource.TierStaging).
		bound("dev-db", "env=shop-dev", "tool=execute:writes").
		bound("test-db", "env=shop-test", "tool=query:statement", "tool=list", "tool=execute:writes").
		bound("stage-db", "env=shop-staging", "tool=query:statement").
		bound("lost-db", "env=nowhere", "tool=query:statement").
		bound("notes", "tool=search")
	runs := func(code string) bool {
		e, ok := w.servers()[brand.Prefix+code]
		return ok && e["command"] == launcher && slices.Equal(anyStrings(e["args"]), []string{"mcp", "run", code})
	}
	w.run(r.envState(t), direct, yes)
	if !runs("test-db") {
		t.Fatalf("bound to dev, the server is started through rgd mcp run: %v", w.servers())
	}

	r.env("shop-test", resource.TierTest)
	p, _ := w.run(r.envState(t), direct, yes)
	got := w.servers()
	if !runs("dev-db") || !runs("notes") || len(got) != 2 {
		t.Errorf("entries: %v; want rgd mcp run for dev-db and notes only", got)
	}
	skill := w.read("~/.fakecode/skills/" + brand.Prefix + "test-db/SKILL.md")
	if !strings.Contains(skill, "- query\n") || strings.Contains(skill, "list") || strings.Contains(skill, "execute") {
		t.Errorf("the test database's skill lists other tools than the ones the AI is given:\n%s", skill)
	}
	for _, code := range []string{"dev-db", "notes", "stage-db", "lost-db"} {
		if w.exists("~/.fakecode/skills/" + brand.Prefix + code) {
			t.Errorf("%s was delivered as a skill", code)
		}
	}
	tl := toolOf(t, p, "fakecode")
	if !slices.Equal(tl.Degraded, []Degraded{{Resource: resource.Ref{Kind: resource.KindMCP, Code: "test-db"}, Note: NoteEnvOnDemand}}) {
		t.Errorf("degraded: %+v", tl.Degraded)
	}
	if len(tl.BehindEntry) != 0 || len(tl.Skips) != 0 || len(tl.Held) != 0 {
		t.Errorf("behind the entry %v, skips %+v, held %v", tl.BehindEntry, tl.Skips, tl.Held)
	}
	var hidden []string
	for _, h := range p.Hidden {
		hidden = append(hidden, h.Resource.Code+"/"+h.Tool+" "+string(h.Reason))
	}
	if want := []string{"lost-db/ tier", "stage-db/ tier", "test-db/list unmarked", "test-db/execute writes"}; !slices.Equal(hidden, want) {
		t.Errorf("hidden %v, want %v", hidden, want)
	}
}

// A revert of the map, or of the single entry, says which of the two virtual resources it is,
// although they share a name.
func TestRevertsOfTheVirtualResources(t *testing.T) {
	tree := revertItem(manifest.Entry{Resource: brand.MCPEntry, Op: manifest.OpTree}, executor.Observed{}, nil)
	key := revertItem(manifest.Entry{Resource: brand.MCPEntry, Op: manifest.OpKey}, executor.Observed{}, nil)
	if tree.Resource != envmap.Resource || key.Resource != SingleEntry {
		t.Errorf("tree %v, key %v", tree.Resource, key.Resource)
	}
}

// The same bytes for every tool: rendering does not depend on the tool.
func TestEnvMapIsTheSameForEveryTool(t *testing.T) {
	w := newWorld(t, fakeCode(), thirdAI())
	p := w.plan(shopRepo().envState(t), Options{})
	var trees [][]adapter.File
	for _, it := range mapItems(p) {
		tree, ok := it.Op.(adapter.WriteTree)
		if !ok {
			t.Fatalf("%s: %T", it.Tool, it.Op)
		}
		trees = append(trees, tree.Files)
	}
	if len(trees) != 2 || !slices.EqualFunc(trees[0], trees[1], func(a, b adapter.File) bool { return a.Path == b.Path && bytes.Equal(a.Data, b.Data) }) {
		t.Errorf("the tools get different maps")
	}
}

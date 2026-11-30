// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package catalog_test

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"

	extcheck "github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
	"github.com/code2rich/rigdepot/internal/server/access"
	"github.com/code2rich/rigdepot/internal/server/catalog"
	"github.com/code2rich/rigdepot/internal/server/catalog/catalogtest"
)

// envFiles is a repository with two environments of product shop, a server, a database of each
// environment and the MCP server that is the channel of the shop test database.
func envFiles() map[string]string {
	return map[string]string{
		"envs/shop-test.yaml":            "meta: {name: Shop test, scope: shop}\ntier: test\n",
		"envs/pay-test.yaml":             "meta: {name: Payments test, scope: shop}\ntier: test\n",
		"servers/shop-test-app.yaml":     "meta: {name: Shop test app, scope: shop}\nenv: shop-test\nhost: app01.shop-test.example.com\n",
		"databases/shop-test-mysql.yaml": "meta: {name: Shop test database, scope: shop}\nenv: shop-test\nengine: mysql\n",
		"databases/pay-test-pg.yaml":     "meta: {name: Payments test database, scope: shop}\nenv: pay-test\nengine: postgres\n",
		"mcp/shop-db.yaml":               "meta: {name: Shop test database (queries), when: Querying, scope: shop}\nenv: shop-test\ndatabase: shop-test-mysql\nserver: {type: stdio}\n",
	}
}

// publishAll publishes the drafts of the codes.
func (f *fixture) publishAll(svc *catalog.Service, codes ...string) {
	f.t.Helper()
	ctx := context.Background()
	for _, code := range codes {
		d, err := svc.Draft(ctx, f.as("admin"), code)
		if err != nil {
			f.t.Fatalf("draft of %s: %v", code, err)
		}
		if _, _, err := svc.Publish(ctx, f.as("admin"), code, d.ETag(), ""); err != nil {
			f.t.Fatalf("publish %s: %v", code, err)
		}
	}
}

var envCodes = []string{"shop-test", "pay-test", "shop-test-app", "shop-test-mysql", "pay-test-pg", "shop-db"}

// An import keeps each environment's, server's and database's map entry, and what an MCP server
// is bound to, with the draft, the version and the resource.
func TestImportKeepsTheEnvironmentMap(t *testing.T) {
	f := newSQLite(t)
	ctx := context.Background()
	if res := f.importRepo(envFiles(), "c1"); len(res.Failed) > 0 || len(res.Imported) != len(envCodes) {
		t.Fatalf("import: %+v", res)
	}
	d, _ := f.svc.Draft(ctx, f.as("admin"), "shop-test")
	if m := d.Meta.Map; m == nil || m.Env == nil || m.Env.Tier != resource.TierTest || m.Code != "shop-test" {
		t.Errorf("environment's draft: %+v", d.Meta.Map)
	}
	d, _ = f.svc.Draft(ctx, f.as("admin"), "shop-db")
	if d.Meta.Map != nil || d.Meta.Env != "shop-test" || d.Meta.Database != "shop-test-mysql" {
		t.Errorf("MCP server's draft: %+v", d.Meta)
	}
	f.publishAll(f.svc, envCodes...)
	r, _ := f.svc.Get(ctx, f.as("admin"), "shop-test-mysql")
	if m := r.Meta.Map; m == nil || m.Database == nil || m.Database.Env != "shop-test" || m.Database.Engine != "mysql" {
		t.Errorf("published database: %+v", r.Meta.Map)
	}
	v, err := f.svc.Version(ctx, f.as("admin"), "shop-test-app", 1)
	if err != nil || v.Meta.Map == nil || v.Meta.Map.Server == nil || v.Meta.Map.Server.Host != "app01.shop-test.example.com" {
		t.Errorf("version 1 of the server: %v %+v", err, v.Meta.Map)
	}
	tiers, err := f.svc.EnvTiers(ctx)
	if err != nil || len(tiers) != 2 || tiers["shop-test"] != resource.TierTest || tiers["pay-test"] != resource.TierTest {
		t.Errorf("tiers: %v %v", err, tiers)
	}
}

func fieldCodes(err error) []string {
	var e *catalog.Error
	if !errors.As(err, &e) {
		return nil
	}
	var out []string
	for _, f := range e.Fields {
		out = append(out, f.Code)
	}
	return out
}

// A resource registered on the web refers to published resources, as one in a repository refers
// to the others of its repository; an MCP server's database belongs to its environment.
func TestARegistrationRefersToPublishedResources(t *testing.T) {
	f := newSQLite(t)
	ctx := context.Background()
	meta := resource.Meta{Name: "Shop test app 2", Scope: "shop"}
	server := map[string]any{"env": "shop-test", "host": "app02.shop-test.example.com"}

	_, err := f.svc.PutDefinition(ctx, f.as("owner"), "shop-test-app2", "server", meta, server, nil)
	mustErr(t, err, catalog.ErrInvalid)
	if got := fieldCodes(err); !slices.Equal(got, []string{repoformat.CodeUndefinedRef}) {
		t.Errorf("no such environment: %v", err)
	}
	f.importRepo(envFiles(), "c1")
	_, err = f.svc.PutDefinition(ctx, f.as("owner"), "shop-test-app2", "server", meta, server, nil)
	mustErr(t, err, catalog.ErrInvalid) // a draft is not published
	f.publishAll(f.svc, envCodes...)
	res, err := f.svc.PutDefinition(ctx, f.as("owner"), "shop-test-app2", "server", meta, server, nil)
	if err != nil || !res.Created || res.Draft.Meta.Map == nil || res.Draft.Meta.Map.Server.Env != "shop-test" {
		t.Fatalf("with the environment published: %v %+v", err, res)
	}
	if !slices.Equal(res.Draft.Meta.References, []string{"shop-test"}) {
		t.Errorf("references: %v", res.Draft.Meta.References)
	}

	mcp := func(env, db string) map[string]any {
		return map[string]any{"env": env, "database": db, "server": map[string]any{"type": "stdio"}}
	}
	mm := resource.Meta{Name: "Queries", When: "Querying", Scope: "shop"}
	for _, c := range []struct{ env, db, why string }{
		{"shop-test", "pay-test-pg", "belongs to the environment"},
		{"shop-test-app", "", "is not an environment"},
		{"shop-test", "shop-test-app", "is not a database"},
		{"shop-test", "shop-test-reports", "not a published resource"},
	} {
		_, err := f.svc.PutDefinition(ctx, f.as("owner"), "queries", "mcp", mm, mcp(c.env, c.db), nil)
		var e *catalog.Error
		if !errors.As(err, &e) || e.Code != catalog.ErrInvalid.Code || len(e.Fields) != 1 || !strings.Contains(e.Fields[0].Detail, c.why) {
			t.Errorf("env %s, database %s: %v %+v", c.env, c.db, err, e)
		}
	}
	if res, err := f.svc.PutDefinition(ctx, f.as("owner"), "queries", "mcp", mm, mcp("shop-test", "shop-test-mysql"), nil); err != nil || res.Draft.Meta.Database != "shop-test-mysql" {
		t.Errorf("bound to its own environment's database: %v %+v", err, res.Draft.Meta)
	}
	_, err = f.svc.PutDefinition(ctx, f.as("owner"), "loop", "server", meta, map[string]any{"env": "shop-test", "host": "h.example.com", "via": "loop"}, nil)
	mustErr(t, err, catalog.ErrInvalid) // refers to itself

	// Any kind that refers to others is held to the same: a workflow on the web may use a
	// published skill.
	f.importRepo(merge(envFiles(), skill("unit-testing", "Steps.\n", "")), "c2")
	f.publishAll(f.svc, "unit-testing")
	wf := map[string]any{"steps": []any{map[string]any{"use": "unit-testing"}}}
	if _, err := f.svc.PutDefinition(ctx, f.as("admin"), "ship", "workflow", resource.Meta{Name: "Ship", When: "Shipping"}, wf, nil); err != nil {
		t.Errorf("a workflow using a published skill: %v", err)
	}
	wf = map[string]any{"steps": []any{map[string]any{"use": "unit-testing"}, map[string]any{"use": "release-notes"}}}
	_, err = f.svc.PutDefinition(ctx, f.as("admin"), "ship", "workflow", resource.Meta{Name: "Ship", When: "Shipping"}, wf, nil)
	var e *catalog.Error
	if !errors.As(err, &e) || len(e.Fields) != 1 || e.Fields[0].Field != "steps[1].use" || e.Fields[0].Code != repoformat.CodeUndefinedRef {
		t.Errorf("a workflow using a skill nobody published: %v %+v", err, e)
	}
}

// A personal environment is a dev one: the "me" scope only takes an environment of tier dev, and
// servers and databases of one.
func TestPersonalEnvironmentsAreDev(t *testing.T) {
	f := newSQLite(t)
	ctx := context.Background()
	f.importRepo(envFiles(), "c1")
	f.publishAll(f.svc, envCodes...)
	me := resource.Meta{Name: "My VM", Scope: resource.ScopeMe}

	_, err := f.svc.PutDefinition(ctx, f.as("member"), "my-vm", "env", me, map[string]any{"tier": "test"}, nil)
	mustErr(t, err, catalog.ErrPersonalEnvNotDev)
	res, err := f.svc.PutDefinition(ctx, f.as("member"), "my-vm", "env", me, map[string]any{"tier": "dev"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := f.svc.Get(ctx, f.as("member"), "my-vm")
	if r.Scope != resource.ScopeMe {
		t.Errorf("scope: %s", r.Scope)
	}
	// It stays personal whatever the metadata says later, and so stays dev.
	etag := res.Draft.ETag()
	_, err = f.svc.PutDefinition(ctx, f.as("member"), "my-vm", "env", resource.Meta{Name: "My VM"}, map[string]any{"tier": "staging"}, &etag)
	mustErr(t, err, catalog.ErrPersonalEnvNotDev)
	d, _ := f.svc.Draft(ctx, f.as("member"), "my-vm")
	if _, _, err := f.svc.Publish(ctx, f.as("member"), "my-vm", d.ETag(), ""); err != nil {
		t.Fatal(err)
	}

	box := resource.Meta{Name: "My box", Scope: resource.ScopeMe}
	_, err = f.svc.PutDefinition(ctx, f.as("member"), "my-box", "server", box, map[string]any{"env": "shop-test", "host": "box.example.com"}, nil)
	mustErr(t, err, catalog.ErrPersonalEnvNotDev)
	var e *catalog.Error
	if errors.As(err, &e); e.Params["env"] != "shop-test" || e.Params["tier"] != "test" {
		t.Errorf("params: %+v", e.Params)
	}
	if _, err := f.svc.PutDefinition(ctx, f.as("member"), "my-box", "server", box, map[string]any{"env": "my-vm", "host": "box.example.com"}, nil); err != nil {
		t.Errorf("a server of my dev environment: %v", err)
	}
	_, err = f.svc.PutDefinition(ctx, f.as("member"), "my-db", "database", box, map[string]any{"env": "pay-test", "engine": "sqlite"}, nil)
	mustErr(t, err, catalog.ErrPersonalEnvNotDev)
	// Outside "me", any tier.
	if _, err := f.svc.PutDefinition(ctx, f.as("owner"), "shop-staging", "env", resource.Meta{Name: "Shop staging", Scope: "shop"}, map[string]any{"tier": "staging"}, nil); err != nil {
		t.Errorf("a product's staging environment: %v", err)
	}
}

// spy records what the rules were given for MCP servers.
type spy struct {
	mu  sync.Mutex
	got []extcheck.Input
}

func (*spy) ID() string                  { return "spy" }
func (*spy) Severity() extcheck.Severity { return extcheck.Advisory }
func (*spy) Applies(kind string) bool    { return kind == resource.KindMCP }
func (s *spy) Check(_ context.Context, in extcheck.Input) ([]extcheck.Finding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, in)
	return nil, nil
}

func (s *spy) last() extcheck.Input {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got[len(s.got)-1]
}

// envCreds stands in for builtin/checks/envcreds: a literal password of an environment, and a
// shared secret used by an MCP server that is not bound to an environment.
type envCreds struct{}

func (envCreds) ID() string                  { return "envcreds" }
func (envCreds) Severity() extcheck.Severity { return extcheck.MustFix }
func (envCreds) Applies(string) bool         { return true }
func (envCreds) Check(_ context.Context, in extcheck.Input) ([]extcheck.Finding, error) {
	data := readAll(in.Files)
	var out []extcheck.Finding
	if strings.Contains(data, "password: hunter2") {
		out = append(out, extcheck.Finding{Rule: "envcreds", Severity: extcheck.MustFix, File: in.Ref.Code + ".yaml", Line: 1, Message: "check.envcreds.literal"})
	}
	for _, name := range in.Repo.SharedSecrets {
		if in.Ref.Kind == resource.KindMCP && !strings.Contains(data, "\nenv:") && strings.Contains(data, "${secret:"+name+"}") {
			out = append(out, extcheck.Finding{Rule: "envcreds", Severity: extcheck.MustFix, File: in.Ref.Code + ".yaml", Line: 1, Message: "check.envcreds.shared_unbound"})
		}
	}
	return out, nil
}

func readAll(fsys fs.FS) string {
	var b strings.Builder
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := fs.ReadFile(fsys, p)
			b.Write(data)
		}
		return err
	})
	return b.String()
}

// A resource registered on the web is checked with the published resources' map entries as its
// peers and the secrets the server knows to be shared as its repository's; a literal password
// of an environment is refused, a shared secret in the wrong place is a finding.
func TestARegistrationIsCheckedWithTheMapAndTheSharedSecrets(t *testing.T) {
	f := newSQLite(t)
	ctx := context.Background()
	s := &spy{}
	svc, err := catalog.New(f.db, f.acc, catalog.Options{Auditor: f.log, Kinds: catalogtest.Kinds(),
		Rules: extcheck.Ruleset{Version: 1, Rules: append(catalogtest.Rules().Rules, s, envCreds{})},
		SharedSecrets: func(context.Context) ([]string, error) {
			return []string{"SHOP_DB_RO", "JIRA_TOKEN", "SHOP_DB_RO"}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	files := envFiles()
	files["rigdepot.yaml"] = config + "  SHOP_DB_RO: {label: Shop test database, shared: true}\n"
	if _, err := svc.ImportRepo(ctx, access.System, catalog.ImportSource{SourceID: f.source, Commit: "c1"}, f.repo(files)); err != nil {
		t.Fatal(err)
	}
	f.publishAll(svc, envCodes...)

	def := map[string]any{"server": map[string]any{"type": "stdio", "env": map[string]any{"PASSWORD": "${secret:SHOP_DB_RO}"}}}
	res, err := svc.PutDefinition(ctx, f.as("owner"), "loose", "mcp", resource.Meta{Name: "Loose", When: "Never", Scope: "shop"}, def, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := s.last()
	if in.Repo.Known || !slices.Equal(in.Repo.SharedSecrets, []string{"JIRA_TOKEN", "SHOP_DB_RO"}) {
		t.Errorf("repository: %+v", in.Repo)
	}
	i := slices.IndexFunc(in.Peers, func(p extcheck.Peer) bool { return p.Ref.Code == "shop-test" })
	if i < 0 || in.Peers[i].Map == nil || in.Peers[i].Map.Env.Tier != resource.TierTest {
		t.Errorf("peers: %+v", in.Peers)
	}
	if c := res.Draft.Checks.Counts(); c.Blocking != 1 || !slices.ContainsFunc(res.Draft.Checks.Findings, func(f catalog.Finding) bool {
		return f.Message == "check.envcreds.shared_unbound"
	}) {
		t.Errorf("an unbound server using a shared secret: %+v", res.Draft.Checks.Findings)
	}

	env := map[string]any{"tier": "test", "accounts": []any{map[string]any{"name": "Admin", "user": "admin", "password": "hunter2"}}}
	_, err = svc.PutDefinition(ctx, f.as("owner"), "shop-uat", "env", resource.Meta{Name: "Shop UAT", Scope: "shop"}, env, nil)
	mustErr(t, err, catalog.ErrPlaintextSecret)
	if _, err := svc.Get(ctx, f.as("admin"), "shop-uat"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("a literal password was stored: %v", err)
	}
}

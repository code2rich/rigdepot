// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
	"github.com/code2rich/rigdepot/internal/server/access"
	"github.com/code2rich/rigdepot/internal/server/audit"
	"github.com/code2rich/rigdepot/internal/server/catalog"
	"github.com/code2rich/rigdepot/internal/server/dbx"
	"github.com/code2rich/rigdepot/internal/server/dbx/dbxtest"
	"github.com/code2rich/rigdepot/internal/server/delivery"
	"github.com/code2rich/rigdepot/internal/server/migrations"
)

// accessAuditor puts access's entries into the audit log, as the server's assembly does.
type accessAuditor struct{ log *audit.Log }

func (a accessAuditor) Append(ctx context.Context, tx *dbx.Tx, e access.AuditEntry) error {
	_, err := a.log.Append(ctx, tx, audit.Entry{Actor: audit.Actor{UserID: e.Actor.UserID, Origin: audit.Origin(e.Actor.Origin)},
		Action: string(e.Action), Object: audit.Object{Kind: e.ObjectKind, ID: e.ObjectID, Label: e.ObjectLabel}, Change: e.Change,
		Result: audit.Result(e.Result), Reason: e.Reason})
	return err
}

// TestExampleEnvironmentsOnTheServer imports the example repository into the catalog with the
// program's own kinds and rules (builtin/all, as this program links them): its environments,
// servers and databases get versions like every other resource, each member's map holds their
// products' environments only, and a resource registered on the web is checked with the
// published map entries and the repository's shared secrets, as it would be in the repository.
func TestExampleEnvironmentsOnTheServer(t *testing.T) {
	ctx := context.Background()
	db := dbxtest.Open(t, dbxtest.SQLiteURL(t))
	if _, err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	log, err := audit.New(db, make([]byte, audit.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	acc := access.New(db, access.Options{Auditor: accessAuditor{log}})
	users := map[string]access.User{}
	for _, name := range []string{"admin", "shopper", "payer"} {
		err := db.InTx(ctx, func(tx *dbx.Tx) error {
			u, err := acc.CreateUser(ctx, tx, access.System, access.NewUser{Username: name, DisplayName: name, Email: name + "@example.com",
				Status: access.StatusActive, Admin: name == "admin"})
			users[name] = u
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	as := func(name string) access.Actor { return access.Actor{UserID: users[name].ID, Origin: access.OriginWeb} }
	for product, member := range map[string]string{"shop": "shopper", "pay": "payer"} {
		if _, err := acc.CreateProduct(ctx, access.System, access.NewProduct{Code: product, Name: product, Owners: []string{users[member].ID}}); err != nil {
			t.Fatal(err)
		}
	}
	source := dbx.NewID()
	if _, err := db.ExecContext(ctx, `INSERT INTO sources (id, name, url, created_at, updated_at) VALUES (?, 'examples', 'https://git.example.com/r.git', 1, 1)`, source); err != nil {
		t.Fatal(err)
	}
	var shared []string // what the secrets domain records at import
	cat, err := catalog.New(db, acc, catalog.Options{Auditor: log,
		DefineSecrets: func(_ context.Context, defs map[string]repoformat.Secret) error {
			for name, d := range defs {
				if d.Shared {
					shared = append(shared, name)
				}
			}
			return nil
		},
		SharedSecrets: func(context.Context) ([]string, error) { return shared, nil }})
	if err != nil {
		t.Fatal(err)
	}

	repo, err := repoformat.Read(os.DirFS(filepath.Join("..", "..", "examples", "resources")), repoformat.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.Failed) > 0 {
		t.Fatalf("the example repository has failures: %+v", repo.Failed)
	}
	res, err := cat.ImportRepo(ctx, access.System, catalog.ImportSource{SourceID: source, Commit: "c1"}, repo)
	if err != nil || len(res.Failed) > 0 {
		t.Fatalf("import: %v %+v", err, res.Failed)
	}
	counts := map[string]int{}
	for _, r := range repo.Resources {
		d, err := cat.Draft(ctx, as("admin"), r.Ref.Code)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := cat.Publish(ctx, as("admin"), r.Ref.Code, d.ETag(), ""); err != nil {
			t.Fatalf("publish %s: %v", r.Ref.Code, err)
		}
		got, err := cat.Get(ctx, as("admin"), r.Ref.Code)
		if err != nil || got.Version != 1 {
			t.Fatalf("%s: %v version %d", r.Ref.Code, err, got.Version)
		}
		counts[r.Ref.Kind]++
		if k := r.Ref.Kind; (k == resource.KindEnv || k == resource.KindServer || k == resource.KindDatabase) && got.Meta.Map == nil {
			t.Errorf("%s has no map entry", r.Ref.Code)
		}
	}
	for _, k := range []string{resource.KindEnv, resource.KindServer, resource.KindDatabase} {
		if counts[k] == 0 {
			t.Errorf("the example repository has no %s", k)
		}
	}

	del := delivery.New(db, acc, cat, delivery.Options{Auditor: log})
	codes := func(name string) []string {
		es, err := del.EnvMap(ctx, as(name), nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range es {
			if e.Entry.Env != nil {
				out = append(out, e.Entry.Code)
			}
		}
		return out
	}
	if got, want := codes("shopper"), []string{"shop-dev", "shop-test", "shop-staging"}; !slices.Equal(got, want) {
		t.Errorf("a shop member's environments: %v, want %v", got, want)
	}
	if got, want := codes("payer"), []string{"pay-test"}; !slices.Equal(got, want) {
		t.Errorf("a pay member's environments: %v, want %v", got, want)
	}

	// Registered on the web, checked as in the repository: an MCP server that uses a shared
	// secret without being bound to an environment (envcreds), a staging server the AI could
	// run commands on (envtier, which needs the environment's tier from its map entry).
	loose := map[string]any{"server": map[string]any{"type": "stdio", "command": "mysql-mcp",
		"env": map[string]any{"MYSQL_PASSWORD": "${secret:SHOP_TEST_DB_RO}"}}}
	d, err := cat.PutDefinition(ctx, as("shopper"), "loose-db", "mcp", resource.Meta{Name: "Loose", When: "Never", Scope: "shop"}, loose, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !blocks(d.Draft, "envcreds", "check.envcreds.shared_unbound") {
		t.Errorf("an unbound MCP server with a shared secret: %+v", d.Draft.Checks.Findings)
	}
	exec := map[string]any{"env": "shop-staging", "host": "app02.shop-staging.example.com", "access": map[string]any{"level": "exec"}}
	d, err = cat.PutDefinition(ctx, as("shopper"), "shop-staging-app2", "server", resource.Meta{Name: "Staging 2", Scope: "shop"}, exec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !blocks(d.Draft, "envtier", "") {
		t.Errorf("a staging server at exec: %+v", d.Draft.Checks.Findings)
	}
	// A literal password is never stored.
	literal := map[string]any{"tier": "test", "accounts": []any{map[string]any{"name": "Admin", "user": "admin", "password": "hunter2-hunter2"}}}
	if _, err := cat.PutDefinition(ctx, as("shopper"), "shop-uat", "env", resource.Meta{Name: "UAT", Scope: "shop"}, literal, nil); !errors.Is(err, catalog.ErrPlaintextSecret) {
		t.Errorf("a literal password: %v", err)
	}
}

func blocks(d catalog.Draft, rule, message string) bool {
	return slices.ContainsFunc(d.Checks.Findings, func(f catalog.Finding) bool {
		return f.Rule == rule && f.Blocks() && (message == "" || f.Message == message)
	})
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package repodir

import (
	"errors"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	extcheck "github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/check"
	"github.com/code2rich/rigdepot/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestLoad(t *testing.T) {
	got, err := Load(os.DirFS("testdata/repo"))
	if err != nil {
		t.Fatal(err)
	}
	repo := extcheck.Repo{Known: true} // testdata/repo has a rigdepot.yaml, without requires
	want := []check.Resource{
		{Ref: resource.Ref{Kind: resource.KindMCP, Code: "bad"}, Files: map[string][]byte{"bad.yaml": []byte("not: [yaml\n")}, Repo: repo},
		{
			Ref:   resource.Ref{Kind: resource.KindMCP, Code: "jira"},
			Meta:  resource.Meta{Name: "Jira", Summary: "j"},
			Files: map[string][]byte{"jira.yaml": []byte("meta:\n  name: Jira\n  summary: j\nserver:\n  type: http\n")},
			Repo:  repo,
		},
		{
			Ref: resource.Ref{Kind: resource.KindSkill, Code: "broken-meta"},
			Files: map[string][]byte{
				"SKILL.md":  []byte("---\nname: broken-meta\n---\n"),
				"meta.yaml": []byte("name: [unclosed\n"),
			},
			Repo: repo,
		},
		{
			Ref:  resource.Ref{Kind: resource.KindSkill, Code: "unit-testing"},
			Meta: resource.Meta{Name: "单元测试", Summary: "s", Stages: []string{"test"}, Policy: resource.PolicyRecommended},
			Files: map[string][]byte{
				"SKILL.md":       []byte("---\nname: unit-testing\ndescription: d\n---\n"),
				"meta.yaml":      []byte("name: 单元测试\nsummary: s\nstages: [test]\npolicy: recommended\nx-team: qa\n"),
				"scripts/run.sh": []byte("echo\n"),
			},
			Repo: repo,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load =\n%+v\nwant\n%+v", got, want)
	}
}

// The samples of the environment rules are repositories with environments, servers and
// databases: single files with a meta key, like an MCP server.
func TestLoadEnvironments(t *testing.T) {
	fsys := fstest.MapFS{
		"envs/shop-test.yaml":         {Data: []byte("meta:\n  name: Shop test\ntier: test\n")},
		"servers/shop-test-app.yaml":  {Data: []byte("meta:\n  name: App\nenv: shop-test\n")},
		"databases/shop-test-db.yaml": {Data: []byte("meta:\n  name: DB\nenv: shop-test\n")},
	}
	got, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, r := range got {
		refs = append(refs, r.Ref.String()+" "+r.Meta.Name)
	}
	want := []string{"database/shop-test-db DB", "env/shop-test Shop test", "server/shop-test-app App"}
	if !slices.Equal(refs, want) {
		t.Errorf("Load = %v, want %v", refs, want)
	}
	for _, r := range got {
		if r.Repo.Known {
			t.Errorf("%s: a sample without rigdepot.yaml is checked as if on its own, but Repo = %+v", r.Ref, r.Repo)
		}
	}
}

// The environment rules read the tier and hosts of their peers from Peer.Map; a sample gets the
// entries from the files, as a program gets them from the kinds.
func TestLoadMapEntries(t *testing.T) {
	fsys := fstest.MapFS{
		"rigdepot.yaml": {Data: []byte("schema: 1\nrequires:\n  rgd: \">=0.2.0\"\n")},
		"envs/shop-prod.yaml": {Data: []byte("meta:\n  name: Shop\ntier: prod\n" +
			"urls:\n  - {name: Admin, url: https://admin.shop.example.com/}\ndepends:\n  - {env: pay-prod, note: pay}\n")},
		"servers/shop-app.yaml": {Data: []byte("meta:\n  name: App\nenv: shop-prod\nhost: app01.shop.example.com\nvia: jump\n" +
			"login: {method: ssh-key, user: deploy}\naccess: {level: read}\n")},
		"databases/shop-db.yaml": {Data: []byte("meta:\n  name: DB\nenv: shop-prod\nengine: mysql\nhost: db.shop.example.com\nport: 3306\n" +
			"database: shop\naccounts:\n  read: {user: ai_ro}\n  write: {user: app, ai: false}\naccess: {level: none}\n")},
		"mcp/jira.yaml":    {Data: []byte("meta:\n  name: Jira\n")},
		"envs/broken.yaml": {Data: []byte("tier: [\n")},
	}
	got, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]*kind.MapEntry{}
	for _, r := range got {
		entries[r.Ref.Code] = r.Map
		if want := (extcheck.Repo{Known: true, RequiresRGD: ">=0.2.0"}); !reflect.DeepEqual(r.Repo, want) {
			t.Errorf("%s: Repo = %+v, want %+v", r.Ref, r.Repo, want)
		}
	}
	wantEntries := map[string]*kind.MapEntry{
		"shop-prod": {Kind: resource.KindEnv, Code: "shop-prod", Name: "Shop", Env: &kind.EnvEntry{
			Tier:    resource.TierProd,
			URLs:    []kind.MapLink{{Name: "Admin", URL: "https://admin.shop.example.com/"}},
			Depends: []kind.EnvDepend{{Env: "pay-prod", Note: "pay"}},
		}},
		"shop-app": {Kind: resource.KindServer, Code: "shop-app", Name: "App", Server: &kind.ServerEntry{
			Env: "shop-prod", Host: "app01.shop.example.com", Via: "jump",
			Login:  kind.ServerLogin{Method: kind.LoginSSHKey, User: "deploy"},
			Access: kind.ServerAccess{Level: kind.LevelRead},
		}},
		"shop-db": {Kind: resource.KindDatabase, Code: "shop-db", Name: "DB", Database: &kind.DatabaseEntry{
			Env: "shop-prod", Engine: kind.EngineMySQL, Host: "db.shop.example.com", Port: 3306, Database: "shop",
			Read: &kind.DatabaseAccount{User: "ai_ro"}, Write: &kind.DatabaseAccount{User: "app", NoAI: true},
			Access: kind.DatabaseAccess{Level: kind.LevelNone},
		}},
		"jira":   nil, // not part of the environment map
		"broken": nil, // not YAML: the structure rule's to report
	}
	if !reflect.DeepEqual(entries, wantEntries) {
		for code, e := range entries {
			if !reflect.DeepEqual(e, wantEntries[code]) {
				t.Errorf("%s: Map = %+v, want %+v", code, e, wantEntries[code])
			}
		}
	}
}

// A sample's rigdepot.yaml gives every resource its shared secrets, sorted.
func TestLoadReadsTheSharedSecrets(t *testing.T) {
	fsys := fstest.MapFS{
		"rigdepot.yaml":    {Data: []byte("schema: 1\nsecrets:\n  DB_RO: {shared: true}\n  MINE: {label: x}\n  A_RO: {shared: true}\n")},
		"mcp/shop-db.yaml": {Data: []byte("meta:\n  name: DB\n")},
	}
	got, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !slices.Equal(got[0].Repo.SharedSecrets, []string{"A_RO", "DB_RO"}) {
		t.Errorf("Load = %+v", got)
	}
}

type failing struct{}

func (failing) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

func TestLoadUnreadableIsAnError(t *testing.T) {
	if _, err := Load(failing{}); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Load on an unreadable directory: %v", err)
	}
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package desired

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/apiclient"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/bundle"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// envKind stands in for builtin/kinds/env: envs/<code>/ with a tier.txt, a map entry.
type envKind struct{}

type envSpec struct {
	code string
	tier resource.Tier
}

func (s envSpec) MapEntry() kind.MapEntry {
	return kind.MapEntry{Kind: resource.KindEnv, Code: s.code, Env: &kind.EnvEntry{Tier: s.tier}}
}

func (envKind) ID() string          { return resource.KindEnv }
func (envKind) Layout() kind.Layout { return kind.Layout{Dir: "envs"} }
func (envKind) Schema() []byte      { return nil }
func (envKind) Forms() []kind.Form  { return nil }
func (envKind) Parse(ref resource.Ref, files fs.FS) (kind.Spec, error) {
	tier, err := fs.ReadFile(files, "tier.txt")
	return envSpec{code: ref.Code, tier: resource.Tier(strings.TrimSpace(string(tier)))}, err
}

// The tiers of every environment the repository holds, delivered or not, and the repository's
// language, which the environment map is written in.
func TestFromRepoKnowsEveryEnvironmentsTier(t *testing.T) {
	files := map[string]string{
		brand.RepoConfig:           "schema: 1\nlocale: zh-CN\n",
		"envs/shop-test/tier.txt":  "test\n",
		"envs/shop-test/meta.yaml": "name: 商城测试\n",
		"envs/shop-prod/tier.txt":  "prod\n",
		"envs/shop-prod/meta.yaml": "name: 商城生产\npolicy: optional\n",
		"skills/unit/SKILL.md":     "---\nname: unit\ndescription: x\n---\n",
		"skills/unit/meta.yaml":    "name: unit\n",
	}
	r := kind.NewRegistry()
	r.Register(skillKind{})
	r.Register(envKind{})
	repo, err := repoformat.Read(mapFS(files), repoformat.Options{Kinds: r})
	if err != nil {
		t.Fatal(err)
	}
	st := FromRepo(repo, Source{Type: SourceRepo}, Filter{})
	if _, ok := st.Lookup("shop-prod"); ok {
		t.Fatal("an optional environment nobody enabled was delivered")
	}
	want := map[string]resource.Tier{"shop-test": resource.TierTest, "shop-prod": resource.TierProd}
	if !maps.Equal(st.Tiers, want) {
		t.Errorf("tiers %v, want %v", st.Tiers, want)
	}
	if st.Tier("shop-prod") != resource.TierProd || st.Tier("nowhere") != "" {
		t.Errorf("Tier: %q %q", st.Tier("shop-prod"), st.Tier("nowhere"))
	}
	if st.Locale != "zh-CN" {
		t.Errorf("locale %q", st.Locale)
	}
	if st.Unset != nil {
		t.Errorf("a repository cannot tell which secrets are set, yet Unset is %v", st.Unset)
	}
}

// From the server: the tiers of the environments it delivers, and the secrets it says the person
// has not set.
func TestFromServerKnowsTiersAndUnsetSecrets(t *testing.T) {
	f := newFakeServer(t)
	f.publish(t, "unit-testing", 1, "Steps.\n")
	files := fstest.MapFS{"tier.txt": {Data: []byte("staging\n")}}
	packed, err := bundle.Pack(files)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := bundle.Digest(files)
	if err != nil {
		t.Fatal(err)
	}
	f.bundles[packed.Address] = packed.Data
	f.doc.Resources = append(f.doc.Resources, apiclient.DesiredResource{Code: "shop-staging", Kind: resource.KindEnv, Version: 2,
		Digest: string(digest), Bundle: packed.Address, Size: len(packed.Data), Reason: "policy", Meta: apiclient.ResourceMeta{Name: "预发"}})
	f.doc.Secrets = []apiclient.DesiredSecret{{Name: "SHOP_DB_RO", Configured: false}, {Name: "JIRA_TOKEN", Configured: true}, {Name: "A_TOKEN", Configured: false}}
	r := kind.NewRegistry()
	r.Register(skillKind{})
	r.Register(envKind{})

	st, err := FromServer(context.Background(), f.client(t), ServerOptions{URL: f.srv.URL, Data: dataDir(t), Kinds: r})
	if err != nil {
		t.Fatal(err)
	}
	if st.Tier("shop-staging") != resource.TierStaging || len(st.Tiers) != 1 {
		t.Errorf("tiers %v", st.Tiers)
	}
	if !slices.Equal(st.Unset, []string{"A_TOKEN", "SHOP_DB_RO"}) {
		t.Errorf("unset %v", st.Unset)
	}

	f.doc.Secrets = []apiclient.DesiredSecret{{Name: "JIRA_TOKEN", Configured: true}}
	f.etag = `"d-2"`
	st, err = FromServer(context.Background(), f.client(t), ServerOptions{URL: f.srv.URL, Data: dataDir(t), Kinds: r})
	if err != nil {
		t.Fatal(err)
	}
	if st.Unset == nil || len(st.Unset) != 0 {
		t.Errorf("every secret set: Unset is %#v, want empty but known", st.Unset)
	}
}

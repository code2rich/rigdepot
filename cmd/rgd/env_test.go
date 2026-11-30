// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package main

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// The program reads envs/ with the environment kind. An environment that depends on one the
// repository does not have fails, and so does one that depends on it; the others are read and
// give their map entries.
func TestProgramReadsEnvironments(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s), Mode: 0o644} }
	repo, err := repoformat.Read(fstest.MapFS{
		brand.RepoConfig: file("schema: 1\nsecrets:\n  PAY_TEST_ADMIN:\n    label: 支付测试管理员口令\n    howto: 找维护人\n"),
		"envs/pay-test.yaml": file("meta: {name: 支付测试}\ntier: test\naccounts:\n" +
			"  - {name: 管理员, user: admin, password: \"${secret:PAY_TEST_ADMIN}\"}\n"),
		"envs/shop-test.yaml":    file("meta: {name: 商城测试}\ntier: test\ndepends:\n  - {env: pay-test}\n"),
		"envs/shop-staging.yaml": file("meta: {name: 商城预发}\ntier: staging\ndepends:\n  - {env: pay-staging}\n"),
		"envs/shop-prod.yaml":    file("meta: {name: 商城生产}\ntier: prod\ndepends:\n  - {env: shop-staging}\n"),
	}, repoformat.Options{})
	if err != nil {
		t.Fatal(err)
	}

	var read []string
	for _, res := range repo.Resources {
		read = append(read, res.Ref.String())
		if _, ok := res.Spec.(kind.Mapper); !ok {
			t.Errorf("%v is not an entry of the environment map", res.Ref)
		}
	}
	if want := []string{"env/pay-test", "env/shop-test"}; !slices.Equal(read, want) {
		t.Errorf("read %v, want %v", read, want)
	}
	failed := map[string]string{}
	for _, f := range repo.Failed {
		var msgs []string
		for _, is := range f.Issues {
			msgs = append(msgs, is.Message)
		}
		failed[f.Ref.Code] = strings.Join(msgs, "; ")
	}
	if !strings.Contains(failed["shop-staging"], `"pay-staging"`) || !strings.Contains(failed["shop-prod"], `"shop-staging"`) || len(failed) != 2 {
		t.Errorf("failed %v; want shop-staging for pay-staging, and shop-prod for shop-staging", failed)
	}
	for _, n := range repo.Notices {
		t.Errorf("notice: %v", n)
	}

	pay, _ := repo.Lookup("pay-test")
	if !slices.Equal(pay.Effective.Secrets, []string{"PAY_TEST_ADMIN"}) {
		t.Errorf("pay-test needs the secrets %v, want the account's password", pay.Effective.Secrets)
	}
	shop, _ := repo.Lookup("shop-test")
	e := shop.Spec.(kind.Mapper).MapEntry()
	if e.Kind != resource.KindEnv || e.Code != "shop-test" || e.Env == nil || e.Env.Tier != resource.TierTest ||
		!slices.Equal(e.Env.Depends, []kind.EnvDepend{{Env: "pay-test"}}) {
		t.Errorf("shop-test's entry: %#v", e)
	}
}

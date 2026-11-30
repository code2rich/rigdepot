// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package env

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/kind/kindtest"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { kindtest.Main(m) }

func TestKind(t *testing.T) { kindtest.Run(t, New(), "testdata") }

func parse(t *testing.T, code string) spec {
	t.Helper()
	s, err := New().Parse(resource.Ref{Kind: resource.KindEnv, Code: code}, os.DirFS("testdata/valid"))
	if err != nil {
		t.Fatal(err)
	}
	return s.(spec)
}

// parseText parses one file the way Parse is given it, without the schema in front of it: what
// Parse refuses on its own.
func parseText(text string) error {
	_, err := New().Parse(resource.Ref{Kind: resource.KindEnv, Code: "shop-test"},
		fstest.MapFS{"shop-test.yaml": {Data: []byte(text)}})
	return err
}

// The map entry is the file's description, structured; the accounts carry no password, not even
// as a reference.
func TestMapEntry(t *testing.T) {
	got := parse(t, "shop-test").MapEntry()
	want := kind.MapEntry{
		Kind: resource.KindEnv, Code: "shop-test",
		Name: "商城测试环境", Summary: "商城的集成测试环境，每天 02:00 从主干自动部署",
		Env: &kind.EnvEntry{
			Tier: resource.TierTest,
			URLs: []kind.MapLink{
				{Name: "运营后台", URL: "https://shop-test.example.com/admin"},
				{Name: "买家端", URL: "https://shop-test.example.com/"},
				{Name: "接口文档", URL: "https://shop-test.example.com/api/docs"},
			},
			Accounts: []kind.MapAccount{
				{Name: "运营管理员", User: "ops-admin"},
				{Name: "普通买家", User: "buyer-01"},
				{Name: "只读访客", User: "guest"},
			},
			Depends: []kind.EnvDepend{
				{Env: "pay-test", Note: "下单走支付测试环境"},
				{Name: "短信网关沙箱", URL: "https://sms-sandbox.example.com", Note: "验证码固定 000000"},
				{Name: "物流公司的联调环境"},
			},
			Rules: []string{
				"测试数据一律以 e2e- 开头，用完自己清理",
				"每天 02:00–02:10 重新部署，期间不可用，别把这段时间的报错当缺陷",
				"不要在服务器上手改文件，改动走流水线 merge-to-deploy",
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MapEntry:\n%#v\nwant\n%#v", got, want)
	}

	prod := parse(t, "shop-prod").MapEntry()
	if prod.Env.Tier != resource.TierProd || prod.Summary != "" || len(prod.Env.Accounts) != 0 {
		t.Errorf("shop-prod: %#v", prod.Env)
	}
}

// What a caller does to the entry it got is not the next caller's problem.
func TestMapEntryIsTheCallersOwn(t *testing.T) {
	s := parse(t, "shop-test")
	e := s.MapEntry()
	e.Env.Tier = resource.TierProd
	e.Env.URLs[0].URL = "https://elsewhere.example.com/"
	e.Env.Rules[0] = "changed"
	if again := s.MapEntry(); again.Env.Tier != resource.TierTest || again.Env.URLs[0].URL != "https://shop-test.example.com/admin" || again.Env.Rules[0] == "changed" {
		t.Errorf("changing one entry changed the next: %#v", again.Env)
	}
}

// A literal password is the check envcreds' to report; it never reaches the entry, nor does the
// password of an address.
func TestLiteralPasswordsStayOutOfTheEntry(t *testing.T) {
	s := parse(t, "local-dev")
	e := s.MapEntry()
	if got := e.Env.URLs[0].URL; got != "http://admin@localhost:8080/admin" {
		t.Errorf("the address in the entry is %q; want it without the password", got)
	}
	if got := e.Env.Accounts; !slices.Equal(got, []kind.MapAccount{{Name: "本地管理员", User: "admin"}}) {
		t.Errorf("accounts %#v", got)
	}
	if len(s.Secrets()) != 0 {
		t.Errorf("a literal password is not a secret reference: %v", s.Secrets())
	}
}

func TestReferencesAndSecrets(t *testing.T) {
	s := parse(t, "shop-test")
	if got := s.Refs(); !slices.Equal(got, []string{"pay-test"}) {
		t.Errorf("shop-test: Refs = %v", got)
	}
	if got := s.Secrets(); !slices.Equal(got, []string{"SHOP_TEST_BUYER_PASSWORD", "SHOP_TEST_OPS_PASSWORD"}) {
		t.Errorf("shop-test: Secrets = %v", got)
	}
	// Sorted, whatever order the file has them in.
	if got := parse(t, "pay-staging").Refs(); !slices.Equal(got, []string{"pay-test", "shop-test"}) {
		t.Errorf("pay-staging: Refs = %v", got)
	}
	if got := parse(t, "shop-prod").Refs(); len(got) != 0 {
		t.Errorf("shop-prod: Refs = %v", got)
	}
}

// The schema already refuses these. Parse refuses them as well: the environment map and the
// checks rely on the tier being one of the four and on a secret being only ever a whole password,
// whoever calls Parse.
func TestParseRefusesWithoutTheSchema(t *testing.T) {
	for _, c := range []struct{ name, text, field string }{
		{"made-up tier", "meta: {name: x}\ntier: uat\n", "tier"},
		{"capitalised tier", "meta: {name: x}\ntier: Prod\n", "tier"},
		{"no tier", "meta: {name: x}\n", "tier"},
		{"secret in a DSN", "meta: {name: x}\ntier: test\naccounts:\n  - {name: a, user: u, password: \"mysql://u:${secret:DB_PASSWORD}@db\"}\n", "accounts.0.password"},
		{"secret after text", "meta: {name: x}\ntier: test\naccounts:\n  - {name: a, user: u, password: \"-p${secret:DB_PASSWORD}\"}\n", "accounts.0.password"},
		{"two secrets", "meta: {name: x}\ntier: test\naccounts:\n  - {name: a, user: u, password: \"${secret:A_ONE}${secret:A_TWO}\"}\n", "accounts.0.password"},
		{"lower-case secret", "meta: {name: x}\ntier: test\naccounts:\n  - {name: a, user: u, password: \"${secret:a_one}\"}\n", "accounts.0.password"},
		{"secret in an address", "meta: {name: x}\ntier: test\nurls:\n  - {name: a, url: \"https://u:${secret:A_ONE}@h.example.com/\"}\n", "urls.0.url"},
		{"secret in a note", "meta: {name: x}\ntier: test\ndepends:\n  - {name: a, note: \"${secret:A_ONE}\"}\n", "depends.0.note"},
		{"secret through an alias", "meta: {name: x}\ntier: test\naccounts:\n  - {name: a, user: u, password: &p \"${secret:A_ONE}\"}\nrules:\n  - *p\n", "rules.0"},
		{"env and name", "meta: {name: x}\ntier: test\ndepends:\n  - {env: pay-test, name: pay}\n", "depends.0"},
		{"not a code", "meta: {name: x}\ntier: test\ndepends:\n  - {env: Pay Test}\n", "depends.0.env"},
	} {
		err := parseText(c.text)
		if err == nil || !strings.Contains(err.Error(), c.field+":") {
			t.Errorf("%s: %v; want a refusal that names %s", c.name, err, c.field)
		}
	}
	// And the right shape passes, with each tier.
	for _, tier := range resource.Tiers() {
		if err := parseText("meta: {name: x}\ntier: " + string(tier) + "\naccounts:\n  - {name: a, user: u, password: \"${secret:A_ONE}\"}\n"); err != nil {
			t.Errorf("tier %s: %v", tier, err)
		}
	}
}

// An environment is not delivered on its own: it reaches the tools through the environment map.
func TestNoForms(t *testing.T) {
	if f := New().Forms(); len(f) != 0 {
		t.Errorf("Forms = %v", f)
	}
	if l := New().Layout(); l != (kind.Layout{Dir: "envs", File: true, Ext: ".yaml"}) {
		t.Errorf("Layout = %+v", l)
	}
}

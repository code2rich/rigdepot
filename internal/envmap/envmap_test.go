// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envmap

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden")

var opt = kind.RenderOptions{Prefix: brand.Prefix, CLI: brand.CLI}

// shop is a map of three environments: a test one with a server and three databases (one
// queried through a channel, one whose channel needs a secret the person has not set, one
// without a channel), a staging one, and production. Some free text has secret references and
// an address has a password in it, by mistake: the map must carry neither.
func shop() []Entry {
	return []Entry{
		{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-prod", Name: "商城生产", Env: &kind.EnvEntry{
			Tier:     resource.TierProd,
			URLs:     []kind.MapLink{{Name: "运营后台", URL: "https://admin.shop.example.com/"}},
			Accounts: []kind.MapAccount{{Name: "巡检账号", User: "patrol"}},
			Rules:    []string{"生产的变更一律走变更流程"},
		}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "shop-prod-app01", Name: "商城生产应用服务器", Server: &kind.ServerEntry{
			Env: "shop-prod", Host: "app01.shop.example.com", OS: "linux", Role: "shop-api", Via: "shop-prod-bastion",
			Login: kind.ServerLogin{Method: kind.LoginSSHKey, User: "deploy"},
		}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "shop-prod-mysql", Name: "商城生产库", Database: &kind.DatabaseEntry{
			Env: "shop-prod", Engine: kind.EngineMySQL, Host: "mysql.shop.example.com", Port: 3306, Database: "shop",
			Read: &kind.DatabaseAccount{User: "ai_ro"},
		}}, Channels: []string{"shop-prod-db"}},
		{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-test", Name: "商城测试环境", Summary: "商城的集成测试环境，每天 02:00 从主干自动部署", Env: &kind.EnvEntry{
			Tier: resource.TierTest,
			URLs: []kind.MapLink{
				{Name: "运营后台", URL: "https://shop-test.example.com/admin"},
				{Name: "接口文档", URL: "https://ops:hunter2@shop-test.example.com/api/docs"},
			},
			Accounts: []kind.MapAccount{{Name: "运营管理员", User: "ops-admin"}},
			Depends: []kind.EnvDepend{
				{Env: "shop-staging", Note: "上线前在预发验证"},
				{Env: "pay-test", Note: "下单走支付测试环境"},
				{Name: "短信网关沙箱", URL: "https://sms-sandbox.example.com", Note: "验证码固定 000000"},
			},
			Rules: []string{
				"测试数据一律以 e2e- 开头，用完自己清理",
				"运营后台的口令是 ${secret:SHOP_TEST_OPS_PASSWORD}，找使用者要",
			},
		}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "shop-test-app01", Name: "商城测试应用服务器", Summary: "跑 shop-api 和定时任务 shop-job", Server: &kind.ServerEntry{
			Env: "shop-test", Host: "app01.shop-test.example.com", OS: "linux", Role: "应用服务器（shop-api、shop-job）", Via: "shop-test-bastion",
			Login:  kind.ServerLogin{Method: kind.LoginSSHKey, User: "deploy"},
			Paths:  []kind.MapPath{{Path: "/var/log/shop/", Note: "应用日志，按天切分"}},
			Access: kind.ServerAccess{Level: kind.LevelRead, Allow: []string{"tail", "grep"}},
		}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "shop-test-mysql", Name: "商城测试库", Summary: "订单、商品、用户", Database: &kind.DatabaseEntry{
			Env: "shop-test", Engine: kind.EngineMySQL, Version: "8.0", Host: "mysql.shop-test.example.com", Port: 3306, Database: "shop", Via: "shop-test-bastion",
			Read:   &kind.DatabaseAccount{User: "ai_ro"},
			Write:  &kind.DatabaseAccount{User: "shop_app", NoAI: true},
			Notes:  []string{"金额字段都是「分」，整数", "软删除：deleted_at 不为空的行当作不存在"},
			Access: kind.DatabaseAccess{Level: kind.LevelRead, MaxRows: 200, Timeout: 30 * time.Second},
		}}, Channels: []string{"shop-db"}},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "shop-test-pg", Name: "商城测试报表库", Database: &kind.DatabaseEntry{
			Env: "shop-test", Engine: kind.EnginePostgres, Host: "pg.shop-test.example.com", Database: "report",
			Read: &kind.DatabaseAccount{User: "report_ro"},
		}}, Channels: []string{"shop-report-db"}, MissingSecrets: []string{"SHOP_TEST_PG_RO", "SHOP_TEST_PG_RO"}},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "shop-test-redis", Name: "商城测试缓存", Database: &kind.DatabaseEntry{
			Env: "shop-test", Engine: kind.EngineRedis, Host: "redis.shop-test.example.com", Port: 6379,
			Access: kind.DatabaseAccess{Level: kind.LevelNone},
		}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-staging", Name: "商城预发", Summary: "和生产同配置", Env: &kind.EnvEntry{
			Tier:     resource.TierStaging,
			URLs:     []kind.MapLink{{Name: "运营后台", URL: "https://shop-staging.example.com/admin"}},
			Accounts: []kind.MapAccount{{Name: "运营管理员", User: "ops-admin"}},
		}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "shop-staging-mysql", Name: "商城预发库", Database: &kind.DatabaseEntry{
			Env: "shop-staging", Engine: kind.EngineMySQL, Host: "mysql.shop-staging.example.com", Port: 3306, Database: "shop", Via: "shop-staging-bastion",
			Read:   &kind.DatabaseAccount{User: "ai_ro"},
			Access: kind.DatabaseAccess{Level: kind.LevelRead},
		}}, Channels: []string{"shop-staging-db"}},
	}
}

func render(t *testing.T, entries []Entry, locale string) adapter.SkillDir {
	t.Helper()
	dir, err := Render(entries, locale, opt)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func file(t *testing.T, dir adapter.SkillDir, path string) string {
	t.Helper()
	for _, f := range dir.Files {
		if f.Path == path {
			return string(f.Data)
		}
	}
	t.Fatalf("%s has no %s", dir.DirName, path)
	return ""
}

// TestGolden compares the map of three environments, in both languages, with the files in
// testdata/golden/<language>/, or rewrites them with -update.
func TestGolden(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			dir := render(t, shop(), locale)
			var paths []string
			for _, f := range dir.Files {
				paths = append(paths, f.Path)
				golden := filepath.Join("testdata", "golden", locale, filepath.FromSlash(f.Path))
				if *update {
					if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(golden, f.Data, 0o644); err != nil {
						t.Fatal(err)
					}
					continue
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatalf("%v (run with -update to create it)", err)
				}
				if string(want) != string(f.Data) {
					t.Errorf("%s differs from %s:\n%s", f.Path, golden, firstDiff(string(want), string(f.Data)))
				}
			}
			want := []string{"SKILL.md", "references/shop-test.md", "references/shop-staging.md", "references/shop-prod.md"}
			if !slices.Equal(paths, want) {
				t.Errorf("files = %v, want %v (SKILL.md, then one page per environment by tier)", paths, want)
			}
		})
	}
}

func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(w), len(g)) {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			return "line " + strconv.Itoa(i+1) + ":\n  want " + wl + "\n  got  " + gl
		}
	}
	return ""
}

// manual matches the ways of connecting by hand the map must never show: a database client
// with options, ssh to user@host, and an address or a sign-in with a password in it.
var manual = []*regexp.Regexp{
	regexp.MustCompile(`\b(mysql|psql|redis-cli|mongosh|sqlcmd)\s+-`),
	regexp.MustCompile(`\b(ssh|scp|rsync|sftp)\s+(-|[A-Za-z0-9_.-]+@|[A-Za-z0-9-]+\.[A-Za-z0-9.-]+)`),
	regexp.MustCompile(`[A-Za-z0-9_.-]+@[A-Za-z0-9-]+\.[A-Za-z0-9.-]+`),
	regexp.MustCompile(`://[^/\s]*:[^/\s]*@`),
	regexp.MustCompile(`(?i)(mysql|postgres(ql)?|redis|mongodb)://`),
}

// TestNoSecretNorManualConnection: the map carries no secret reference, not even one written
// by mistake in a rule, no password from an address, and no way of connecting by hand.
func TestNoSecretNorManualConnection(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		for _, f := range render(t, shop(), locale).Files {
			text := string(f.Data)
			if strings.Contains(text, "${secret:") || strings.Contains(text, "${") {
				t.Errorf("%s/%s has a secret reference:\n%s", locale, f.Path, text)
			}
			if strings.Contains(text, "hunter2") {
				t.Errorf("%s/%s has the password of an address:\n%s", locale, f.Path, text)
			}
			for _, re := range manual {
				if m := re.FindString(text); m != "" {
					t.Errorf("%s/%s shows how to connect by hand: %q", locale, f.Path, m)
				}
			}
		}
	}
}

// TestSecretReferenceWithoutEnd: what is left of a reference that does not close is not a
// reference either.
func TestSecretReferenceWithoutEnd(t *testing.T) {
	entries := []Entry{{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-dev", Summary: "口令 ${secret:SHOP_DEV", Env: &kind.EnvEntry{Tier: resource.TierDev}}}}
	for _, f := range render(t, entries, "zh-CN").Files {
		if strings.Contains(string(f.Data), "${secret:") {
			t.Errorf("%s has a secret reference:\n%s", f.Path, f.Data)
		}
	}
}

// TestNameStartsWithPrefix: the directory and the skill's name are the prefix followed by Name,
// whatever the prefix is.
func TestNameStartsWithPrefix(t *testing.T) {
	for _, prefix := range []string{brand.Prefix, "acme-"} {
		dir, err := Render(shop(), "en", kind.RenderOptions{Prefix: prefix})
		if err != nil {
			t.Fatal(err)
		}
		if dir.DirName != prefix+Name || !strings.HasPrefix(dir.DirName, prefix) {
			t.Errorf("directory = %q, want %q", dir.DirName, prefix+Name)
		}
		if skill := file(t, dir, "SKILL.md"); !strings.HasPrefix(skill, "---\nname: \""+prefix+Name+"\"\n") {
			t.Errorf("SKILL.md does not start with the name %q:\n%s", prefix+Name, skill)
		}
		if dir.Resource != Resource || dir.Degraded != "" {
			t.Errorf("resource = %v, degraded = %q; want %v and none", dir.Resource, dir.Degraded, Resource)
		}
	}
	if _, err := Render(shop(), "en", kind.RenderOptions{}); err == nil {
		t.Error("a map without a prefix rendered")
	}
}

// TestLanguage: the map is in the repository's language; one without a translation gets
// English, and Chinese of any region the Chinese there is.
func TestLanguage(t *testing.T) {
	for locale, want := range map[string]string{
		"en": "Environment map", "zh-CN": "环境地图", "zh": "环境地图", "zh-TW": "环境地图",
		"ja": "Environment map", "": "Environment map", "not a language": "Environment map",
	} {
		if skill := file(t, render(t, shop(), locale), "SKILL.md"); !strings.Contains(skill, "# "+want) {
			t.Errorf("locale %q: SKILL.md has no %q:\n%s", locale, want, skill)
		}
	}
}

// TestProductionGivesNoWayToConnect: production's page lists the hosts, so the AI knows what not
// to touch, and none of what it takes to connect.
func TestProductionGivesNoWayToConnect(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		dir := render(t, shop(), locale)
		for page, hidden := range map[string][]string{
			"references/shop-prod.md":    {"deploy", "shop-prod-bastion", "ai_ro", "shop-prod-db", "3306", "patrol"},
			"references/shop-staging.md": {"shop-staging-bastion", "ai_ro", "shop-staging-db", "3306", "ops-admin"},
		} {
			text := file(t, dir, page)
			for _, h := range hidden {
				if strings.Contains(text, h) {
					t.Errorf("%s/%s shows %q:\n%s", locale, page, h, text)
				}
			}
		}
		prod := file(t, dir, "references/shop-prod.md")
		for _, shown := range []string{"app01.shop.example.com", "mysql.shop.example.com", "https://admin.shop.example.com/"} {
			if !strings.Contains(prod, shown) {
				t.Errorf("%s: production's page does not show %q:\n%s", locale, shown, prod)
			}
		}
		test := file(t, dir, "references/shop-test.md")
		for _, shown := range []string{"deploy", "shop-test-bastion", "ai_ro", "shop-db", "3306", "ops-admin"} {
			if !strings.Contains(test, shown) {
				t.Errorf("%s: the test environment's page does not show %q:\n%s", locale, shown, test)
			}
		}
	}
}

func access(t *testing.T, entries []Entry) map[string]Access {
	t.Helper()
	resolved, err := Resolve(entries)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Access{}
	for _, r := range resolved {
		out[r.Entry.Code] = r.Access
	}
	return out
}

// TestResolve: in this version what the person can do follows from the tier and the level alone.
func TestResolve(t *testing.T) {
	got := access(t, shop())
	want := map[string]Access{
		"shop-test":          {State: StateAllowed, Level: kind.LevelRead},
		"shop-test-app01":    {State: StateNoChannel},
		"shop-test-mysql":    {State: StateAllowed, Level: kind.LevelRead},
		"shop-test-pg":       {State: StateNeedsSecret, Level: kind.LevelRead, MissingSecrets: []string{"SHOP_TEST_PG_RO"}},
		"shop-test-redis":    {State: StateForbidden},
		"shop-staging":       {State: StateNotGranted},
		"shop-staging-mysql": {State: StateNotGranted},
		"shop-prod":          {State: StateForbidden},
		"shop-prod-app01":    {State: StateForbidden},
		"shop-prod-mysql":    {State: StateForbidden},
	}
	for code, w := range want {
		if g := got[code]; g.State != w.State || g.Level != w.Level || !slices.Equal(g.MissingSecrets, w.MissingSecrets) {
			t.Errorf("%s: access = %+v, want %+v", code, g, w)
		}
	}

	db := func(tier resource.Tier, level kind.Level, channels, missing []string) Access {
		e := []Entry{
			{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "here", Env: &kind.EnvEntry{Tier: tier}}},
			{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "here-db", Database: &kind.DatabaseEntry{
				Env: "here", Engine: kind.EngineMySQL, Access: kind.DatabaseAccess{Level: level},
			}}, Channels: channels, MissingSecrets: missing},
		}
		return access(t, e)["here-db"]
	}
	ch := []string{"here-mcp"}
	for _, c := range []struct {
		tier     resource.Tier
		level    kind.Level
		channels []string
		missing  []string
		want     Access
	}{
		{resource.TierDev, "", ch, nil, Access{State: StateAllowed, Level: kind.LevelRead}},
		// Until the gate exists the map promises reading, whatever the file allows.
		{resource.TierDev, kind.LevelWrite, ch, nil, Access{State: StateAllowed, Level: kind.LevelRead}},
		{resource.TierTest, kind.LevelWrite, ch, nil, Access{State: StateAllowed, Level: kind.LevelRead}},
		{resource.TierTest, "", nil, nil, Access{State: StateNoChannel}},
		{resource.TierTest, kind.LevelNone, ch, nil, Access{State: StateForbidden}},
		{resource.TierTest, "", ch, []string{"B", "A"}, Access{State: StateNeedsSecret, Level: kind.LevelRead, MissingSecrets: []string{"A", "B"}}},
		{resource.TierStaging, kind.LevelRead, ch, nil, Access{State: StateNotGranted}},
		{resource.TierProd, kind.LevelRead, ch, nil, Access{State: StateForbidden}},
		{"uat", kind.LevelRead, ch, nil, Access{State: StateForbidden}},
	} {
		if g := db(c.tier, c.level, c.channels, c.missing); g.State != c.want.State || g.Level != c.want.Level || !slices.Equal(g.MissingSecrets, c.want.MissingSecrets) {
			t.Errorf("%s, level %q, channels %v, missing %v: access = %+v, want %+v", c.tier, c.level, c.channels, c.missing, g, c.want)
		}
	}
}

// TestResolveEnvironment: an environment gets the most any of its servers and databases allows,
// or what its tier allows when it has none.
func TestResolveEnvironment(t *testing.T) {
	env := func(tier resource.Tier, children ...Entry) Access {
		e := append([]Entry{{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "here", Env: &kind.EnvEntry{Tier: tier}}}}, children...)
		return access(t, e)["here"]
	}
	srv := Entry{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "here-app", Server: &kind.ServerEntry{Env: "here"}}}
	needs := Entry{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "here-db", Database: &kind.DatabaseEntry{Env: "here"}},
		Channels: []string{"here-mcp"}, MissingSecrets: []string{"X"}}
	for _, c := range []struct {
		name string
		got  Access
		want State
	}{
		{"dev without anything", env(resource.TierDev), StateNoChannel},
		{"test with a server", env(resource.TierTest, srv), StateNoChannel},
		{"test with a server and a database that needs a secret", env(resource.TierTest, srv, needs), StateNeedsSecret},
		{"staging without anything", env(resource.TierStaging), StateNotGranted},
		{"production without anything", env(resource.TierProd), StateForbidden},
	} {
		if c.got.State != c.want {
			t.Errorf("%s: %s, want %s", c.name, c.got.State, c.want)
		}
	}
}

// TestResolveOrder: entries come by tier, then code, the order of GET /me/envmap.
func TestResolveOrder(t *testing.T) {
	resolved, err := Resolve(shop())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range resolved {
		got = append(got, r.Entry.Code)
	}
	want := []string{"shop-test", "shop-test-app01", "shop-test-mysql", "shop-test-pg", "shop-test-redis", "shop-staging", "shop-staging-mysql", "shop-prod", "shop-prod-app01", "shop-prod-mysql"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

// TestGivenAccessIsKept: what someone else decided, such as the server, is what the map says.
func TestGivenAccessIsKept(t *testing.T) {
	entries := []Entry{
		{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-dev", Env: &kind.EnvEntry{Tier: resource.TierDev}}},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "shop-dev-mysql", Database: &kind.DatabaseEntry{Env: "shop-dev", Engine: kind.EngineMySQL}},
			Access: Access{State: StateAllowed, Level: kind.LevelWrite}},
		{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "shop-dev-app", Server: &kind.ServerEntry{Env: "shop-dev"}},
			Access: Access{State: StateNeedsSecret, Level: kind.LevelExec, MissingSecrets: []string{"SHOP_DEV_SSH_KEY"}}},
	}
	dir := render(t, entries, "zh-CN")
	if skill, want := file(t, dir, "SKILL.md"), "| 查库和改数据（每条写语句本人确认） |"; !strings.Contains(skill, want) {
		t.Errorf("SKILL.md has no %q:\n%s", want, skill)
	}
	page := file(t, dir, "references/shop-dev.md")
	for _, want := range []string{"**你能做什么**：查库和改数据（每条写语句本人确认）\n", "**你能做什么**：执行命令（每条本人确认），需要使用者先配密钥 `SHOP_DEV_SSH_KEY`\n"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q:\n%s", want, page)
		}
	}
}

// TestEnvironmentNotInTheMap: a server or database whose environment is not in the map still
// gets a page under the environment's code, with the tier the caller gave or, without one, as
// production.
func TestEnvironmentNotInTheMap(t *testing.T) {
	entries := []Entry{
		{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "pay-staging-app", Server: &kind.ServerEntry{
			Env: "pay-staging", Host: "app.pay-staging.example.com", Login: kind.ServerLogin{Method: kind.LoginSSHKey, User: "deploy"},
		}}, Tier: resource.TierStaging},
		{MapEntry: kind.MapEntry{Kind: resource.KindDatabase, Code: "legacy-db", Database: &kind.DatabaseEntry{
			Env: "legacy", Engine: kind.EngineOther, Host: "db.legacy.example.com",
		}}},
	}
	dir := render(t, entries, "en")
	got := access(t, entries)
	if got["pay-staging-app"].State != StateNotGranted || got["legacy-db"].State != StateForbidden {
		t.Errorf("access = %+v; want not granted for the staging server, forbidden for the database of an unknown tier", got)
	}
	skill := file(t, dir, "SKILL.md")
	for _, want := range []string{"[pay-staging](references/pay-staging.md) | Staging |", "[legacy](references/legacy.md) | Unknown (treated as production) |"} {
		if !strings.Contains(skill, want) {
			t.Errorf("SKILL.md has no %q:\n%s", want, skill)
		}
	}
	page := file(t, dir, "references/pay-staging.md")
	if !strings.Contains(page, "app.pay-staging.example.com") || strings.Contains(page, "deploy") || !strings.Contains(page, "not in your map") {
		t.Errorf("the page of an environment that is not in the map:\n%s", page)
	}
	file(t, dir, "references/legacy.md")

	// Two servers of one environment that is not in the map, one of them without a tier: both
	// are treated as production.
	entries = []Entry{
		{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "pay-app", Server: &kind.ServerEntry{Env: "pay"}}, Tier: resource.TierTest},
		{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "pay-job", Server: &kind.ServerEntry{Env: "pay"}}},
	}
	resolved, err := Resolve(entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range resolved {
		if r.Tier != "" || r.Access.State != StateForbidden {
			t.Errorf("%s: tier %q, access %s; want no tier and forbidden, like the other server of its environment", r.Entry.Code, r.Tier, r.Access.State)
		}
	}
}

// TestTableCellsStayCells: a | in a summary does not split the row.
func TestTableCellsStayCells(t *testing.T) {
	entries := []Entry{{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-dev", Name: "A | B", Summary: "one\nline | two", Env: &kind.EnvEntry{Tier: resource.TierDev}}}}
	skill := file(t, render(t, entries, "en"), "SKILL.md")
	if !strings.Contains(skill, `| [shop-dev](references/shop-dev.md) A \| B | Development | one line \| two |`) {
		t.Errorf("the row is not one row of four cells:\n%s", skill)
	}
}

func TestRenderRejects(t *testing.T) {
	envEntry := kind.MapEntry{Kind: resource.KindEnv, Code: "shop-dev", Env: &kind.EnvEntry{Tier: resource.TierDev}}
	for name, entries := range map[string][]Entry{
		"a code twice":            {{MapEntry: envEntry}, {MapEntry: envEntry}},
		"a skill":                 {{MapEntry: kind.MapEntry{Kind: resource.KindSkill, Code: "shop-dev"}}},
		"the wrong part":          {{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "shop-dev", Env: &kind.EnvEntry{Tier: resource.TierDev}}}},
		"two parts":               {{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "shop-dev", Env: &kind.EnvEntry{}, Server: &kind.ServerEntry{Env: "shop-dev"}}}},
		"not a code":              {{MapEntry: kind.MapEntry{Kind: resource.KindEnv, Code: "Shop Dev", Env: &kind.EnvEntry{Tier: resource.TierDev}}}},
		"a server without an env": {{MapEntry: kind.MapEntry{Kind: resource.KindServer, Code: "shop-app", Server: &kind.ServerEntry{}}}},
	} {
		if _, err := Render(entries, "en", opt); err == nil {
			t.Errorf("%s: rendered", name)
		}
	}
	if _, err := Render(nil, "en", opt); !errors.Is(err, ErrEmpty) {
		t.Errorf("an empty map: error = %v, want ErrEmpty", err)
	}
}

// Resolve leaves no way to connect in an entry the AI must not connect to (Redact), so that the
// skill and GET /me/envmap, which both read what Resolve returns, say the same; the entries it
// was given are not changed.
func TestResolveRedacts(t *testing.T) {
	in := shop()
	resolved, err := Resolve(in)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Resolved{}
	for _, r := range resolved {
		got[r.Entry.Code] = r
	}
	if e := got["shop-prod"].Entry.Env; len(e.Accounts) != 0 || len(e.URLs) != 1 || len(e.Rules) != 1 {
		t.Errorf("production environment: %+v", e)
	}
	if s := got["shop-prod-app01"].Entry.Server; s.Via != "" || s.Login != (kind.ServerLogin{}) || s.Host != "app01.shop.example.com" || s.Role != "shop-api" {
		t.Errorf("production server: %+v", s)
	}
	db := got["shop-prod-mysql"]
	if d := db.Entry.Database; d.Port != 0 || d.Via != "" || d.Read != nil || d.Write != nil || d.Host != "mysql.shop.example.com" || d.Database != "shop" {
		t.Errorf("production database: %+v", d)
	}
	if len(db.Entry.Channels) != 0 {
		t.Errorf("production database's channels: %v", db.Entry.Channels)
	}
	for code, r := range got {
		if Connects(r.Access) {
			continue
		}
		if r.Tier != resource.TierStaging && r.Tier != resource.TierProd {
			continue
		}
		if r.Entry.Env != nil && len(r.Entry.Env.Accounts) > 0 || r.Entry.Server != nil && (r.Entry.Server.Via != "" || r.Entry.Server.Login.Method != "") ||
			r.Entry.Database != nil && (r.Entry.Database.Via != "" || r.Entry.Database.Read != nil || r.Entry.Database.Write != nil) {
			t.Errorf("%s (%s) still says how to connect: %+v", code, r.Tier, r.Entry)
		}
	}
	// A test environment keeps everything.
	if s := got["shop-test-app01"].Entry.Server; s == nil || s.Via == "" || s.Login.User == "" {
		t.Errorf("test server: %+v", got["shop-test-app01"].Entry)
	}
	if in[0].Env.Accounts == nil || in[1].Server.Via == "" || in[2].Database.Read == nil || in[2].Channels == nil {
		t.Errorf("Resolve changed its input: %+v", in[:3])
	}
}

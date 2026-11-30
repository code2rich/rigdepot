// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envcreds

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/check/checktest"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { checktest.Main(m) }

func TestRule(t *testing.T) { checktest.Run(t, New(), "testdata") }

func TestApplies(t *testing.T) {
	for kind, want := range map[string]bool{
		resource.KindEnv: true, resource.KindServer: true, resource.KindDatabase: true, resource.KindMCP: true,
		resource.KindSkill: false, resource.KindAgent: false, resource.KindWorkflow: false, resource.KindKnowledge: false,
	} {
		if got := New().Applies(kind); got != want {
			t.Errorf("Applies(%q) = %v, want %v", kind, got, want)
		}
	}
}

// shared is the repository of every case: one shared secret, one personal.
var shared = check.Repo{SharedSecrets: []string{"SHOP_TEST_DB_RO"}}

// Each case is one file of a resource; want lists the findings as "line problem", in order.
func TestFindings(t *testing.T) {
	cases := []struct {
		name, kind, file string
		want             []string
	}{
		// Credential fields.
		{"env literal password", resource.KindEnv,
			"tier: test\naccounts:\n  - user: ops-admin\n    password: Sh0pTest2026\n",
			[]string{"4 literal accounts.0.password"}},
		{"env placeholder password", resource.KindEnv,
			"tier: test\naccounts:\n  - user: ops-admin\n    password: changeme\n",
			[]string{"4 literal accounts.0.password"}},
		{"env number as password", resource.KindEnv,
			"tier: test\naccounts:\n  - user: ops-admin\n    password: 123456\n",
			[]string{"4 literal accounts.0.password"}},
		{"env reference with a prefix", resource.KindEnv,
			"tier: test\naccounts:\n  - user: ops-admin\n    password: \"x${secret:SHOP_PW}\"\n",
			[]string{"4 literal accounts.0.password"}},
		{"env two references", resource.KindEnv,
			"tier: test\naccounts:\n  - user: a\n    password: \"${secret:A_PW}${secret:B_PW}\"\n",
			[]string{"4 literal accounts.0.password"}},
		{"env lower-case reference", resource.KindEnv,
			"tier: test\naccounts:\n  - user: a\n    password: \"${secret:shop_pw}\"\n",
			[]string{"4 literal accounts.0.password"}},
		{"env reference with spaces", resource.KindEnv,
			"tier: test\naccounts:\n  - user: a\n    password: \" ${secret:SHOP_PW}\"\n",
			[]string{"4 literal accounts.0.password"}},
		{"server login password", resource.KindServer,
			"env: shop-test\nhost: h\nlogin:\n  method: password\n  user: deploy\n  password: 'Deploy#2026'\n",
			[]string{"6 literal login.password"}},
		{"server key as a path", resource.KindServer,
			"env: shop-test\nhost: h\nlogin:\n  method: ssh-key\n  key: ~/.ssh/id_ed25519\n",
			[]string{"5 literal login.key"}},
		{"server private key in login.key is one finding", resource.KindServer,
			"env: shop-test\nhost: h\nlogin:\n  method: ssh-key\n  key: |\n    -----BEGIN OPENSSH PRIVATE KEY-----\n    abc\n    -----END OPENSSH PRIVATE KEY-----\n",
			[]string{"5 literal login.key"}},
		{"database write password", resource.KindDatabase,
			"env: shop-test\nengine: mysql\naccounts:\n  read:\n    user: ai_ro\n    password: \"${secret:SHOP_TEST_DB_RO}\"\n  write:\n    user: app\n    password: shop_app_pw\n",
			[]string{"9 literal accounts.write.password"}},
		{"passwd under an unknown field", resource.KindDatabase,
			"env: shop-test\nengine: mysql\nx-legacy:\n  passwd: hunter22\n",
			[]string{"4 literal x-legacy.passwd"}},
		{"bound mcp password variable", resource.KindMCP,
			"env: shop-test\nserver:\n  type: stdio\n  env:\n    MYSQL_PASSWORD: changeme\n    PGPASSWORD: x\n    DB_PASS: x\n    BYPASS: x\n",
			[]string{"5 literal server.env.MYSQL_PASSWORD", "6 literal server.env.PGPASSWORD", "7 literal server.env.DB_PASS"}},
		{"mcp bound by database only", resource.KindMCP,
			"database: shop-test-mysql\nserver:\n  type: stdio\n  env:\n    DB_PWD: changeme\n",
			[]string{"5 literal server.env.DB_PWD"}},

		// Passwords in URLs and connection strings.
		{"url with a literal password", resource.KindEnv,
			"tier: test\nurls:\n  - { name: admin, url: \"https://admin:Sh0p@shop-test.example.com/\" }\n",
			[]string{"3 url_password"}},
		{"dsn with a reference", resource.KindMCP,
			"server:\n  type: stdio\n  env:\n    DATABASE_URL: \"postgres://ai_ro:${secret:PG_RO}@pg.example.com/shop\"\n",
			[]string{"4 url_password"}},
		{"dsn whose user information is a reference", resource.KindMCP,
			"server:\n  type: stdio\n  env:\n    DATABASE_URL: \"postgres://${secret:PG_USERINFO}@pg.example.com/shop\"\n",
			[]string{"4 url_password"}},
		{"mysql driver dsn", resource.KindMCP,
			"server:\n  type: stdio\n  env:\n    DSN: \"ai_ro:Sh0p2026@tcp(mysql.example.com:3306)/shop\"\n",
			[]string{"4 url_password"}},
		{"redis url in notes", resource.KindDatabase,
			"env: shop-test\nengine: redis\nnotes:\n  - 本机调试用 redis://default:r3dis@cache.example.com:6379/0\n",
			[]string{"4 url_password"}},
		{"url in a comment", resource.KindServer,
			"env: shop-test\nhost: h\n# 旧的：ftp://deploy:old-pass@files.example.com/\n",
			[]string{"3 url_password"}},

		// Shapes the secrets rule knows.
		{"token in rules", resource.KindEnv,
			"tier: test\nrules:\n  - 调接口带上 glpat-Ex4mpleEx4mpleEx4mple\n",
			[]string{"3 token_like"}},
		{"private key under an unknown field", resource.KindServer,
			"env: shop-test\nhost: h\nx-key: |\n  -----BEGIN RSA PRIVATE KEY-----\n  abc\n",
			[]string{"4 token_like"}},
		{"token in a bound mcp", resource.KindMCP,
			"env: shop-test\nserver:\n  type: http\n  headers:\n    Authorization: \"Bearer ghp_EXAMPLE0example0EXAMPLE0example0EXAM\"\n",
			[]string{"5 token_like"}},

		// Shared secrets.
		{"shared secret in an unbound mcp", resource.KindMCP,
			"server:\n  type: stdio\n  env:\n    MYSQL_PASSWORD: \"${secret:SHOP_TEST_DB_RO}\"\n",
			[]string{"4 shared_unbound"}},
		{"shared secret in an unbound mcp's header", resource.KindMCP,
			"server:\n  type: http\n  headers:\n    Authorization: \"Basic ${secret:SHOP_TEST_DB_RO}\"\n    X-Other: \"${secret:SHOP_TEST_DB_RO}\"\n",
			[]string{"4 shared_unbound", "5 shared_unbound"}},
		{"shared secret listed in meta", resource.KindMCP,
			"meta:\n  name: x\n  secrets: [SHOP_TEST_DB_RO]\nserver:\n  type: stdio\n",
			[]string{"3 shared_unbound"}},
		{"shared secret in a dsn of an unbound mcp", resource.KindMCP,
			"server:\n  type: stdio\n  env:\n    URL: \"mysql://ai_ro:${secret:SHOP_TEST_DB_RO}@db/shop\"\n",
			[]string{"4 shared_unbound", "4 url_password"}},
		{"empty env does not bind", resource.KindMCP,
			"env: \"\"\nserver:\n  type: stdio\n  env:\n    MYSQL_PASSWORD: \"${secret:SHOP_TEST_DB_RO}\"\n",
			[]string{"5 shared_unbound"}},

		// Close, and fine.
		{"whole references", resource.KindEnv,
			"tier: test\naccounts:\n  - user: ops-admin\n    password: \"${secret:SHOP_TEST_OPS_PASSWORD}\"\n  - user: b\n    password: '${secret:B_PW}'\n  - user: c\n    password: ${secret:C_PW}\n",
			nil},
		{"empty and null passwords", resource.KindEnv,
			"tier: test\naccounts:\n  - user: a\n    password: \"\"\n  - user: b\n    password:\n  - user: c\n    password: ~\n",
			nil},
		{"keys that only look like password", resource.KindDatabase,
			"env: shop-test\nengine: mysql\naccounts:\n  read:\n    user: password\n    password_hint: 找维护人\nnotes:\n  - password 和 key 都不要写进来\n",
			nil},
		{"key outside login", resource.KindServer,
			"env: shop-test\nhost: h\nlogin:\n  method: ssh-key\n  key: \"${secret:SSH_KEY}\"\nx-key: id_ed25519.pub\n",
			nil},
		{"addresses without a password", resource.KindEnv,
			"tier: test\nurls:\n  - { name: a, url: \"https://deploy@shop-test.example.com/\" }\n  - { name: b, url: \"ssh://git@git.example.com:2222/shop.git\" }\n  - { name: c, url: \"https://shop-test.example.com:8443/@buyer\" }\n  - { name: d, url: \"https://user:@shop-test.example.com/\" }\nrules:\n  - git@git.example.com:shop/shop.git\n  - 联系 ops@example.com，时间 02:00@北京\n",
			nil},
		{"public key and an address with a port", resource.KindServer,
			"env: shop-test\nhost: h:22\npaths:\n  - { path: /etc/ssh/, note: \"-----BEGIN PUBLIC KEY----- 开头的是公钥\" }\n",
			nil},
		{"shared secret in a bound mcp", resource.KindMCP,
			"env: shop-test\ndatabase: shop-test-mysql\nserver:\n  type: stdio\n  env:\n    MYSQL_PASSWORD: \"${secret:SHOP_TEST_DB_RO}\"\n",
			nil},
		{"personal secret in an unbound mcp", resource.KindMCP,
			"meta:\n  name: Jira\n  secrets: [JIRA_API_TOKEN]\nserver:\n  type: http\n  headers:\n    Authorization: \"Bearer ${secret:JIRA_API_TOKEN}\"\n",
			nil},
		{"unbound mcp literals are the secrets rule's", resource.KindMCP,
			"server:\n  type: http\n  env:\n    JIRA_PASSWORD: changeme\n  headers:\n    Authorization: \"Bearer ghp_EXAMPLE0example0EXAMPLE0example0EXAM\"\n",
			nil},
		{"not yaml", resource.KindEnv,
			"tier: [test\npassword: Sh0pTest2026\n",
			nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, f := range run(t, c.kind, c.file, shared) {
				s := fmt.Sprintf("%d %s", f.Line, strings.TrimPrefix(f.Message, "check.envcreds."))
				if field, ok := f.Params["field"]; ok {
					s += fmt.Sprint(" ", field)
				}
				got = append(got, s)
			}
			if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

// Without a repository (a resource checked on its own) no secret is known to be shared.
func TestSharedNeedsTheRepository(t *testing.T) {
	file := "server:\n  type: stdio\n  env:\n    MYSQL_PASSWORD: \"${secret:SHOP_TEST_DB_RO}\"\n"
	if found := run(t, resource.KindMCP, file, check.Repo{}); len(found) != 0 {
		t.Errorf("findings without a repository: %+v", found)
	}
}

// A finding names the field or the kind of credential, never the value.
func TestFindingsDoNotContainTheSecret(t *testing.T) {
	cases := []struct{ kind, file, secret string }{
		{resource.KindEnv, "tier: test\naccounts:\n  - user: a\n    password: Sh0pTest2026\n", "Sh0pTest2026"},
		{resource.KindEnv, "tier: test\nurls:\n  - { name: a, url: \"https://admin:Sh0pAdmin99@x.example.com/\" }\n", "Sh0pAdmin99"},
		{resource.KindMCP, "server:\n  env:\n    DSN: \"ai_ro:Sh0pMysql77@tcp(db:3306)/shop\"\n", "Sh0pMysql77"},
		{resource.KindDatabase, "env: e\nengine: redis\nnotes:\n  - glpat-Ex4mpleEx4mpleEx4mple\n", "Ex4mpleEx4mpleEx4mple"},
	}
	for _, c := range cases {
		found := run(t, c.kind, c.file, shared)
		if len(found) != 1 {
			t.Fatalf("%q: findings %+v, want one", c.file, found)
		}
		js, err := json.Marshal(found)
		if err != nil {
			t.Fatal(err)
		}
		shown := string(js) + fmt.Sprintf("%+v %#v", found, found)
		for i := 0; i+6 <= len(c.secret); i++ {
			if part := c.secret[i : i+6]; strings.Contains(shown, part) {
				t.Errorf("the finding shows %q, part of the secret: %s", part, js)
				break
			}
		}
	}
}

func run(t *testing.T, kind, file string, repo check.Repo) []check.Finding {
	t.Helper()
	found, err := New().Check(context.Background(), check.Input{
		Ref:   resource.Ref{Kind: kind, Code: "demo"},
		Files: fstest.MapFS{"demo.yaml": {Data: []byte(file)}},
		Repo:  repo,
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

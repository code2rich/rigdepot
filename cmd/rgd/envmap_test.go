// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/cliout"
)

// An environment repository of the shape docs/architecture/14 describes: a test environment with
// a database and the MCP server that is its channel, and a production environment the AI must not
// touch.
var envFiles = map[string]string{
	"envs/shop-test.yaml": `meta: {name: 商城测试环境, summary: 每天 02:00 自动部署}
tier: test
urls:
  - { name: 运营后台, url: https://shop-test.example.com/admin }
rules:
  - 测试数据一律以 e2e- 开头
`,
	"envs/shop-prod.yaml": "meta: {name: 商城生产}\ntier: prod\n",
	"databases/shop-test-mysql.yaml": `meta: {name: 商城测试库}
env: shop-test
engine: mysql
host: mysql.shop-test.example.com
port: 3306
database: shop
access: { level: read }
`,
	"mcp/shop-db.yaml": `meta: {name: 商城测试库（查询）, summary: 让 AI 查商城测试库}
env: shop-test
database: shop-test-mysql
server:
  type: stdio
  command: mysql-mcp
  args: ["--read-only"]
  env: { MYSQL_HOST: mysql.shop-test.example.com }
delivery: native
tools:
  - { name: query,       summary: 执行一条查询, statement: sql }
  - { name: list_tables, summary: 列出表 }
  - { name: execute,     summary: 执行写语句, writes: true }
`,
}

// The environment map reaches the three real tools as one and the same skill; the database's
// channel is not connected natively but arrives as a skill with only the tools the AI is given,
// and its file on this computer says its environment and tier. --plan shows the map and what is
// hidden; a change that is not about the map does not rewrite it; uninstalling removes it.
func TestTheEnvironmentMapInTheRealTools(t *testing.T) {
	w := newWorld(t)
	w.realTools = true
	for _, dir := range []string{"~/.claude", "~/.codex", "~/.config/opencode"} {
		w.mkdir(dir)
	}
	for p, s := range envFiles {
		w.repoWrite(p, s)
	}
	w.commit()
	tools := []string{"--tool", "claude-code", "--tool", "codex", "--tool", "opencode"}
	initial := w.snapshot(true)

	r := w.sync(cliout.ExitOK, append([]string{"--plan"}, tools...)...)
	inOrder(t, r.stdout,
		"+ "+shown("~/.claude/skills/"+brand.Prefix+"shop-db")+"/", "reached only through "+brand.CLI,
		"Environments",
		"+ "+shown("~/.claude/skills/"+brand.Prefix+"environments")+"/", "environment map · 2 environments (test 1 · production 1)",
		"shop-db · list_tables", "test environment shop-test: not marked with statement: or writes:, so not given to the AI",
		"shop-db · execute", "it writes, and a tool that writes is not given to the AI",
	)
	w.lang = "zh-CN"
	r = w.sync(cliout.ExitOK, append([]string{"--plan"}, tools...)...)
	inOrder(t, r.stdout, "环境", "环境地图 · 2 个环境（测试 1 · 生产 1）", "shop-db · execute", "测试环境 shop-test：写工具不给 AI")
	w.lang = "en"
	doc := document(t, w.sync(cliout.ExitOK, append([]string{"--plan", "--json"}, tools...)...), "rgd.plan/v1")
	env, _ := doc["envMap"].(map[string]any)
	if env["environments"] != float64(2) {
		t.Errorf("envMap: %v", doc["envMap"])
	}
	if hidden, _ := doc["hidden"].([]any); len(hidden) != 2 {
		t.Errorf("hidden: %v", doc["hidden"])
	}

	w.sync(cliout.ExitOK, append([]string{"--yes-global"}, tools...)...)
	claude := w.read("~/.claude/skills/" + brand.Prefix + "environments/SKILL.md")
	if claude != w.read("~/.agents/skills/"+brand.Prefix+"environments/SKILL.md") {
		t.Error("Claude Code and Codex got different maps")
	}
	if !strings.Contains(claude, "shop-test") || !strings.Contains(claude, "shop-prod") || strings.Contains(claude, "${secret:") {
		t.Errorf("the map:\n%s", claude)
	}
	if !w.exists("~/.claude/skills/"+brand.Prefix+"environments/references/shop-test.md") ||
		w.exists("~/.config/opencode/skills/"+brand.Prefix+"environments") {
		t.Error("the references are missing, or OpenCode got a copy of its own although it reads Claude Code's skills")
	}
	for _, code := range []string{"shop-test", "shop-prod", "shop-test-mysql"} {
		if w.exists("~/.claude/skills/" + brand.Prefix + code) {
			t.Errorf("%s was delivered on its own", code)
		}
	}
	skill := w.read("~/.claude/skills/" + brand.Prefix + "shop-db/SKILL.md")
	if !strings.Contains(skill, "`query`") || strings.Contains(skill, "`execute`") || strings.Contains(skill, "`list_tables`") {
		t.Errorf("the channel's skill lists other tools than the AI is given:\n%s", skill)
	}
	if strings.Contains(w.read("~/.codex/config.toml"), "shop-db") {
		t.Errorf("the channel was connected to Codex natively:\n%s", w.read("~/.codex/config.toml"))
	}
	var kept struct{ Environment, Tier string }
	if err := json.Unmarshal([]byte(w.read("~/"+brand.Home+"/mcp/shop-db.json")), &kept); err != nil || kept.Environment != "shop-test" || kept.Tier != "test" {
		t.Errorf("the channel as kept on this computer: %+v %v", kept, err)
	}

	// A change that is not about the map: the map stays as it is.
	w.repoWrite("envs/shop-prod.yaml", "meta: {name: 商城生产, maintainers: [xuran]}\ntier: prod\n")
	w.repoWrite("skills/unit-testing/SKILL.md", w.repoRead("skills/unit-testing/SKILL.md")+"\nOne more line.\n")
	w.commit()
	doc = document(t, w.sync(cliout.ExitOK, append([]string{"--plan", "--json"}, tools...)...), "rgd.plan/v1")
	ops, _ := doc["ops"].([]any)
	for _, o := range ops {
		if op := o.(map[string]any); op["resource"] == brand.MCPEntry && op["resourceKind"] == "env" {
			t.Errorf("the map is rewritten: %v", op)
		}
	}
	if len(ops) == 0 {
		t.Error("the changed skill is not in the plan")
	}

	w.must(cliout.ExitOK, "uninstall")
	if d := diffSnapshots(initial, w.snapshot(true)); len(d) > 0 {
		t.Errorf("after uninstall the tools differ: %v", d)
	}
}

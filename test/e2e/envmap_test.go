// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/hujson"

	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/testenv"
	"github.com/code2rich/rigdepot/test/internal/binary"
)

// The secrets of the example repository's environments, servers and databases, with the value
// the person of TestEnvironmentMapReachesEveryTool sets for each. They may reach the database's
// MCP server and nothing else. The secrets of Jira and GitLab stay unset: their servers are on
// the internet, and a test does not go there.
var envSecrets = map[string]string{
	"SHOP_DEV_DB_RO":           "Hn4-e2e-shop-dev-db-ro-2Lx9",
	"SHOP_TEST_OPS_PASSWORD":   "Vb7-e2e-shop-test-ops-5Rt1",
	"SHOP_TEST_BUYER_PASSWORD": "Kc2-e2e-shop-test-buyer-8Wm3",
	"SHOP_TEST_SSH_KEY":        "Jd5-e2e-shop-test-ssh-key-1Pz6",
	"SHOP_TEST_DB_RO":          "Qf8-e2e-shop-test-db-ro-4Ns7",
	"SHOP_TEST_DB_RW":          "Ty3-e2e-shop-test-db-rw-6Gh2",
	"SHOP_STAGING_DB_RO":       "Mw6-e2e-shop-staging-db-ro-9Bv4",
	"PAY_TEST_DB_RO":           "Ru1-e2e-pay-test-db-ro-3Ck8",
}

// The tools the database's MCP server lists: the example repository says which of them the AI
// is given in a test environment (query) and which not (list_tables, execute).
const mysqlTools = "query,list_tables,execute"

// TestEnvironmentMapReachesEveryTool is ENV1-31 end to end, with the real rgd-server and the real
// rgd: the example repository, imported and published, reaches a member of the shop product.
// After rgd sync, the three tools have the environment map as one skill; the single entry
// offers only the query tool of the shop's test database, and no tool of its staging database;
// uninstall leaves nothing behind; no file in the home directory holds a secret at any point.
func TestEnvironmentMapReachesEveryTool(t *testing.T) {
	w := newWorld(t)
	root := filepath.Dir(w.home)
	started := filepath.Join(root, "mysql-mcp-started.log")
	dump := filepath.Join(root, "mysql-mcp-env.txt")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	writeFakeNpx(t, filepath.Join(root, "bin"), self, dump, started)
	before := snapshot(t, w.home)

	// The example repository, as it is, on a git server over HTTPS; the server imports it and
	// everything is published.
	served := filepath.Join(root, "git")
	if err := os.MkdirAll(served, 0o755); err != nil {
		t.Fatal(err)
	}
	binary.Git(t, served, "clone", "-q", "--bare", w.repo, "resources.git")
	base, ca := gitHTTPS(t, served)
	srv := startServer(t, root, brand.EnvPrefix+"GIT="+testenv.NeedGit(t), "GIT_SSL_CAINFO="+ca)
	admin := srv.firstAdmin(t)
	for _, p := range []string{"shop", "pay"} {
		admin.call(http.MethodPost, "/api/v1/products", map[string]any{"code": p, "name": p}, http.StatusCreated, nil)
	}
	importAndPublish(t, srv, admin, base+"/resources.git")

	// A member of the shop product, signed in on this computer, with every secret set.
	var invites struct{ Items []struct{ Link string } }
	admin.call(http.MethodPost, "/api/v1/invites", map[string]any{"emails": []string{"dev@example.com"}, "products": []string{"shop"}}, http.StatusCreated, &invites)
	if len(invites.Items) != 1 {
		t.Fatalf("invites: %+v", invites.Items)
	}
	person := srv.newBrowser(t)
	person.call(http.MethodPost, "/api/v1/auth/invites/"+path.Base(invites.Items[0].Link)+"/accept",
		map[string]any{"username": "dev", "display_name": "Shop Developer", "password": "<placeholder: dev password>"}, http.StatusCreated, nil)
	w.login(srv, person)
	for name, value := range envSecrets {
		if name != "PAY_TEST_DB_RO" {
			w.mustInput(exitOK, value+"\n", "secret", "set", name)
		}
	}
	// The pay product's secret is not one a member of the shop can set.
	if r := w.mustInput(exitFailure, envSecrets["PAY_TEST_DB_RO"]+"\n", "secret", "set", "PAY_TEST_DB_RO"); !strings.Contains(r.stderr, "PAY_TEST_DB_RO") {
		t.Errorf("rgd secret set PAY_TEST_DB_RO:\n%s", r.stderr)
	}
	// Both database servers are optional: the person turns them on.
	for _, code := range []string{"shop-test-db", "shop-staging-db"} {
		w.must(exitOK, "enable", code)
	}

	r := w.must(exitOK, "sync", "--plan")
	for _, want := range []string{brand.Prefix + "environments", "shop-test-db · execute", "shop-test-db · list_tables"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("sync --plan does not show %q:\n%s", want, r.stdout)
		}
	}
	w.must(exitOK, "sync", "--yes-global")
	w.noSecretIn("after sync")

	// The map: one and the same skill for Claude Code and Codex, which OpenCode reads from Claude
	// Code's directory; the shop's environments and not the pay product's; no reference to a
	// secret.
	claudeMap := ".claude/skills/" + brand.Prefix + "environments"
	codexMap := ".agents/skills/" + brand.Prefix + "environments"
	maps := snapshot(t, w.home)
	if len(maps.under(claudeMap)) == 0 {
		t.Fatalf("no environment map in Claude Code:\n%s", r.stdout)
	}
	for p, n := range maps.under(claudeMap) {
		if path.Base(p) == brand.Home+".json" { // what was written where, for this tool
			continue
		}
		other, ok := maps[codexMap+strings.TrimPrefix(p, claudeMap)]
		if !ok || !bytes.Equal(n.data, other.data) {
			t.Errorf("Claude Code and Codex got different maps: %s", p)
		}
		if bytes.Contains(n.data, []byte("${secret:")) {
			t.Errorf("%s refers to a secret", p)
		}
	}
	if w.exists(".config/opencode/skills/" + brand.Prefix + "environments") {
		t.Error("OpenCode got a map of its own although it reads Claude Code's skills")
	}
	for _, env := range []string{"shop-dev", "shop-test", "shop-staging"} {
		if !w.exists(claudeMap + "/references/" + env + ".md") {
			t.Errorf("the map has no page for %s", env)
		}
	}
	if w.exists(claudeMap + "/references/pay-test.md") {
		t.Error("the map of a member of the shop has the pay product's environment")
	}
	// Environments, servers and databases arrive only as the map, the database's server only
	// behind the single entry.
	for _, code := range []string{"shop-test", "shop-test-app", "shop-test-mysql", "shop-test-db", "shop-staging-db"} {
		if w.exists(skillDir("claude", code)) || w.exists(skillDir("codex", code)) {
			t.Errorf("%s was delivered on its own", code)
		}
	}
	w.checkSingleEntry()

	// The single entry: the test database's query tool and nothing else of it; nothing of the
	// staging database; a call of a tool not given is refused, the query reaches the server.
	answers := w.serveMCP(
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"shop-test-db__execute","arguments":{"sql":"DELETE FROM orders"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"shop-staging-db__query","arguments":{"sql":"SELECT 1"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"shop-test-db__query","arguments":{"sql":"SELECT 1"}}}`,
	)
	var list struct {
		Tools []struct{ Name string }
	}
	if err := json.Unmarshal(answers[1], &list); err != nil {
		t.Fatalf("tools/list: %v %s", err, answers[1])
	}
	var db []string
	for _, tool := range list.Tools {
		if strings.HasPrefix(tool.Name, "shop-") {
			db = append(db, tool.Name)
		}
	}
	if !slices.Equal(db, []string{"shop-test-db__query"}) {
		t.Errorf("the single entry offers these tools of the databases: %v", db)
	}
	for _, id := range []int{2, 3} {
		var res struct {
			IsError bool `json:"isError"`
		}
		if json.Unmarshal(answers[id], &res) != nil || !res.IsError {
			t.Errorf("call %d of a tool the AI is not given: %s", id, answers[id])
		}
	}
	if !strings.Contains(string(answers[4]), "query ran") {
		t.Errorf("the query did not reach the database's server: %s", answers[4])
	}
	if hosts, _ := os.ReadFile(started); !slices.Equal(strings.Fields(string(hosts)), []string{"mysql.shop-test.example.com"}) {
		t.Errorf("database servers started: %q; want the test database's only", hosts)
	}
	if env, err := os.ReadFile(dump); err != nil || !slices.Contains(strings.Split(string(env), "\n"), "MYSQL_PASSWORD="+envSecrets["SHOP_TEST_DB_RO"]) {
		t.Errorf("the test database's server did not get its password: %v", err)
	}
	w.noSecretIn("after the single entry ran")

	w.checkDirectMode(started)

	// Uninstall leaves the home as it was.
	w.must(exitOK, "logout")
	w.must(exitOK, "uninstall")
	if d := diffTrees(before, snapshot(t, w.home).without(dataDir)); d != "" {
		t.Fatalf("after uninstall the home directory is not what it was:\n%s", d)
	}
	w.noSecretIn("after uninstall")
}

// importAndPublish connects the repository at url to the server, waits for the import, and
// publishes every resource, none of which may have a must-fix finding.
func importAndPublish(t *testing.T, srv *server, admin *browser, url string) {
	t.Helper()
	var source struct {
		ID       string `json:"id"`
		LastPull *struct {
			Result string `json:"result"`
			Failed int    `json:"failed"`
			Error  string `json:"error"`
		} `json:"last_pull"`
	}
	admin.call(http.MethodPost, "/api/v1/sources", map[string]any{"name": "resources", "url": url, "branch": "main"}, http.StatusCreated, &source)
	for deadline := time.Now().Add(60 * time.Second); source.LastPull == nil || source.LastPull.Result == "running"; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the repository was not pulled:\n%s", srv.log.String())
		}
		admin.call(http.MethodGet, "/api/v1/sources/"+source.ID, nil, http.StatusOK, &source)
	}
	if source.LastPull.Result != "ok" || source.LastPull.Failed != 0 {
		t.Fatalf("the pull: %+v", *source.LastPull)
	}
	var pending struct {
		Items []struct {
			Code   string `json:"code"`
			Checks struct {
				Blocking int `json:"blocking"`
			} `json:"checks"`
		}
	}
	admin.call(http.MethodGet, "/api/v1/resources?pending=true", nil, http.StatusOK, &pending)
	for _, r := range pending.Items {
		if r.Checks.Blocking > 0 {
			t.Errorf("%s: %d must-fix findings", r.Code, r.Checks.Blocking)
			continue
		}
		etag := admin.call(http.MethodGet, "/api/v1/resources/"+r.Code+"/draft", nil, http.StatusOK, nil)
		admin.call(http.MethodPost, "/api/v1/resources/"+r.Code+"/publish", map[string]any{}, http.StatusCreated, nil, "If-Match", etag)
	}
}

// checkDirectMode is mcp.mode = direct, where every MCP server the tools take natively gets an
// entry of its own that starts "rgd mcp run <code>", which filters nothing. The servers bound to
// the shop's test and staging databases get no such entry: the test one arrives as the skill of
// on-demand delivery, listing only its query tool, whose calls go through rgd mcp call; the
// staging one not at all. Run by hand (the AI in a shell, or an entry an older sync wrote), rgd
// mcp run starts neither, so their writing tools are out of the AI's reach either way. The
// servers bound to nothing (Jira, GitLab) keep their rgd mcp run entries.
func (w *world) checkDirectMode(started string) {
	t := w.t
	t.Helper()
	w.must(exitOK, "config", "set", "mcp.mode", "direct")
	w.must(exitOK, "sync", "--yes-global")
	w.noSecretIn("after the sync in direct mode")

	std, err := hujson.Standardize(w.read(".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	var claude struct {
		MCPServers map[string]struct{ Args []string } `json:"mcpServers"`
	}
	if err := json.Unmarshal(std, &claude); err != nil {
		t.Fatal(err)
	}
	var ours []string
	for name, e := range claude.MCPServers {
		if strings.HasPrefix(name, brand.Prefix) || name == brand.MCPEntry {
			ours = append(ours, name+": "+strings.Join(e.Args, " "))
		}
	}
	slices.Sort(ours)
	if want := []string{brand.Prefix + "gitlab: mcp run gitlab", brand.Prefix + "jira: mcp run jira"}; !slices.Equal(ours, want) {
		t.Errorf("Claude Code's entries in direct mode:\n  %s\nwant\n  %s", strings.Join(ours, "\n  "), strings.Join(want, "\n  "))
	}
	codex := string(w.read(".codex/config.toml"))
	for _, code := range []string{"shop-test-db", "shop-staging-db"} {
		if strings.Contains(codex, "[mcp_servers."+brand.Prefix+code+"]") {
			t.Errorf("Codex starts %s natively:\n%s", code, codex)
		}
	}
	if !strings.Contains(codex, `args = ["mcp", "run", "gitlab"]`) {
		t.Errorf("Codex does not start GitLab through rgd mcp run:\n%s", codex)
	}
	for _, tool := range []string{"claude", "codex"} {
		skill := string(w.read(skillDir(tool, "shop-test-db") + "/SKILL.md"))
		if !strings.Contains(skill, "mcp call shop-test-db") || !strings.Contains(skill, "`query`") ||
			strings.Contains(skill, "`execute`") || strings.Contains(skill, "`list_tables`") {
			t.Errorf("%s: the test database's skill:\n%s", tool, skill)
		}
		if w.exists(skillDir(tool, "shop-staging-db")) {
			t.Errorf("%s: the staging database was delivered", tool)
		}
	}

	// rgd mcp run, whoever starts it, starts neither database's server.
	before, _ := os.ReadFile(started)
	for _, code := range []string{"shop-test-db", "shop-staging-db"} {
		answers := w.mcpSession([]string{"mcp", "run", code},
			`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"execute","arguments":{"sql":"DELETE FROM orders"}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query","arguments":{"sql":"SELECT 1"}}}`,
		)
		if l := string(answers[1]); strings.Contains(l, `"execute"`) || strings.Contains(l, `"query"`) || strings.Contains(l, `"list_tables"`) {
			t.Errorf("rgd mcp run %s offers the server's tools: %s", code, l)
		}
		for _, id := range []int{2, 3} {
			var res struct {
				IsError bool `json:"isError"`
			}
			if json.Unmarshal(answers[id], &res) != nil || !res.IsError || !strings.Contains(string(answers[id]), "mcp serve") {
				t.Errorf("rgd mcp run %s, call %d: %s", code, id, answers[id])
			}
		}
	}
	if after, _ := os.ReadFile(started); !bytes.Equal(before, after) {
		t.Errorf("rgd mcp run started a database server: %q", after[len(before):])
	}

	// rgd mcp call, what the skill runs, gives the query and refuses the writing tool before
	// starting anything.
	if r := w.must(exitFailure, "mcp", "call", "shop-test-db", "execute", `{"sql":"DELETE FROM orders"}`); !strings.Contains(r.stderr, "writes") {
		t.Errorf("rgd mcp call shop-test-db execute:\n%s", r.stderr)
	}
	if after, _ := os.ReadFile(started); !bytes.Equal(before, after) {
		t.Errorf("rgd mcp call of the writing tool started the server: %q", after[len(before):])
	}
	if r := w.must(exitOK, "mcp", "call", "shop-test-db", "query", `{"sql":"SELECT 1"}`); !strings.Contains(r.stdout, "query ran") {
		t.Errorf("rgd mcp call shop-test-db query:\n%s", r.stdout)
	}
	w.noSecretIn("after rgd mcp run and call in direct mode")
}

// serveMCP runs the single entry the tools start, rgd mcp serve, sends it requests after the
// handshake and returns the result of each by its id.
func (w *world) serveMCP(requests ...string) map[int]json.RawMessage {
	w.t.Helper()
	return w.mcpSession([]string{"mcp", "serve"}, requests...)
}

// mcpSession runs rgd with args as an AI tool starts an MCP server, sends it requests after the
// handshake and returns the result of each by its id.
func (w *world) mcpSession(args []string, requests ...string) map[int]json.RawMessage {
	w.t.Helper()
	in := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"e2e","version":"1"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" + strings.Join(requests, "\n") + "\n"
	cmd := exec.Command(w.rgd, args...)
	cmd.Env, cmd.Dir = w.env, w.home
	// The input stays open until every answer is in: the single entry answers calls while
	// others are still running, and ends when the tool closes its input.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		w.t.Fatal(err)
	}
	var stdout, stderr lockedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	stdin.Write([]byte(in))
	answers := map[int]json.RawMessage{}
	for deadline := time.Now().Add(binary.StartTimeout(w.t) + 30*time.Second); len(answers) <= len(requests) && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		for _, line := range strings.Split(stdout.String(), "\n") {
			var m struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if json.Unmarshal([]byte(line), &m) == nil && m.ID != nil {
				answers[*m.ID] = m.Result
				if m.Result == nil {
					answers[*m.ID] = m.Error
				}
			}
		}
	}
	stdin.Close()
	if err := cmd.Wait(); err != nil || len(answers) <= len(requests) {
		w.t.Fatalf("rgd %s: %v, %d answers\n%s\n%s", strings.Join(args, " "), err, len(answers), stdout.String(), stderr.String())
	}
	for _, v := range envSecrets {
		if strings.Contains(stdout.String(), v) || strings.Contains(stderr.String(), v) {
			w.t.Errorf("rgd %s showed a secret", strings.Join(args, " "))
		}
	}
	return answers
}

// noSecretIn fails the test when a file in the home directory holds the value of a secret.
func (w *world) noSecretIn(when string) {
	w.t.Helper()
	for name, v := range envSecrets {
		if found := holding(w.t, w.home, v); len(found) != 0 {
			w.t.Errorf("%s, files in the home directory hold %s: %v", when, name, found)
		}
	}
}

// writeFakeNpx writes a stand-in for npx into dir, which the example repository's database
// servers are started with: it notes the database host it was started for in started, and runs
// the test binary as a stdio MCP server with the tools of mysqlTools that writes its
// environment to dump (see TestMain).
func writeFakeNpx(t *testing.T, dir, self, dump, started string) {
	t.Helper()
	file, script := "npx", fmt.Sprintf(`#!/bin/sh
echo "$MYSQL_HOST" >> '%s'
%s='%s' %s='%s' exec '%s'
`, started, fakeMCPDump, dump, fakeMCPTools, mysqlTools, self)
	if runtime.GOOS == "windows" {
		file = "npx.cmd"
		script = strings.ReplaceAll(fmt.Sprintf(`@echo off
echo %%MYSQL_HOST%%>>"%s"
set %s=%s
set %s=%s
"%s"
`, started, fakeMCPDump, dump, fakeMCPTools, mysqlTools, self), "\n", "\r\n")
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

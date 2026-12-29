// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package mcp

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v4"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/kind/kindtest"
	"github.com/code2rich/rigdepot/ext/resource"
)

var update = flag.Bool("update", false, "write testdata/golden from what the kind renders")

func TestMain(m *testing.M) { kindtest.Main(m) }

func TestKind(t *testing.T) { kindtest.Run(t, New(), "testdata") }

var opt = kind.RenderOptions{Prefix: "acme-", CLI: "acme"}

func parse(t *testing.T, code string) spec {
	t.Helper()
	s, err := New().Parse(resource.Ref{Kind: resource.KindMCP, Code: code}, os.DirFS("testdata/valid"))
	if err != nil {
		t.Fatal(err)
	}
	return s.(spec)
}

// deliver picks the form the way the core does and returns its artifacts, or nil when no form
// fits the tool.
func deliver(t *testing.T, s kind.Spec, caps adapter.Capabilities) []adapter.Artifact {
	t.Helper()
	for _, f := range New().Forms() {
		if !f.Needs.SatisfiedBy(caps) {
			continue
		}
		arts, err := f.Render(s, caps, opt)
		if errors.Is(err, kind.ErrNotApplicable) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		return arts
	}
	return nil
}

// A secret in env or headers reaches the adapter as a name, with the text in front of it, and
// never as the ${secret:…} text.
func TestSecretReferencesBecomeStructure(t *testing.T) {
	all := adapter.Capabilities{Skills: true, MCP: adapter.MCPCaps{Stdio: true, HTTP: true, EnvRef: true}}

	jira := parse(t, "jira")
	got := deliver(t, jira, all)
	want := []adapter.Artifact{adapter.MCPServer{
		Resource:  resource.Ref{Kind: resource.KindMCP, Code: "jira"},
		EntryName: "acme-jira",
		Transport: adapter.HTTP,
		URL:       "https://jira.example.com/mcp",
		Headers: map[string]adapter.Value{
			"Authorization": {Literal: "Bearer ", Secret: "JIRA_API_TOKEN"},
			"X-Client":      {Literal: "example-ai"},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("jira:\n got %#v\nwant %#v", got, want)
	}
	if !slices.Equal(jira.Secrets(), []string{"JIRA_API_TOKEN"}) {
		t.Errorf("jira refers to %v", jira.Secrets())
	}

	gitlab := parse(t, "gitlab")
	got = deliver(t, gitlab, all)
	want = []adapter.Artifact{adapter.MCPServer{
		Resource:  resource.Ref{Kind: resource.KindMCP, Code: "gitlab"},
		EntryName: "acme-gitlab",
		Transport: adapter.Stdio,
		Command:   "npx",
		Args:      []string{"-y", "@example/gitlab-mcp@1.4.2"},
		Env: map[string]adapter.Value{
			"GITLAB_TOKEN": {Secret: "GITLAB_TOKEN"},
			"GITLAB_URL":   {Literal: "https://gitlab.example.com"},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("gitlab:\n got %#v\nwant %#v", got, want)
	}
	if !slices.Equal(gitlab.Secrets(), []string{"GITLAB_TOKEN"}) {
		t.Errorf("gitlab refers to %v", gitlab.Secrets())
	}
}

// Every place a ${secret:…} must not be is refused, naming the place; every malformed reference
// in a place it may be is refused too. (The fixtures under testdata/invalid do the same through
// the core; this names the cases in one table.)
func TestSecretsOnlyWhereAllowed(t *testing.T) {
	server := func(lines string) string { return "meta: {name: x}\nserver:\n" + lines }
	cases := []struct {
		name, doc, field string
	}{
		{"in the URL", server("  type: http\n  url: https://x.example.com/${secret:JIRA_API_TOKEN}\n"), "server.url"},
		{"in the command", server("  type: stdio\n  command: ${secret:GITLAB_TOKEN}\n"), "server.command"},
		{"in an argument", server("  type: stdio\n  command: x\n  args: [--token, \"${secret:GITLAB_TOKEN}\"]\n"), "server.args.1"},
		{"in an environment variable's name", server("  type: stdio\n  command: x\n  env: {\"${secret:GITLAB_TOKEN}\": a}\n"), "server.env.${secret:GITLAB_TOKEN}"},
		{"in a field of its own", server("  type: stdio\n  command: x\n  x-token: ${secret:GITLAB_TOKEN}\n"), "server.x-token"},
		{"in a tool", server("  type: stdio\n  command: x\n") + "tools: [{name: \"${secret:A_B}\"}]\n", "tools.0.name"},
		{"in the middle of a header", server("  type: http\n  url: https://x.example.com\n  headers: {A: \"${secret:JIRA_API_TOKEN} x\"}\n"), "server.headers.A"},
		{"twice in a header", server("  type: http\n  url: https://x.example.com\n  headers: {A: \"${secret:A_B}${secret:A_B}\"}\n"), "server.headers.A"},
		{"with a malformed name", server("  type: stdio\n  command: x\n  env: {A: \"${secret:1A}\"}\n"), "server.env.A"},
		{"with an empty name", server("  type: stdio\n  command: x\n  env: {A: \"${secret:}\"}\n"), "server.env.A"},
		{"not closed", server("  type: stdio\n  command: x\n  env: {A: \"${secret:A_B\"}\n"), "server.env.A"},
		{"not closed before a good one", server("  type: stdio\n  command: x\n  env: {A: \"${secret:A ${secret:A_B}\"}\n"), "server.env.A"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := New().Parse(resource.Ref{Kind: resource.KindMCP, Code: "probe"}, fstest.MapFS{"probe.yaml": {Data: []byte(c.doc)}})
			if err == nil || !strings.Contains(err.Error(), c.field+":") {
				t.Errorf("Parse: %v; want a refusal naming %s", err, c.field)
			}
		})
	}
}

// A secret in a header goes to the server with every request: over plain http to another
// computer it can be read on the way, so that is refused. On this computer it is not.
func TestSecretHeadersNeedHTTPSOffThisComputer(t *testing.T) {
	doc := func(url, header string) string {
		return "meta: {name: x}\nserver:\n  type: http\n  url: " + url + "\n  headers: {A: \"" + header + "\"}\n"
	}
	cases := []struct {
		name, url, header string
		refused           bool
	}{
		{"http to another computer", "http://jira.example.com/mcp", "Bearer ${secret:JIRA_API_TOKEN}", true},
		{"HTTP in capitals", "HTTP://jira.example.com/mcp", "${secret:JIRA_API_TOKEN}", true},
		{"http to a private address", "http://10.0.0.5:8080/mcp", "${secret:JIRA_API_TOKEN}", true},
		{"http to a name that only looks local", "http://localhost.example.com/mcp", "${secret:JIRA_API_TOKEN}", true},
		{"https", "https://jira.example.com/mcp", "Bearer ${secret:JIRA_API_TOKEN}", false},
		{"http to localhost", "http://localhost:8808/mcp", "${secret:JIRA_API_TOKEN}", false},
		{"http to a .localhost name", "http://mcp.localhost/mcp", "${secret:JIRA_API_TOKEN}", false},
		{"http to 127.0.0.1", "http://127.0.0.1:8808/mcp", "${secret:JIRA_API_TOKEN}", false},
		{"http to another loopback address", "http://127.1.2.3/mcp", "${secret:JIRA_API_TOKEN}", false},
		{"http to ::1", "http://[::1]:8808/mcp", "${secret:JIRA_API_TOKEN}", false},
		{"http without a secret", "http://jira.example.com/mcp", "example-ai", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := New().Parse(resource.Ref{Kind: resource.KindMCP, Code: "probe"},
				fstest.MapFS{"probe.yaml": {Data: []byte(doc(c.url, c.header))}})
			switch {
			case c.refused && (err == nil || !strings.Contains(err.Error(), "server.url:") || !strings.Contains(err.Error(), "JIRA_API_TOKEN")):
				t.Errorf("Parse: %v; want a refusal naming server.url and the secret", err)
			case !c.refused && err != nil:
				t.Errorf("Parse: %v; want it accepted", err)
			}
		})
	}
}

// Which form each server takes, by what the tool supports and how the server is meant to be
// delivered.
func TestFormsByToolAndDelivery(t *testing.T) {
	var (
		everything = adapter.Capabilities{Skills: true, Commands: true, Agents: true, MCP: adapter.MCPCaps{Stdio: true, HTTP: true, EnvRef: true}}
		skillsOnly = adapter.Capabilities{Skills: true}
		mcpOnly    = adapter.Capabilities{MCP: adapter.MCPCaps{Stdio: true, HTTP: true}}
		stdioSkill = adapter.Capabilities{Skills: true, MCP: adapter.MCPCaps{Stdio: true}}
		httpSkill  = adapter.Capabilities{Skills: true, MCP: adapter.MCPCaps{HTTP: true}}
	)
	// "server" is the native entry; "skill" the on-demand skill; "fallback" the same skill
	// marked as a fallback; "" nothing.
	cases := []struct {
		code string
		caps adapter.Capabilities
		want string
	}{
		{"jira", everything, "server"},
		{"jira", httpSkill, "server"},
		{"jira", stdioSkill, "fallback"},
		{"jira", skillsOnly, "fallback"},
		{"jira", adapter.Capabilities{MCP: adapter.MCPCaps{Stdio: true}}, ""},
		{"gitlab", everything, "server"},
		{"gitlab", stdioSkill, "server"},
		{"gitlab", httpSkill, ""}, // lists no tools, so no skill could help
		{"wiki-search", everything, "skill"},
		{"wiki-search", skillsOnly, "skill"},
		{"wiki-search", mcpOnly, ""},
		{"build-events", everything, "fallback"},
		{"build-events", mcpOnly, ""},
	}
	for _, c := range cases {
		arts := deliver(t, parse(t, c.code), c.caps)
		got := ""
		switch {
		case len(arts) == 0:
		case len(arts) > 1:
			got = "several"
		default:
			switch a := arts[0].(type) {
			case adapter.MCPServer:
				got = "server"
			case adapter.SkillDir:
				got = "skill"
				if a.Degraded == AsSkill {
					got = "fallback"
				}
			}
		}
		if got != c.want {
			t.Errorf("%s for a tool with %+v: %q, want %q", c.code, c.caps, got, c.want)
		}
	}
}

// The skill of on-demand delivery tells the AI how to call the tools and nothing about how the
// server is reached. The golden files are the review of its text: go test -run Golden -update.
func TestOnDemandSkillGolden(t *testing.T) {
	for _, c := range []struct {
		code string
		caps adapter.Capabilities
	}{
		{"wiki-search", adapter.Capabilities{Skills: true}},
		{"jira", adapter.Capabilities{Skills: true}},
	} {
		t.Run(c.code, func(t *testing.T) {
			arts := deliver(t, parse(t, c.code), c.caps)
			if len(arts) != 1 {
				t.Fatalf("%d artifacts", len(arts))
			}
			sd := arts[0].(adapter.SkillDir)
			if len(sd.Files) != 1 || sd.Files[0].Path != "SKILL.md" {
				t.Fatalf("files %v, want just SKILL.md", sd.Files)
			}
			data := sd.Files[0].Data

			golden := filepath.Join("testdata", "golden", c.code+".SKILL.md")
			if *update {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, want) {
				t.Errorf("SKILL.md differs from %s:\n%s", golden, data)
			}

			var front struct{ Name, Description string }
			body, ok := bytes.CutPrefix(data, []byte("---\n"))
			fm, _, ok2 := bytes.Cut(body, []byte("\n---\n"))
			if !ok || !ok2 {
				t.Fatalf("no front matter:\n%s", data)
			}
			if err := yaml.Unmarshal(fm, &front); err != nil {
				t.Fatal(err)
			}
			if front.Name != "acme-"+c.code || front.Description == "" {
				t.Errorf("front matter %+v, want the skill named after its directory", front)
			}
			if !bytes.Contains(data, []byte("acme mcp call "+c.code+" <tool>")) {
				t.Errorf("the skill does not say how to call the tools:\n%s", data)
			}
			for _, leak := range []string{"${secret:", "_TOKEN", ".example.com"} {
				if bytes.Contains(data, []byte(leak)) {
					t.Errorf("the skill holds %q; how the server is reached and its secrets are not the AI's business", leak)
				}
			}
		})
	}
}

func TestSkillNeedsTheNameOfTheCommandLine(t *testing.T) {
	_, err := asOnDemandSkill(parse(t, "wiki-search"), adapter.Capabilities{Skills: true}, kind.RenderOptions{Prefix: "acme-"})
	if err == nil || errors.Is(err, kind.ErrNotApplicable) {
		t.Errorf("rendering without RenderOptions.CLI: %v; want a failure, not a skill that names no program", err)
	}
}

func TestLongDescriptionsAreCut(t *testing.T) {
	s := parse(t, "wiki-search")
	s.summary = strings.Repeat("长", 2000)
	arts, err := asOnDemandSkill(s, adapter.Capabilities{Skills: true}, opt)
	if err != nil {
		t.Fatal(err)
	}
	data := arts[0].(adapter.SkillDir).Files[0].Data
	var front struct{ Description string }
	fm, _, _ := bytes.Cut(bytes.TrimPrefix(data, []byte("---\n")), []byte("\n---\n"))
	if err := yaml.Unmarshal(fm, &front); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(front.Description)); n != maxDescription || !strings.HasSuffix(front.Description, "…") {
		t.Errorf("description has %d characters, want %d ending in an ellipsis", n, maxDescription)
	}
}

// A server bound to an environment and a database hands both over through its connection and
// refers to both, so that the core checks they are in the repository and that the database
// belongs to the environment; each tool says which argument carries its statement. The tier
// stays empty: the kind cannot know it.
func TestBindingReachesTheConnection(t *testing.T) {
	db := parse(t, "shop-db")
	conn := db.Connection()
	if conn.Environment != "shop-test" || conn.Database != "shop-test-mysql" || conn.Tier != "" {
		t.Errorf("environment %q, database %q, tier %q; want shop-test, shop-test-mysql and no tier", conn.Environment, conn.Database, conn.Tier)
	}
	wantTools := []kind.ConnectionTool{
		{Name: "query", Summary: "执行一条查询", Statement: "sql"},
		{Name: "list_tables", Summary: "列出表"},
		{Name: "execute", Summary: "执行写语句", Writes: true},
	}
	if !reflect.DeepEqual(conn.Tools, wantTools) {
		t.Errorf("tools:\n got %+v\nwant %+v", conn.Tools, wantTools)
	}
	if !slices.Equal(db.Refs(), []string{"shop-test", "shop-test-mysql"}) {
		t.Errorf("refers to %v, want the environment and the database", db.Refs())
	}

	bound := func(doc string) spec {
		t.Helper()
		s, err := New().Parse(resource.Ref{Kind: resource.KindMCP, Code: "probe"}, fstest.MapFS{"probe.yaml": {Data: []byte("meta: {name: x}\nserver: {type: stdio, command: x}\n" + doc)}})
		if err != nil {
			t.Fatal(err)
		}
		return s.(spec)
	}
	logs := bound("env: shop-test\n")
	if c := logs.Connection(); c.Environment != "shop-test" || c.Database != "" || !slices.Equal(logs.Refs(), []string{"shop-test"}) {
		t.Errorf("bound to an environment only: environment %q, database %q, refers to %v", c.Environment, c.Database, logs.Refs())
	}
}

// The new fields are optional and change nothing for a server that does not use them: no
// binding, no references, no statement, and the same artifacts as before.
func TestServersWithoutABindingAreUnchanged(t *testing.T) {
	entries, err := os.ReadDir("testdata/valid")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		code := strings.TrimSuffix(e.Name(), ".yaml")
		if code == "shop-db" {
			continue
		}
		s := parse(t, code)
		c := s.Connection()
		if c.Environment != "" || c.Database != "" || c.Tier != "" || s.Refs() != nil {
			t.Errorf("%s: environment %q, database %q, tier %q, refers to %v; want none", code, c.Environment, c.Database, c.Tier, s.Refs())
		}
		for _, tl := range c.Tools {
			if tl.Statement != "" {
				t.Errorf("%s: tool %s has the statement %q", code, tl.Name, tl.Statement)
			}
		}
	}
	// gitlab is the stdio server of TestSecretReferencesBecomeStructure, parsed the same with
	// and without an environment: the binding is not part of what the tool is given.
	gitlab, err := os.ReadFile("testdata/valid/gitlab.yaml")
	if err != nil {
		t.Fatal(err)
	}
	all := adapter.Capabilities{Skills: true, MCP: adapter.MCPCaps{Stdio: true, HTTP: true, EnvRef: true}}
	plain := deliver(t, parse(t, "gitlab"), all)
	withEnv, err := New().Parse(resource.Ref{Kind: resource.KindMCP, Code: "gitlab"}, fstest.MapFS{"gitlab.yaml": {Data: append(slices.Clone(gitlab), "\nenv: shop-dev\n"...)}})
	if err != nil {
		t.Fatal(err)
	}
	if got := deliver(t, withEnv, all); !reflect.DeepEqual(got, plain) {
		t.Errorf("bound to an environment, gitlab is delivered as\n%#v\nwant\n%#v", got, plain)
	}
}

// Parse checks the binding itself as well, for a Parse that no schema ran before.
func TestParseRefusesAMalformedBinding(t *testing.T) {
	cases := []struct{ name, doc, field string }{
		{"a database without its environment", "database: shop-test-mysql\n", "env"},
		{"an environment that is not a code", "env: Shop Test\n", "env"},
		{"a database that is not a code", "env: shop-test\ndatabase: shop_test\n", "database"},
		{"a blank statement", "tools: [{name: query, statement: \" \"}]\n", "tools.0.statement"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := New().Parse(resource.Ref{Kind: resource.KindMCP, Code: "probe"}, fstest.MapFS{"probe.yaml": {Data: []byte("meta: {name: x}\nserver: {type: stdio, command: x}\n" + c.doc)}})
			if err == nil || !strings.Contains(err.Error(), c.field+":") {
				t.Errorf("Parse: %v; want a refusal naming %s", err, c.field)
			}
		})
	}
}

// The skill lists only the tools the core does not hide (RenderOptions.Hidden): the AI reads the
// same tools rgd mcp call answers with.
func TestSkillLeavesOutHiddenTools(t *testing.T) {
	s := parse(t, "shop-db")
	o := opt
	o.Hidden = func(tool string) bool { return tool != "query" }
	arts, err := asFallbackSkill(s, adapter.Capabilities{Skills: true}, o)
	if err != nil {
		t.Fatal(err)
	}
	data := string(arts[0].(adapter.SkillDir).Files[0].Data)
	if !strings.Contains(data, "- `query`: 执行一条查询") {
		t.Errorf("the tool the AI is given is not listed:\n%s", data)
	}
	for _, hidden := range []string{"`list_tables`", "`execute`", "changes data"} {
		if strings.Contains(data, hidden) {
			t.Errorf("the skill lists %s, which is hidden:\n%s", hidden, data)
		}
	}

	all, err := asFallbackSkill(s, adapter.Capabilities{Skills: true}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if data := string(all[0].(adapter.SkillDir).Files[0].Data); !strings.Contains(data, "`execute`") || !strings.Contains(data, "`list_tables`") {
		t.Errorf("without Hidden every tool is listed:\n%s", data)
	}
}

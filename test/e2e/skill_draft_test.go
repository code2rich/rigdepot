// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/internal/brand"
)

func TestSkillDraftIntake(t *testing.T) {
	w := newWorld(t)
	srv := startServer(t, t.TempDir())
	b := srv.firstAdmin(t)
	w.login(srv, b)

	source := filepath.Join(t.TempDir(), "trial-skill")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const original = "---\nname: trial-skill\ndescription: Use when validating skill intake.\n---\n\nRun the designated validation.\n"
	write("SKILL.md", original)
	write(".env", "SECRET=ignored-example")
	const draftPath = "/api/v1/resources/trial-skill/draft"

	for _, dir := range []string{".agents/skills", ".claude/skills"} {
		if err := os.MkdirAll(w.path(dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	call := func(name string, args map[string]string) (map[string]any, string) {
		t.Helper()
		req, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args},
		})
		if err != nil {
			t.Fatal(err)
		}
		r := w.mustInput(exitOK, string(req)+"\n", "mcp", "skills", "--draft-source", source, "--draft-source", w.path(".agents/skills"), "--draft-source", w.path(".claude/skills"),
			"--allow-install", "--allow-draft-update")
		var reply struct {
			Result struct {
				Structured map[string]any `json:"structuredContent"`
				IsError    bool           `json:"isError"`
				Content    []struct{ Text string }
			}
		}
		if err := json.Unmarshal([]byte(r.stdout), &reply); err != nil {
			t.Fatal(err)
		}
		if reply.Result.IsError && len(reply.Result.Content) != 0 {
			return nil, reply.Result.Content[0].Text
		}
		if reply.Result.Structured == nil {
			t.Fatalf("unexpected reply: %s", r.stdout)
		}
		return reply.Result.Structured, ""
	}
	preview := func() map[string]any {
		t.Helper()
		res, issue := call("rgd_skill_draft_preview", map[string]string{"source": source})
		if issue != "" || res["can_submit"] != true {
			t.Fatalf("preview: %v %s", res, issue)
		}
		return res
	}
	submit := func(plan map[string]any) (map[string]any, string) {
		t.Helper()
		return call("rgd_skill_draft_submit", map[string]string{"source": source, "plan_id": plan["plan_id"].(string)})
	}
	p := preview()
	if skipped, _ := p["skipped"].([]any); len(skipped) != 1 || skipped[0] != ".env" {
		t.Fatalf("the preview must name the files it leaves out: %v", p["skipped"])
	}
	if _, issue := call("rgd_skill_draft_preview", map[string]string{"source": t.TempDir()}); !strings.Contains(issue, "outside") {
		t.Fatalf("a directory that is not allowed was read: %q", issue)
	}
	if p["scope"] != "me" || p["policy"] != "optional" || len(p["files"].([]any)) != 2 {
		t.Fatalf("preview must declare generated metadata and exclude local secrets: %v", p)
	}
	if status, _ := b.do(http.MethodGet, draftPath, "", nil); status != http.StatusNotFound {
		t.Fatalf("preview wrote a draft: %d", status)
	}
	write("SKILL.md", original+"\nA different revision.\n")
	if _, issue := submit(p); !strings.Contains(issue, "changed") {
		t.Fatalf("stale preview can be submitted: %q", issue)
	}
	write("SKILL.md", original)
	res, issue := submit(preview())
	if issue != "" || res["status"] != "draft" || res["review_url"] != srv.url+"/manage/resources/trial-skill" {
		t.Fatalf("submit: %v %s", res, issue)
	}
	var draft map[string]any
	b.get(draftPath, &draft)
	if draft["etag"] != res["etag"] || draft["digest"] != res["digest"] {
		t.Fatalf("created draft does not match read-back: %v %v", res, draft)
	}
	got, issue := call("rgd_skill_draft_get", map[string]string{"code": "trial-skill"})
	if issue != "" {
		t.Fatalf("draft lookup: %s", issue)
	}
	currentResource, ok := got["resource"].(map[string]any)
	if !ok || currentResource["status"] != "draft" || currentResource["scope"] != "me" {
		t.Fatalf("unexpected resource: %v", got)
	}
	currentDraft, ok := got["draft"].(map[string]any)
	if !ok || currentDraft["digest"] != res["digest"] || len(currentDraft["files"].([]any)) != 2 {
		t.Fatalf("unexpected draft: %v", got)
	}
	if _, issue := call("rgd_skill_draft_get", map[string]string{"code": "../invalid"}); issue == "" {
		t.Fatal("draft lookup accepted an invalid code")
	}
	if _, issue := call("rgd_skill_draft_get", map[string]string{"code": "missing-skill"}); issue == "" {
		t.Fatal("draft lookup accepted a missing resource")
	}
	if status, _ := b.do(http.MethodGet, "/api/v1/catalog/trial-skill", "", nil); status != http.StatusNotFound {
		t.Fatalf("draft unexpectedly published: %d", status)
	}
	write("SKILL.md", original+"\nA second draft.\n")
	p = preview()
	if _, issue := submit(p); !strings.Contains(issue, "resource.code_taken") {
		t.Fatalf("duplicate draft intake was not refused: %q", issue)
	}
	if status, out := b.do(http.MethodPost, "/api/v1/resources/trial-skill/publish", "{}", map[string]string{"If-Match": res["etag"].(string)}); status != http.StatusCreated {
		t.Fatalf("publish isolated draft: %d %s", status, out)
	}
	if _, issue := submit(p); !strings.Contains(issue, "resource.code_taken") {
		t.Fatalf("intake edited a previously published skill: %q", issue)
	}
	if status, _ := b.do(http.MethodGet, draftPath, "", nil); status != http.StatusNotFound {
		t.Fatalf("intake created another draft on an existing resource: %d", status)
	}

	w.must(exitOK, "enable", "trial-skill")
	install := func(tool string) {
		t.Helper()
		plan, issue := call("rgd_skill_plan", map[string]string{"code": "trial-skill", "tool": tool})
		if issue != "" {
			t.Fatalf("install plan for %s: %s", tool, issue)
		}
		applied, issue := call("rgd_skill_apply", map[string]string{"code": "trial-skill", "tool": tool, "plan_id": plan["plan_id"].(string)})
		if issue != "" || applied["applied"] != true {
			t.Fatalf("install %s: %v %s", tool, applied, issue)
		}
	}
	install("codex")
	install("claude-code")
	edit := func(dir, body string) {
		t.Helper()
		if err := os.WriteFile(w.path(dir+"/"+brand.Prefix+"trial-skill/SKILL.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	codexArgs := map[string]string{"code": "trial-skill", "tool": "codex"}
	claudeArgs := map[string]string{"code": "trial-skill", "tool": "claude-code"}
	edit(".agents/skills", original+"\nCodex edits.\n")
	edit(".claude/skills", original+"\nClaude Code edits.\n")
	if err := os.WriteFile(w.path(".agents/skills/"+brand.Prefix+"trial-skill/.env"), []byte("DO_NOT_UPLOAD=local"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]string{codexArgs, claudeArgs} {
		out, issue := call("rgd_skill_update_preview", args)
		if issue != "" || out["base_version"] != float64(1) || out["scope"] != "me" || len(out["changes"].([]any)) != 1 {
			t.Fatalf("update preview: %v %s", out, issue)
		}
		args["plan_id"] = out["plan_id"].(string)
	}
	edit(".agents/skills", original+"\nChanged after approval.\n")
	if _, issue := call("rgd_skill_update_submit", codexArgs); !strings.Contains(issue, "changed") {
		t.Fatalf("accepted stale local preview: %q", issue)
	}
	edit(".agents/skills", original+"\nCodex edits.\n")
	update, issue := call("rgd_skill_update_submit", codexArgs)
	if issue != "" || update["base_version"] != float64(1) || update["status"] != "draft" {
		t.Fatalf("submit update: %v %s", update, issue)
	}
	if _, issue := call("rgd_skill_update_submit", claudeArgs); !strings.Contains(issue, "already has a draft") {
		t.Fatalf("another local copy overwrote the open draft: %q", issue)
	}
	b.get(draftPath, &draft)
	if draft["digest"] != update["digest"] || len(draft["files"].([]any)) != 2 || draft["meta"].(map[string]any)["scope"] != "me" {
		t.Fatalf("update draft read-back: %v", draft)
	}
	if status, content := b.do(http.MethodGet, draftPath+"/file?path=SKILL.md", "", nil); status != http.StatusOK || string(content) != original+"\nCodex edits.\n" {
		t.Fatalf("draft skill contents: %d %s", status, content)
	}
	var published map[string]any
	b.get("/api/v1/catalog/trial-skill", &published)
	if published["version"] != float64(1) {
		t.Fatalf("MCP advanced the live release: %v", published)
	}
	if status, out := b.do(http.MethodPost, "/api/v1/resources/trial-skill/publish", "{}", map[string]string{"If-Match": update["etag"].(string)}); status != http.StatusCreated {
		t.Fatalf("publish reviewed update: %d %s", status, out)
	}
	if _, issue := call("rgd_skill_update_submit", claudeArgs); !strings.Contains(issue, "differs from the live release") {
		t.Fatalf("accepted a v1 edit after v2 publication: %q", issue)
	}
}

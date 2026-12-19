// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/apiclient"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/bundle"
	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/localconfig"
	"github.com/code2rich/rigdepot/internal/mcprun"
)

type skillUpdatePlan struct {
	Code        string            `json:"code"`
	Tool        string            `json:"tool"`
	BaseVersion int               `json:"base_version"`
	Server      string            `json:"server"`
	Account     string            `json:"account"`
	Scope       apiclient.Scope   `json:"scope"`
	Changes     []skillUpdateFile `json:"changes"`
	Skipped     []string          `json:"skipped"` // local files that are not uploaded
	PlanID      string            `json:"plan_id"`

	key []byte // what PlanID is bound to
}

type skillUpdateFile struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

func (s skillMCP) updateTools() []mcprun.LocalTool {
	return []mcprun.LocalTool{
		skillTool("rgd_skill_update_preview", "Preview local edits to an uploaded, published skill with no open server draft. Show the file changes, base version and destination before asking for approval.",
			true, false, func(ctx context.Context, in skillArgs) (any, error) {
				_, _, _, plan, err := s.planSkillUpdate(ctx, in)
				return plan, err
			}),
		skillTool("rgd_skill_update_submit", "Submit the exact approved local edit preview as a draft. Requires the same published version and no open draft; publication requires separate review.",
			false, true, s.submitSkillUpdate),
	}
}

func (s skillMCP) planSkillUpdate(ctx context.Context, in skillArgs) (*apiclient.ClientWithResponses, []byte, string, skillUpdatePlan, error) {
	plan := skillUpdatePlan{Code: in.Code, Tool: in.Tool, Skipped: []string{}}
	server := s.local.cfg.String(localconfig.KeyServer)
	if server == "" {
		return nil, nil, "", plan, fmt.Errorf("run %s login before submitting a skill update", brand.CLI)
	}
	creds, client, err := s.app.signedIn(s.local.cfg, server)
	if err != nil {
		return nil, nil, "", plan, err
	}
	res, err := client.GetResourceWithResponse(ctx, in.Code)
	if err != nil {
		return nil, nil, "", plan, err
	}
	if err := apiclient.Check(res.HTTPResponse, res.Body); err != nil {
		return nil, nil, "", plan, err
	}
	r := res.JSON200
	if r == nil || r.Kind != resource.KindSkill {
		return nil, nil, "", plan, errors.New("the server did not return a managed skill")
	}
	if r.Origin == apiclient.OriginRepo {
		return nil, nil, "", plan, errors.New("this skill comes from Git; export a patch and submit it through the source repository")
	}
	if r.Origin != apiclient.OriginUpload || r.Status != apiclient.ResourceStatusPublished || r.Version == nil || *r.Version < 1 || r.Etag == "" {
		return nil, nil, "", plan, errors.New("the skill must be an uploaded and published resource")
	}
	if r.HasDraft {
		return nil, nil, "", plan, errors.New("the server already has a draft; review it before submitting another update")
	}
	entry, base, local, err := s.readManagedSkill(ctx, in, func(f fs.FS, local []string) fs.FS {
		return uploadFS{FS: f, skipped: &plan.Skipped, skip: func(p string) bool { return skipSkillUpdatePath(p, local) }}
	})
	if err != nil {
		return nil, nil, "", plan, err
	}
	if _, err := s.uploads.resolve(s.app.nativePath(s.local, entry.Path)); err != nil {
		return nil, nil, "", plan, err
	}
	if base.Source.Type != desired.SourceServer || base.Source.URL != creds.Server || entry.Version != *r.Version {
		return nil, nil, "", plan, errors.New("the installed baseline differs from the live release; preserve your edits and reconcile them with the current version")
	}
	data, changes, err := prepareSkillUpdate(base.Files, local, entry.Local)
	if err != nil {
		return nil, nil, "", plan, err
	}
	plan.BaseVersion, plan.Server, plan.Account, plan.Scope, plan.Changes = entry.Version, creds.Server, creds.Username, r.Scope, changes
	content := sha256.Sum256(data)
	plan.key, _ = json.Marshal([]any{in.Code, in.Tool, creds.Server, creds.UserID, entry.Version, entry.Digest, r.Etag, content})
	plan.PlanID = planID(plan.key, time.Now())
	return client, data, r.Etag, plan, nil
}

func prepareSkillUpdate(base []adapter.File, local *bundle.Files, devicePaths []string) ([]byte, []skillUpdateFile, error) {
	if _, err := local.Stat("SKILL.md"); err != nil {
		return nil, nil, errors.New("the installed skill must still contain SKILL.md")
	}
	before := make(map[string]adapter.File, len(base))
	after := make(map[string]adapter.File, len(local.Paths()))
	for _, file := range base {
		before[file.Path] = file
		// Preserve released files that the native edit flow deliberately skips.
		if skipSkillUpdatePath(file.Path, devicePaths) {
			after[file.Path] = file
		}
	}
	for _, name := range local.Paths() {
		data, err := local.ReadFile(name)
		if err != nil {
			return nil, nil, err
		}
		info, err := local.Stat(name)
		if err != nil {
			return nil, nil, err
		}
		after[name] = adapter.File{Path: name, Data: data, Exec: info.Mode()&0o111 != 0}
	}
	var changes []skillUpdateFile
	for _, name := range slices.Sorted(maps.Keys(after)) {
		prior, exists := before[name]
		file := after[name]
		if !bytes.Equal(prior.Data, file.Data) {
			if err := checkUploadFile(name, file.Data); err != nil {
				return nil, nil, err
			}
		}
		switch {
		case !exists:
			changes = append(changes, skillUpdateFile{name, "add"})
		case prior.Exec != file.Exec || !bytes.Equal(prior.Data, file.Data):
			changes = append(changes, skillUpdateFile{name, "modify"})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(before)) {
		if _, exists := after[name]; !exists {
			changes = append(changes, skillUpdateFile{name, "delete"})
		}
	}
	if len(changes) == 0 {
		return nil, nil, errors.New("there are no skill edits to submit")
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(after)) {
		file := after[name]
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		mode := fs.FileMode(0o644)
		if file.Exec {
			mode = 0o755
		}
		header.SetMode(mode)
		dst, err := writer.CreateHeader(header)
		if err != nil {
			return nil, nil, err
		}
		if _, err := dst.Write(file.Data); err != nil {
			return nil, nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, nil, err
	}
	return archive.Bytes(), changes, nil
}

func skipSkillUpdatePath(name string, devicePaths []string) bool {
	if ignoreSkillPatchPath(name, devicePaths) {
		return true
	}
	for part := range strings.SplitSeq(name, "/") {
		if ignoreUploadName(part) {
			return true
		}
	}
	return false
}

func (s skillMCP) submitSkillUpdate(ctx context.Context, in skillArgs) (any, error) {
	client, data, etag, plan, err := s.planSkillUpdate(ctx, in)
	if err != nil {
		return nil, err
	}
	if !planCurrent(in.PlanID, plan.key, time.Now()) {
		return nil, errPlanStale
	}
	res, err := client.UpdateSkillDraftWithBodyWithResponse(ctx, in.Code, &apiclient.UpdateSkillDraftParams{
		BaseVersion: plan.BaseVersion, IfMatch: &etag,
	}, "application/octet-stream", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if res.StatusCode() == http.StatusPreconditionFailed {
		return nil, errors.New("the published version or draft changed during submission; preview the update again")
	}
	if err := apiclient.Check(res.HTTPResponse, res.Body); err != nil {
		return nil, err
	}
	if res.JSON200 == nil || res.JSON200.BaseVersion == nil || *res.JSON200.BaseVersion != plan.BaseVersion {
		return nil, fmt.Errorf("the server did not confirm a draft based on version %d", plan.BaseVersion)
	}
	return map[string]any{
		"code": plan.Code, "status": "draft", "base_version": plan.BaseVersion,
		"digest": res.JSON200.Digest, "etag": res.JSON200.Etag, "checks": res.JSON200.Checks,
		"review_url": strings.TrimRight(plan.Server, "/") + "/manage/resources/" + url.PathEscape(plan.Code),
	}, nil
}

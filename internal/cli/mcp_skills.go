// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/apiclient"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/i18n/msg"
	"github.com/code2rich/rigdepot/internal/localconfig"
	"github.com/code2rich/rigdepot/internal/mcprun"
	"github.com/code2rich/rigdepot/internal/sandbox"
	"github.com/code2rich/rigdepot/internal/sync"
)

func init() { register("mcp", newMCPSkillsCmd) }

func newMCPSkillsCmd(a *app) *cobra.Command {
	var src sourceFlags
	var allowInstall, allowDraftUpdate bool
	var draftSources []string
	cmd := &cobra.Command{
		Use:   "skills",
		Short: a.p.T(msg.MCPSkillsShort),
		Args:  a.noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			l, err := a.local()
			if err != nil {
				return err
			}
			s := skillMCP{app: a, local: l, src: src}
			tools := s.tools(allowInstall)
			if allowDraftUpdate && len(draftSources) == 0 {
				return errors.New("--allow-draft-update needs --draft-source: the directories whose skills may be uploaded")
			}
			if len(draftSources) > 0 {
				if src.repo != "" {
					return fmt.Errorf("--draft-source needs the authenticated %s server", brand.Name)
				}
				if s.uploads, err = openUploadDirs(draftSources); err != nil {
					return err
				}
				tools = append(tools, s.draftTools()...)
			}
			if allowDraftUpdate {
				tools = append(tools, s.updateTools()...)
			}
			return mcprun.ServeLocal(cmd.Context(), brand.CLILong+"-skills", tools, mcprun.Options{
				Stdin: a.env.Stdin, Stdout: a.env.Stdout, Stderr: a.env.Stderr, Version: apiclient.Version(),
			})
		},
	}
	a.addSourceFlags(cmd, &src)
	cmd.Flags().BoolVar(&allowInstall, "allow-install", false, a.p.T(msg.MCPSkillsAllowInstall))
	cmd.Flags().BoolVar(&allowDraftUpdate, "allow-draft-update", false, a.p.T(msg.MCPSkillsAllowDraftUpdate))
	cmd.Flags().StringArrayVar(&draftSources, "draft-source", nil, a.p.T(msg.MCPSkillsDraftSource))
	return cmd
}

type skillMCP struct {
	app   *app
	local *local
	src   sourceFlags
	// uploads is what --draft-source allows to be sent to the server.
	uploads uploadDirs
}

type skillArgs struct {
	Code   string `json:"code"`
	Tool   string `json:"tool"`
	PlanID string `json:"plan_id,omitempty"`
}

func (s skillMCP) tools(allowInstall bool) []mcprun.LocalTool {
	list := mcprun.LocalTool{
		Name: "rgd_skills_list", Description: fmt.Sprintf("List skills visible in the configured %s source and their activation state.", brand.Name),
		InputSchema: map[string]any{"type": "object", "additionalProperties": false}, ReadOnly: true, Call: s.list,
	}
	plan := skillTool("rgd_skill_plan", "Preview installing or updating one enabled skill in one supported local agent. The plan changes no agent files.",
		true, false, s.plan)
	export := skillTool("rgd_skill_export_patch",
		"Save a private local Git patch for one managed skill against its verified installed baseline. The result contains paths and metadata; review the patch before sharing.",
		false, false, s.export)
	tools := []mcprun.LocalTool{list, plan, export, s.getDraftTool()}
	if allowInstall {
		tools = append(tools, skillTool("rgd_skill_apply",
			"Apply the exact previously previewed plan after the user approves it. Preserves local edits and only installs the requested skill.",
			false, true, s.apply))
	}
	return tools
}

func skillTool(name, description string, readOnly, apply bool, call func(context.Context, skillArgs) (any, error)) mcprun.LocalTool {
	properties := map[string]any{
		"code": map[string]any{"type": "string", "pattern": resource.CodePattern},
		"tool": map[string]any{"type": "string", "description": fmt.Sprintf("%s adapter ID, such as codex, claude-code or opencode.", brand.Name)},
	}
	required := []string{"code", "tool"}
	if apply {
		properties["plan_id"] = map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"}
		required = append(required, "plan_id")
	}
	return mcprun.LocalTool{
		Name: name, Description: description, ReadOnly: readOnly,
		InputSchema: map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var in skillArgs
			if err := skillArguments(raw, &in); err != nil {
				return nil, err
			}
			if !resource.ValidCode(in.Code) || !resource.ValidCode(in.Tool) {
				return nil, errors.New("code and tool must be valid identifiers")
			}
			if (apply && len(in.PlanID) != 64) || (!apply && in.PlanID != "") {
				return nil, errors.New("plan_id is required only when applying a preview")
			}
			return call(ctx, in)
		},
	}
}

func skillArguments(raw json.RawMessage, v any) error {
	if raw = bytes.TrimSpace(raw); len(raw) == 0 || raw[0] != '{' {
		return errors.New("arguments must be an object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("expected one arguments object")
	}
	return nil
}

type skillListItem struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Version int    `json:"version,omitempty"`
	Policy  string `json:"policy,omitempty"`
	Enabled bool   `json:"enabled"`
}

func (s skillMCP) list(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := skillArguments(raw, &struct{}{}); err != nil {
		return nil, err
	}
	items := []skillListItem{}
	// The live catalog includes accessible optional skills that are not yet in desired state.
	if server := s.local.cfg.String(localconfig.KeyServer); s.src.repo == "" && server != "" {
		_, client, err := s.app.signedIn(s.local.cfg, server)
		if err != nil && !errors.Is(err, errNotSignedIn) {
			return nil, err
		}
		if err == nil {
			kind := apiclient.KindFilter(resource.KindSkill)
			res, err := client.ListCatalogWithResponse(ctx, &apiclient.ListCatalogParams{Kind: &kind})
			if err != nil {
				return nil, err
			}
			if err := apiclient.Check(res.HTTPResponse, res.Body); err != nil {
				return nil, err
			}
			if res.JSON200 == nil {
				return nil, errors.New("the published catalog response could not be read")
			}
			for _, i := range res.JSON200.Items {
				if i.Kind == resource.KindSkill {
					items = append(items, skillListItem{Code: i.Code, Name: i.Name, Version: i.Version, Policy: string(i.Policy), Enabled: i.Enabled})
				}
			}
			return map[string]any{"source": desired.SourceServer, "skills": items}, nil
		}
	}
	st, rem, err := s.app.resolveSource(ctx, s.local, s.src)
	if err != nil {
		return nil, err
	}
	for _, r := range st.Resources {
		if r.Ref.Kind == resource.KindSkill {
			items = append(items, skillListItem{Code: r.Ref.Code, Name: r.Meta.Name, Version: r.Ref.Version, Policy: string(r.Meta.Policy), Enabled: true})
		}
	}
	for _, r := range st.Excluded {
		if r.Ref.Kind == resource.KindSkill && (r.Reason == desired.ExcludedNotEnabled || r.Reason == desired.ExcludedDisabled) {
			items = append(items, skillListItem{Code: r.Ref.Code, Name: r.Meta.Name, Policy: string(r.Meta.Policy)})
		}
	}
	return map[string]any{"source": st.Source.Type, "cached": rem != nil && rem.state.Cached, "skills": items}, nil
}

type skillPlanResult struct {
	Code    string            `json:"code"`
	Tool    string            `json:"tool"`
	Version int               `json:"version,omitempty"`
	Commit  string            `json:"commit,omitempty"`
	Path    string            `json:"path"`
	Digest  string            `json:"digest"`
	Action  sync.Action       `json:"action"`
	PlanID  string            `json:"plan_id"`
	Changes []skillPlanChange `json:"changes,omitempty"`
	Applied bool              `json:"applied"`
}

type skillPlanChange struct {
	Path   string         `json:"path"`
	Action sandbox.Action `json:"action"`
}

func (s skillMCP) plan(ctx context.Context, in skillArgs) (any, error) {
	p, st, err := s.makePlan(ctx, in)
	if err != nil {
		return nil, err
	}
	preview, err := s.local.eng.Preview(ctx, p)
	if err != nil {
		return nil, err
	}
	view := skillPlanView(in, p, st)
	for _, change := range preview.Changes {
		if change.Kind == sandbox.File {
			view.Changes = append(view.Changes, skillPlanChange{Path: change.Path, Action: change.Action})
		}
	}
	return view, nil
}

func (s skillMCP) makePlan(ctx context.Context, in skillArgs) (*sync.Plan, *desired.State, error) {
	st, rem, err := s.app.resolveSource(ctx, s.local, s.src)
	if err != nil {
		return nil, nil, err
	}
	if rem != nil && rem.state.Cached {
		return nil, nil, fmt.Errorf("the %s server is offline; a fresh release is required to plan an installation", brand.Name)
	}
	r, ok := st.Lookup(in.Code)
	if !ok || r.Ref.Kind != resource.KindSkill {
		return nil, nil, fmt.Errorf("skill %q is unavailable or disabled; run rgd_skills_list and use %s enable if appropriate", in.Code, brand.CLI)
	}
	p, err := s.local.eng.PlanSkill(ctx, st, r, in.Tool, s.options(rem))
	return p, st, err
}

func (s skillMCP) options(rem *remote) sync.Options {
	opt := sync.Options{Disabled: s.local.cfg.List(localconfig.KeyToolsDisabled)}
	rem.apply(&opt)
	return opt
}

func skillPlanView(in skillArgs, p *sync.Plan, st *desired.State) skillPlanResult {
	it := p.Items[0]
	return skillPlanResult{Code: in.Code, Tool: in.Tool, Version: it.Resource.Version, Commit: st.Source.Commit,
		Path: it.Target.Path, Digest: it.Want, Action: it.Action, PlanID: p.SkillPlanID()}
}

func (s skillMCP) apply(ctx context.Context, in skillArgs) (any, error) {
	session, err := s.local.eng.Lock(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Release()
	p, st, err := s.makePlan(ctx, in)
	if err != nil {
		return nil, err
	}
	view := skillPlanView(in, p, st)
	if in.PlanID != view.PlanID {
		return nil, errors.New("installation plan changed; preview it again before applying")
	}
	if view.Action.Attention() {
		return nil, fmt.Errorf("installation stopped because the target is %s; preserve or export the local copy first", view.Action)
	}
	result, err := session.Apply(ctx, p, p.Approve(sync.ConsentInput{SkipGlobal: true}, time.Now()))
	if err != nil {
		return nil, err
	}
	if result.Attention() {
		return nil, errors.New("the installation target changed during apply; preview it again")
	}
	view.Applied = len(result.Done) != 0
	return view, nil
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/apiclient"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/localconfig"
	"github.com/code2rich/rigdepot/internal/mcprun"
)

func (s skillMCP) getDraftTool() mcprun.LocalTool {
	return mcprun.LocalTool{
		Name:        "rgd_skill_draft_get",
		Description: "Read the current server-side skill resource and its draft, including status, metadata, files, checks and digest. Requires permission to view the draft.",
		ReadOnly:    true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{"code": map[string]any{"type": "string", "pattern": resource.CodePattern}},
			"required":   []string{"code"},
		},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var in struct {
				Code string `json:"code"`
			}
			if err := skillArguments(raw, &in); err != nil {
				return nil, err
			}
			if !resource.ValidCode(in.Code) {
				return nil, errors.New("code must be a valid resource identifier")
			}
			if s.src.repo != "" {
				return nil, fmt.Errorf("draft lookup requires an authenticated %s server", brand.Name)
			}
			server := s.local.cfg.String(localconfig.KeyServer)
			if server == "" {
				return nil, fmt.Errorf("run %s login before reading a draft", brand.CLI)
			}
			_, client, err := s.app.signedIn(s.local.cfg, server)
			if err != nil {
				return nil, err
			}
			res, err := client.GetResourceWithResponse(ctx, in.Code)
			if err != nil {
				return nil, err
			}
			if err := apiclient.Check(res.HTTPResponse, res.Body); err != nil {
				return nil, err
			}
			if res.JSON200 == nil {
				return nil, errors.New("the resource response could not be read")
			}
			if res.JSON200.Kind != resource.KindSkill {
				return nil, errors.New("the resource is not a skill")
			}
			draft, err := client.GetDraftWithResponse(ctx, in.Code)
			if err != nil {
				return nil, err
			}
			if err := apiclient.Check(draft.HTTPResponse, draft.Body); err != nil {
				return nil, err
			}
			if draft.JSON200 == nil {
				return nil, errors.New("the draft response could not be read")
			}
			return map[string]any{"resource": res.JSON200, "draft": draft.JSON200}, nil
		},
	}
}

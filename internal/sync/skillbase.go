// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/bundle"
	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/executor"
	"github.com/code2rich/rigdepot/internal/home"
	"github.com/code2rich/rigdepot/internal/manifest"
)

// skillBases holds one file per installed skill and tool. A sync removes the files no manifest
// entry refers to any more, so the cache is bounded by what is installed.
const skillBases = home.CacheDir + "/skill-bases"

// PlanSkill plans a single native skill tree. Unrelated resources, obsolete paths and global
// configuration are outside the plan.
func (e *Engine) PlanSkill(ctx context.Context, st *desired.State, r desired.Resource, tool string, opt Options) (*Plan, error) {
	if r.Ref.Kind != resource.KindSkill || tool == "" {
		return nil, errors.New("a skill and one supported tool are required")
	}
	opt.Tools, opt.Overwrite, opt.Keep = []string{tool}, nil, true
	p, err := e.Plan(ctx, &desired.State{Source: st.Source, Resources: []desired.Resource{r}}, opt)
	if err != nil {
		return nil, err
	}
	if p.priorSource != nil && (p.priorSource.Type != p.Source.Type || p.priorSource.URL != p.Source.URL) {
		return nil, fmt.Errorf("the installation manifest belongs to another source; use the original source or a separate %s data directory", brand.CLI)
	}
	p.keepSource = p.priorSource != nil
	if len(p.Items) == 0 {
		for _, t := range p.Tools {
			if t.ID == tool && t.Status != ToolPlanned {
				return nil, fmt.Errorf("tool %s: %s %s", tool, t.Status, t.Reason)
			}
		}
		return nil, fmt.Errorf("tool %s has no native skill installation operation", tool)
	}
	if len(p.Items) != 1 || p.Items[0].Target.Op != manifest.OpTree || p.Items[0].Resource != r.Ref {
		return nil, errors.New("the adapter did not produce a single native skill tree")
	}
	return p, nil
}

// SkillPlanID identifies the intended installation, including the exact source and everything
// the plan observed. The caller recalculates it under the sync lock before applying.
func (p *Plan) SkillPlanID() string {
	it := p.Items[0]
	data, _ := json.Marshal([]any{p.fingerprint, p.Source, p.branch, p.commit, it.ID, it.Resource,
		it.Action, it.Observed.State, it.Observed.Digest, it.Want, it.Op})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SkillBase is the tree installed for a skill. It stays available when the latest published
// version changes. Source identifies the release source, not an editable Git checkout.
type SkillBase struct {
	Source     *manifest.Source
	Commit     string
	Branch     string
	SourcePath string
	Files      []adapter.File
}

func skillBaseName(tool string, ref resource.Ref, digest string) string {
	key := fmt.Sprintf("%s\n%s\n%d\n%s", tool, ref.Code, ref.Version, digest)
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:]) + ".json"
}

// ReadSkillBase reads the recorded baseline and verifies its content against the manifest.
func ReadSkillBase(data home.Dir, e manifest.Entry) (SkillBase, error) {
	ref := resource.Ref{Kind: resource.KindSkill, Code: e.Resource, Version: e.Version}
	f, err := os.Open(data.Join(skillBases, skillBaseName(e.Tool, ref, e.Digest)))
	if err != nil {
		return SkillBase{}, err
	}
	defer f.Close()
	const limit = 2 * bundle.MaxBytes
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return SkillBase{}, err
	}
	var base SkillBase
	if len(raw) > limit {
		return base, errors.New("the skill baseline is too large")
	}
	if err := json.Unmarshal(raw, &base); err != nil {
		return base, err
	}
	got, err := executor.Expect(adapter.WriteTree{Files: base.Files, Local: e.Local})
	if err != nil || got != e.Digest || base.Source == nil {
		return SkillBase{}, errors.New("the recorded skill baseline does not match the installed skill")
	}
	return base, nil
}

// rememberSkillBase caches released bytes, never the person's edited copy. Ordinary sync can
// still finish if its optional cache cannot be written.
func (e *Engine) rememberSkillBase(p *Plan, it Item) {
	if it.Resource.Kind != resource.KindSkill || p.Source == nil {
		return
	}
	tree, ok := it.Op.(adapter.WriteTree)
	if !ok {
		return
	}
	name := skillBaseName(it.Tool, it.Resource, it.Want)
	if _, err := os.Stat(e.data.Join(skillBases, name)); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	base := SkillBase{Source: p.Source, Commit: p.commit, Branch: p.branch, SourcePath: p.resourcePaths[it.Resource.Code], Files: tree.Files}
	raw, err := json.Marshal(base)
	if err != nil || len(raw) > 2*bundle.MaxBytes {
		return
	}
	dir, err := e.data.EnsureSub(skillBases)
	if err == nil {
		_ = home.WriteFileAtomic(filepath.Join(dir, name), raw, home.FilePerm)
	}
}

// pruneSkillBases removes the baselines no manifest entry refers to: those of earlier versions and
// of skills that are no longer installed. ReadSkillBase finds a baseline by its entry only, so
// nothing can ask for them. A fixed number of entries would not do: with more skills installed
// than that, every sync would evict baselines in use and write them again.
func pruneSkillBases(data home.Dir, m *manifest.Manifest) {
	dir := data.Join(skillBases)
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	used := make(map[string]bool, len(m.Entries))
	for _, en := range m.Entries {
		if en.Op == manifest.OpTree {
			used[skillBaseName(en.Tool, resource.Ref{Code: en.Resource, Version: en.Version}, en.Digest)] = true
		}
	}
	for _, f := range files {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".json") && !used[f.Name()] {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

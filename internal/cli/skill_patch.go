// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/bundle"
	"github.com/code2rich/rigdepot/internal/executor"
	"github.com/code2rich/rigdepot/internal/home"
	"github.com/code2rich/rigdepot/internal/localconfig"
	"github.com/code2rich/rigdepot/internal/manifest"
	"github.com/code2rich/rigdepot/internal/sync"
)

type skillPatchResult struct {
	Code       string `json:"code"`
	Tool       string `json:"tool"`
	Version    int    `json:"installed_version,omitempty"`
	BaseDigest string `json:"base_digest"`
	Source     string `json:"source"`
	Branch     string `json:"branch,omitempty"`
	Commit     string `json:"commit,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
	Changed    bool   `json:"changed"`
	Patch      string `json:"patch,omitempty"`
	Metadata   string `json:"metadata,omitempty"`
	Strip      int    `json:"strip_components,omitempty"`
}

func (s skillMCP) export(ctx context.Context, in skillArgs) (any, error) {
	entry, base, changes, err := s.readManagedSkill(ctx, in, nil)
	if err != nil {
		return nil, err
	}
	result := skillPatchResult{
		Code: in.Code, Tool: in.Tool, Version: entry.Version, BaseDigest: entry.Digest,
		Source: base.Source.Type, Branch: base.Branch, Commit: base.Commit, SourcePath: base.SourcePath,
	}
	diff, err := s.makeSkillPatch(ctx, base.Files, changes, entry.Local)
	if err != nil || len(diff) == 0 {
		return result, err
	}
	result.Changed, result.Strip = true, 2
	out, _, err := s.local.data.NewStamped("skill-patches", time.Now().UTC())
	if err != nil {
		return nil, err
	}
	result.Patch = filepath.Join(out, in.Code+".patch")
	result.Metadata = filepath.Join(out, "base.json")
	meta, err := json.MarshalIndent(result, "", "  ")
	if err == nil {
		err = home.WriteFileAtomic(result.Patch, diff, home.FilePerm)
	}
	if err == nil {
		err = home.WriteFileAtomic(result.Metadata, append(meta, '\n'), home.FilePerm)
	}
	if err != nil {
		_ = os.RemoveAll(out)
		return nil, err
	}
	return result, nil
}

func (s skillMCP) readManagedSkill(ctx context.Context, in skillArgs, filter func(fsys fs.FS, local []string) fs.FS) (manifest.Entry, sync.SkillBase, *bundle.Files, error) {
	store := manifest.Open(s.local.data)
	m, err := store.Read()
	if err != nil {
		return manifest.Entry{}, sync.SkillBase{}, nil, err
	}
	entries := slices.DeleteFunc(slices.Clone(m.Entries), func(e manifest.Entry) bool {
		return e.Resource != in.Code || e.Tool != in.Tool || e.Op != manifest.OpTree
	})
	if len(entries) != 1 {
		return manifest.Entry{}, sync.SkillBase{}, nil, errors.New("expected one managed installation for this skill and tool")
	}
	entry := entries[0]
	base, err := s.installedBase(ctx, in, entry, m.Source)
	if err != nil {
		return entry, base, nil, err
	}
	full := s.app.nativePath(s.local, entry.Path)
	fi, err := os.Lstat(full)
	if err != nil {
		return entry, base, nil, fmt.Errorf("reading the installed skill: %w", err)
	}
	if !fi.IsDir() {
		return entry, base, nil, errors.New("the managed skill path is no longer a directory")
	}
	root, err := os.OpenRoot(full)
	if err != nil {
		return entry, base, nil, err
	}
	defer root.Close()
	if err := verifySkillMarker(root, entry); err != nil {
		return entry, base, nil, err
	}
	var fsys fs.FS = skillPatchFS{FS: root.FS(), local: entry.Local}
	if filter != nil {
		fsys = filter(root.FS(), entry.Local)
	}
	changes, err := bundle.Snapshot(fsys)
	if err != nil {
		return entry, base, nil, err
	}
	check, err := store.Read()
	if err != nil {
		return entry, base, nil, err
	}
	current, ok := check.Find(entry.ID)
	if !ok || current.Version != entry.Version || current.Digest != entry.Digest || !current.At.Equal(entry.At) {
		return entry, base, nil, errors.New("the installation changed while it was read; preview again")
	}
	return entry, base, changes, nil
}

func (s skillMCP) installedBase(ctx context.Context, in skillArgs, entry manifest.Entry, origin *manifest.Source) (sync.SkillBase, error) {
	base, err := sync.ReadSkillBase(s.local.data, entry)
	if err == nil {
		return base, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return base, err
	}
	// Installations written by older versions can use the configured source if it still
	// renders exactly the same baseline. A newer upstream version must never be substituted.
	st, rem, err := s.app.resolveSource(ctx, s.local, s.src)
	if err != nil {
		return base, err
	}
	r, ok := st.Lookup(in.Code)
	if !ok || r.Ref.Kind != resource.KindSkill || r.Ref.Version != entry.Version ||
		origin == nil || origin.Type != st.Source.Type || origin.URL != st.Source.URL {
		return base, errors.New("the exact baseline for this older installation is unavailable; preserve the edited copy and obtain its original published version")
	}
	p, err := s.local.eng.PlanSkill(ctx, st, r, in.Tool, s.options(rem))
	if err != nil {
		return base, err
	}
	it := p.Items[0]
	tree, ok := it.Op.(adapter.WriteTree)
	if !ok || it.ID != entry.ID || it.Want != entry.Digest {
		return base, errors.New("the configured source does not match the installed baseline")
	}
	return sync.SkillBase{Source: origin, Commit: st.Source.Commit, Branch: st.Source.Ref, SourcePath: r.Path, Files: tree.Files}, nil
}

func verifySkillMarker(root *os.Root, entry manifest.Entry) error {
	var marker struct {
		Tool     string `json:"tool"`
		Resource string `json:"resource"`
	}
	info, err := root.Lstat(executor.MarkerFile)
	if err == nil && info.Mode().IsRegular() && info.Size() <= 4096 {
		raw, err := root.ReadFile(executor.MarkerFile)
		ref := resource.Ref{Kind: resource.KindSkill, Code: entry.Resource}
		if err == nil && json.Unmarshal(raw, &marker) == nil && marker.Tool == entry.Tool {
			if code, _, _ := strings.Cut(marker.Resource, "@"); code == ref.String() {
				return nil
			}
		}
	}
	return fmt.Errorf("the directory lacks the %s marker for this installed skill", brand.Name)
}

type skillPatchFS struct {
	fs.FS
	local []string
}

func (f skillPatchFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(f.FS, dir)
	return slices.DeleteFunc(entries, func(e fs.DirEntry) bool {
		return ignoreSkillPatchPath(path.Join(dir, e.Name()), f.local)
	}), err
}

func ignoreSkillPatchPath(p string, local []string) bool {
	name := strings.ToLower(path.Base(p))
	return underLocal(p, local) || p == executor.MarkerFile || p == "meta.yaml" ||
		name == ".git" || name == ".ds_store" || name == "__pycache__" || name == ".env" ||
		strings.HasPrefix(name, ".env.") && name != ".env.example" || strings.HasSuffix(name, ".pyc")
}

func (s skillMCP) makeSkillPatch(ctx context.Context, before []adapter.File, after *bundle.Files, local []string) ([]byte, error) {
	parent, err := s.local.data.EnsureSub(home.TmpDir)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(parent, "skill-diff-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	put := func(side, name string, data []byte, executable bool) error {
		// Archive paths that could name something outside the private scratch directory are
		// refused even when they came from a locally edited cache.
		if !filepath.IsLocal(filepath.FromSlash(name)) || !fs.ValidPath(name) || name == "." || strings.Contains(name, "\\") {
			return fmt.Errorf("invalid patch path %q", name)
		}
		dst := filepath.Join(dir, side, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), home.DirPerm); err != nil {
			return err
		}
		mode := home.FilePerm
		if executable {
			mode |= 0o100
		}
		return os.WriteFile(dst, data, mode)
	}
	for _, side := range []string{"before", "after"} {
		if err := os.Mkdir(filepath.Join(dir, side), home.DirPerm); err != nil {
			return nil, err
		}
	}
	for _, f := range before {
		if ignoreSkillPatchPath(f.Path, local) {
			continue
		}
		if err := put("before", f.Path, f.Data, f.Exec); err != nil {
			return nil, err
		}
	}
	for _, name := range after.Paths() {
		data, err := after.ReadFile(name)
		if err != nil {
			return nil, err
		}
		info, err := after.Stat(name)
		if err != nil {
			return nil, err
		}
		if err := put("after", name, data, info.Mode()&0o111 != 0); err != nil {
			return nil, err
		}
	}
	git := s.local.cfg.String(localconfig.KeyGit)
	if git == "" {
		git = "git"
	}
	cmd := exec.CommandContext(ctx, git, "diff", "--no-index", "--binary", "--no-renames", "--no-ext-diff",
		"--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", "--", "before", "after")
	cmd.Dir = dir
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(strings.ToUpper(v), "GIT_") })
	cmd.Env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CEILING_DIRECTORIES="+parent)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err == nil || errors.As(err, &exit) && exit.ExitCode() == 1 {
		return out, nil
	}
	return nil, fmt.Errorf("creating a Git patch: %w", err)
}

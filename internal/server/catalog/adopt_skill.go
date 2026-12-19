// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package catalog

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/bundle"
	"github.com/code2rich/rigdepot/internal/gitrepo"
	"github.com/code2rich/rigdepot/internal/repoformat"
	"github.com/code2rich/rigdepot/internal/server/access"
	"github.com/code2rich/rigdepot/internal/server/dbx"
)

var (
	ErrSkillAdoptionState    = &Error{Kind: KindConflict, Code: "resource.adoption_state"}
	ErrSkillAdoptionBaseline = &Error{Kind: KindConflict, Code: "resource.adoption_baseline"}
	ErrSkillAdoptionSource   = &Error{Kind: KindConflict, Code: "resource.adoption_source"}
	fullGitCommit            = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

// SkillAdoption identifies the exact resource and Git source an administrator reviewed.
type SkillAdoption struct {
	ResourceETag string
	SourceID     string
	SourceETag   string
	Commit       string
}

// AdoptUploadedSkill gives a repository responsibility for an existing published skill.
// The reviewed Git head must contain the exact published bundle and the adoption changes
// the source binding only. Future imports use the ordinary draft and publish lifecycle.
func (s *Service) AdoptUploadedSkill(ctx context.Context, a access.Actor, code string, in SkillAdoption, fetcher Fetcher) (Resource, error) {
	if err := s.can(ctx, a, access.ActionSourceManage, access.TargetPlatform()); err != nil {
		return Resource{}, err
	}
	r, err := s.managed(ctx, a, code)
	if err != nil {
		return Resource{}, err
	}
	if err := s.can(ctx, a, access.ActionResourceEdit, r.target()); err != nil {
		return Resource{}, err
	}
	if err := matchAdoption(r.Resource, in); err != nil {
		return Resource{}, err
	}
	source, err := s.loadSource(ctx, s.db, in.SourceID)
	if err != nil {
		return Resource{}, err
	}
	if source.ETag() != in.SourceETag {
		return Resource{}, ErrPreconditionFailed
	}
	var sealed string
	err = s.db.QueryRowContext(ctx, `SELECT credential FROM sources WHERE id = ? AND revision = ? AND enabled = TRUE`,
		source.ID, source.Revision).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return Resource{}, ErrPreconditionFailed
	}
	if err != nil {
		return Resource{}, err
	}
	spec := gitrepo.Source{URL: source.URL, Ref: source.Branch, Dir: source.Dir}
	if sealed != "" {
		token, err := s.openCredential(source.ID, sealed)
		if err != nil {
			return Resource{}, err
		}
		spec.Credential = &gitrepo.Credential{Password: token}
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	snapshot, err := fetcher.Snapshot(fetchCtx, spec)
	if err != nil {
		return Resource{}, ErrSkillAdoptionSource
	}
	if snapshot.Commit != in.Commit {
		return Resource{}, ErrPreconditionFailed
	}
	repo, err := repoformat.Read(snapshot.Files, repoformat.Options{Kinds: s.kinds, Version: s.ver})
	if err != nil {
		return Resource{}, ErrSkillAdoptionSource
	}
	skill, ok := repo.Lookup(code)
	if !ok || skill.Ref.Kind != resource.KindSkill {
		return Resource{}, ErrSkillAdoptionSource
	}
	packed, err := bundle.Pack(skill.Files)
	if err != nil {
		return Resource{}, err
	}

	var out Resource
	err = s.write(ctx, a, func(o *op) error {
		if err := o.check(access.ActionSourceManage, access.TargetPlatform(), sourceObject(source.ID, source.Name)); err != nil {
			return err
		}
		current, err := s.lockRow(o, code)
		if err != nil {
			return err
		}
		obj := resourceObject(code, current.Name)
		if err := o.check(access.ActionResourceEdit, current.target(), obj); err != nil {
			return err
		}
		if err := matchAdoption(current.Resource, in); err != nil {
			return err
		}

		// On PostgreSQL a pull's configuration can change independently of the resource
		// lock. Lock the reviewed source row and recheck its revision before writing.
		q := `SELECT revision FROM sources WHERE id = ? AND enabled = TRUE`
		if o.tx.Dialect() == dbx.Postgres {
			q += " FOR SHARE"
		}
		var revision int64
		err = o.tx.QueryRowContext(ctx, q, source.ID).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPreconditionFailed
		}
		if err != nil {
			return err
		}
		if revision != source.Revision {
			return ErrPreconditionFailed
		}

		live, err := s.version(ctx, o.tx, current.ID, current.Version)
		if err != nil {
			return err
		}
		if live.Bundle != packed.Address {
			return ErrSkillAdoptionBaseline
		}
		if _, err := o.tx.ExecContext(ctx, `UPDATE resources SET origin = ?, source_id = ?, source_path = ? WHERE id = ?`,
			string(OriginRepo), source.ID, skill.Path, current.ID); err != nil {
			return err
		}
		if err := s.touch(o, current.ID, s.millis()); err != nil {
			return err
		}
		if err := o.record(access.ActionResourceEdit, obj, map[string]any{
			"origin": map[string]string{"from": string(OriginUpload), "to": string(OriginRepo)},
			"source": source.ID, "path": skill.Path, "commit": snapshot.Commit, "version": current.Version,
		}); err != nil {
			return err
		}
		row, err := s.loadRow(ctx, o.tx, code)
		out = row.Resource
		return err
	})
	return out, err
}

func matchAdoption(r Resource, in SkillAdoption) error {
	if in.ResourceETag == "" || in.SourceETag == "" {
		return ErrPreconditionRequired
	}
	if !fullGitCommit.MatchString(in.Commit) {
		return invalid(FieldError{Field: "commit", Code: "pattern"})
	}
	if err := matchResource(r, in.ResourceETag); err != nil {
		return err
	}
	if r.Kind != resource.KindSkill || r.Origin != OriginUpload || r.Status != StatusPublished || r.Version == 0 || r.HasDraft {
		return ErrSkillAdoptionState
	}
	return nil
}

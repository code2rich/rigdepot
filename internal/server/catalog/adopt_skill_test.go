// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package catalog_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/gitrepo"
	"github.com/code2rich/rigdepot/internal/server/audit"
	"github.com/code2rich/rigdepot/internal/server/catalog"
	"github.com/code2rich/rigdepot/internal/server/dbx"
	"github.com/code2rich/rigdepot/internal/server/dbx/dbxtest"
)

type adoptionFetcher func(context.Context, gitrepo.Source) (*gitrepo.Snapshot, error)

func (f adoptionFetcher) Snapshot(ctx context.Context, src gitrepo.Source) (*gitrepo.Snapshot, error) {
	return f(ctx, src)
}

func TestAdoptUploadedSkill(t *testing.T) {
	dbxtest.Each(t, func(t *testing.T, db *dbx.DB) {
		f := newSourcesFixture(t, db)
		ctx := context.Background()
		admin := f.as("admin")
		const code = "unit-testing"
		const doc = "---\nname: unit-testing\ndescription: Writes unit tests.\n---\n"
		const meta = "name: Unit testing\nwhen: When a change needs tests\nscope: me\npolicy: optional\n"
		archive := func(text string) []byte {
			return zipOf(t, []member{{name: "SKILL.md", data: doc + text}, {name: "meta.yaml", data: meta}})
		}
		tree := func(text string) map[string]string {
			return map[string]string{
				"skills/unit-testing/SKILL.md":  doc + text,
				"skills/unit-testing/meta.yaml": meta,
			}
		}
		initial, err := f.svc.CreateSkillDraft(ctx, admin, code, archive("Original.\n"))
		if err != nil {
			t.Fatal(err)
		}
		if page, err := f.log.Query(ctx, audit.Filter{Action: "resource.create"}, 10, ""); err != nil || len(page.Rows) != 1 ||
			!strings.Contains(page.Rows[0].Change, `"via":"skill_intake"`) {
			t.Fatalf("the audit log does not say the draft came through the intake: %+v %v", page.Rows, err)
		}
		v1, live, err := f.svc.Publish(ctx, admin, code, initial.Draft.ETag(), "initial upload")
		if err != nil {
			t.Fatal(err)
		}

		repo := newGitRepo(t)
		different := repo.commit(tree("Unreviewed.\n"))
		src := f.create(catalog.SourceInput{Name: "personal", URL: repo.url(), Branch: "main"})
		req := catalog.SkillAdoption{ResourceETag: live.ETag(), SourceID: src.ID, SourceETag: src.ETag(), Commit: different}
		_, err = f.svc.AdoptUploadedSkill(ctx, f.as("member"), code, req, f.fetcher)
		mustErr(t, err, catalog.ErrDenied)
		_, err = f.svc.AdoptUploadedSkill(ctx, admin, code, req, f.fetcher)
		mustErr(t, err, catalog.ErrSkillAdoptionBaseline)

		baseline := repo.commit(tree("Original.\n"))
		_, err = f.svc.AdoptUploadedSkill(ctx, admin, code, req, f.fetcher)
		mustErr(t, err, catalog.ErrPreconditionFailed)
		req.Commit = baseline
		if err := f.pullAll(); err != nil {
			t.Fatal(err)
		}
		if p := f.source(src.ID).LastPull; p == nil || p.Failed != 1 {
			t.Fatalf("a normal pull must not claim the upload: %+v", p)
		}

		pending, err := f.svc.UpdateSkillDraft(ctx, admin, code, 1, live.ETag(),
			zipOf(t, []member{{name: "SKILL.md", data: doc + "Pending.\n"}}))
		if err != nil {
			t.Fatal(err)
		}
		current, err := f.svc.Get(ctx, admin, code)
		if err != nil {
			t.Fatal(err)
		}
		req.ResourceETag = current.ETag()
		_, err = f.svc.AdoptUploadedSkill(ctx, admin, code, req, f.fetcher)
		mustErr(t, err, catalog.ErrSkillAdoptionState)
		if err := f.svc.DiscardDraft(ctx, admin, code, pending.Draft.ETag()); err != nil {
			t.Fatal(err)
		}
		_, err = f.svc.AdoptUploadedSkill(ctx, admin, code, req, f.fetcher)
		mustErr(t, err, catalog.ErrPreconditionFailed)
		current, err = f.svc.Get(ctx, admin, code)
		if err != nil {
			t.Fatal(err)
		}
		req.ResourceETag = current.ETag()

		editSource := adoptionFetcher(func(ctx context.Context, requested gitrepo.Source) (*gitrepo.Snapshot, error) {
			snap, err := f.fetcher.Snapshot(ctx, requested)
			if err != nil {
				return nil, err
			}
			name := "renamed personal source"
			_, err = f.svc.UpdateSource(ctx, admin, src.ID, &req.SourceETag, catalog.SourceChange{Name: &name})
			return snap, err
		})
		_, err = f.svc.AdoptUploadedSkill(ctx, admin, code, req, editSource)
		mustErr(t, err, catalog.ErrPreconditionFailed)
		req.SourceETag = f.source(src.ID).ETag()

		adopted, err := f.svc.AdoptUploadedSkill(ctx, admin, code, req, f.fetcher)
		if err != nil {
			t.Fatal(err)
		}
		if adopted.ID != live.ID || adopted.OwnerID != live.OwnerID || adopted.Scope != resource.ScopeMe ||
			adopted.Policy != live.Policy || adopted.Version != 1 || adopted.Origin != catalog.OriginRepo ||
			adopted.SourceID != src.ID || adopted.SourcePath != "skills/unit-testing" || adopted.HasDraft ||
			adopted.Status != catalog.StatusPublished || adopted.ETag() == current.ETag() {
			t.Fatalf("incorrect in-place adoption: %+v", adopted)
		}
		pull := func() {
			t.Helper()
			if _, err := f.svc.RequestPull(ctx, admin, src.ID); err != nil {
				t.Fatal(err)
			}
			if err := f.pullAll(); err != nil {
				t.Fatal(err)
			}
		}
		pull()
		_, err = f.svc.Draft(ctx, admin, code)
		mustErr(t, err, catalog.ErrNoDraft)
		old, err := f.svc.Version(ctx, admin, code, 1)
		if err != nil || !reflect.DeepEqual(old, v1) {
			t.Fatalf("historical v1 changed: %+v %v", old, err)
		}
		_, _, err = f.svc.Published(ctx, f.as("member"), code)
		mustErr(t, err, catalog.ErrNotFound)
		_, err = f.svc.UpdateSkillDraft(ctx, admin, code, 1, adopted.ETag(), archive("Another upload.\n"))
		mustErr(t, err, catalog.ErrFromRepository)

		nextTree := tree("Reviewed Git change.\n")
		nextTree["skills/unit-testing/meta.yaml"] = "name: Unit testing\nwhen: When a change needs tests\nscope: org\npolicy: optional\n"
		next := repo.commit(nextTree)
		pull()
		draft, err := f.svc.Draft(ctx, admin, code)
		if err != nil || draft.BaseVersion != 1 || draft.Commit != next {
			t.Fatalf("Git update was not staged on v1: %+v %v", draft, err)
		}
		_, stillV1, err := f.svc.Published(ctx, admin, code)
		if err != nil || stillV1.Number != 1 {
			t.Fatalf("pull unexpectedly published: %+v %v", stillV1, err)
		}
		v2, published, err := f.svc.Publish(ctx, admin, code, draft.ETag(), "reviewed Git change")
		if err != nil || v2.Number != 2 || v2.Commit != next || published.ID != live.ID ||
			published.OwnerID != live.OwnerID || published.Scope != resource.ScopeMe {
			t.Fatalf("could not publish v2 with personal ownership: %+v %+v %v", v2, published, err)
		}
		_, _, err = f.svc.Published(ctx, f.as("member"), code)
		mustErr(t, err, catalog.ErrNotFound)
	})
}

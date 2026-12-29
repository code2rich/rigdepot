// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package sync

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/executor"
)

// baseFiles is the baseline cache: file name → modification time.
func (w *world) baseFiles() map[string]time.Time {
	w.t.Helper()
	files, err := os.ReadDir(w.data.Join(skillBases))
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]time.Time{}
	for _, f := range files {
		info, err := f.Info()
		if err != nil {
			w.t.Fatal(err)
		}
		out[f.Name()] = info.ModTime()
	}
	return out
}

// Every installed skill keeps its baseline, however many there are, and a sync with nothing to
// do does not write the cache again.
func TestSkillBasesOfEverythingInstalledAreKept(t *testing.T) {
	w := newWorld(t)
	r := newRepo()
	const n = 70
	for i := range n {
		r.skill(fmt.Sprintf("skill-%02d", i), "v1\n")
	}
	st := r.state(t, desired.Filter{})
	w.run(st, Options{}, ConsentInput{})
	before := w.baseFiles()
	if len(before) != n {
		t.Fatalf("%d baselines for %d installed skills", len(before), n)
	}
	for _, en := range w.manifest().Entries {
		if _, err := ReadSkillBase(w.data, en); err != nil {
			t.Errorf("%s: %v", en.ID, err)
		}
	}
	w.run(st, Options{}, ConsentInput{})
	if after := w.baseFiles(); !maps.Equal(before, after) {
		t.Error("a sync with nothing to do wrote the baseline cache again")
	}
}

// The baseline of an earlier version, and of a skill that is gone, is removed by the sync that
// makes it useless.
func TestSkillBasesNoLongerInstalledAreRemoved(t *testing.T) {
	w := newWorld(t)
	r := newRepo().skill("one", "v1\n").skill("two", "v1\n")
	w.run(r.state(t, desired.Filter{}), Options{}, ConsentInput{})
	first := slices.Collect(maps.Keys(w.baseFiles()))
	if len(first) != 2 {
		t.Fatalf("baselines after the first sync: %v", first)
	}
	w.run(r.skill("one", "v2\n").without("two").state(t, desired.Filter{}), Options{}, ConsentInput{})
	left := w.baseFiles()
	if len(left) != 1 {
		t.Fatalf("%d baselines are left, want the one of the installed version", len(left))
	}
	for _, old := range first {
		if _, ok := left[old]; ok {
			t.Errorf("the old baseline %s is still there", old)
		}
	}
	for _, en := range w.manifest().Entries {
		base, err := ReadSkillBase(w.data, en)
		if err != nil || !strings.HasSuffix(string(base.Files[0].Data), "v2\n") {
			t.Errorf("baseline of %s: %v, %v", en.ID, base.Files, err)
		}
	}
}

// A target that changes after the plan is not recorded as having the wanted content.
func TestRecordLooksAtTheTargetAgain(t *testing.T) {
	w, r := synced(t)
	st := r.skill("unit-testing", "v2\n").state(t, desired.Filter{})
	w.write(unitSkill, r["skills/unit-testing/SKILL.md"])
	old, _ := entry(t, w, unitID)

	s, err := w.eng.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	p := w.plan(st, Options{})
	if it := item(t, p, "fakecode", unitDir); it.Action != ActionRecord {
		t.Fatalf("planned %s, want %s", it.Action, ActionRecord)
	}
	w.write(unitSkill, "edited after the plan\n")
	res, err := s.Apply(ctx, p, p.Approve(ConsentInput{}, fixedNow()))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Retry) != 1 || !errors.Is(res.Retry[0].Err, executor.ErrChanged) {
		t.Errorf("Retry = %+v, want the changed skill", res.Retry)
	}
	if en, _ := entry(t, w, unitID); en.Digest != old.Digest {
		t.Error("the manifest records content the target does not have")
	}
}

// Installing one skill keeps what the last sync asked for: the branch, directory and products in
// the manifest describe everything else that is installed, and status suggests a sync with them.
func TestOneSkillKeepsTheLastSyncsSelection(t *testing.T) {
	w := newWorld(t)
	r := newRepo().skill("unit-testing", "v1\n")
	st := r.state(t, desired.Filter{})
	st.Source.Ref, st.Source.Dir, st.Source.Products = "release", "resources", []string{"shop"}
	w.run(st, Options{}, ConsentInput{})
	want := w.manifest().Source
	if want.Ref != "release" || want.Dir != "resources" || !slices.Equal(want.Products, []string{"shop"}) {
		t.Fatalf("source after the sync: %+v", want)
	}

	one := r.skill("unit-testing", "v2\n").state(t, desired.Filter{})
	s, err := w.eng.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	p, err := w.eng.PlanSkill(ctx, one, one.Resources[0], "fakecode", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(ctx, p, p.Approve(ConsentInput{}, fixedNow())); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(w.read(unitSkill), "v2\n") {
		t.Fatal("the skill was not installed")
	}
	if got := w.manifest().Source; !got.SameAs(want) {
		t.Errorf("source after installing one skill: %+v, want %+v", got, want)
	}
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/code2rich/rigdepot/internal/bundle"
)

func TestUploadsStayInTheAllowedDirectories(t *testing.T) {
	base := t.TempDir()
	mk := func(p string) string {
		t.Helper()
		p = filepath.Join(base, p)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	allowed, inside, outside, sibling := mk("skills"), mk("skills/one"), mk("private"), mk("skills-old")
	dirs, err := openUploadDirs([]string{allowed})
	if err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{allowed, inside} {
		if _, err := dirs.resolve(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	refused := []string{outside, sibling, filepath.Join(allowed, "..", "private")}
	if runtime.GOOS != "windows" {
		link := filepath.Join(allowed, "link")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		refused = append(refused, link)
	}
	for _, p := range refused {
		if got, err := dirs.resolve(p); err == nil {
			t.Errorf("%s is allowed as %s", p, got)
		}
	}
	if _, err := openUploadDirs([]string{filepath.Join(base, "missing")}); err == nil {
		t.Error("a directory that does not exist is accepted")
	}
}

func TestPreviewsExpire(t *testing.T) {
	at := time.Date(2026, 12, 19, 10, 0, 59, 0, time.UTC)
	id := planID([]byte("files"), at)
	if !planCurrent(id, []byte("files"), at) || !planCurrent(id, []byte("files"), at.Add(9*time.Minute)) {
		t.Error("a fresh preview is refused")
	}
	if planCurrent(id, []byte("files"), at.Add(12*time.Minute)) {
		t.Error("an old preview is accepted")
	}
	if planCurrent(id, []byte("other files"), at) {
		t.Error("a preview of other content is accepted")
	}
}

func TestUploadsLeaveOutAndNameSensitiveFiles(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"SKILL.md", ".env", "certs/server.pem", "node_modules/x.js", "notes/a.md"} {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var skipped []string
	files, err := bundle.Snapshot(uploadFS{FS: os.DirFS(dir), skipped: &skipped, skip: func(p string) bool { return ignoreUploadName(filepath.Base(p)) }})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(skipped)
	if want := []string{".env", "certs/server.pem", "node_modules/"}; !slices.Equal(skipped, want) {
		t.Errorf("skipped %v, want %v", skipped, want)
	}
	if want := []string{"SKILL.md", "notes/a.md"}; !slices.Equal(files.Paths(), want) {
		t.Errorf("uploaded %v, want %v", files.Paths(), want)
	}
}

func TestLargeBinariesAreRefused(t *testing.T) {
	big := bytes.Repeat([]byte("a"), maxUploadBinary+1)
	if err := checkUploadFile("a.txt", big); err != nil {
		t.Errorf("text: %v", err)
	}
	big[5000] = 0
	if checkUploadFile("a.bin", big) == nil {
		t.Error("a large binary is accepted")
	}
	if err := checkUploadFile("small.png", big[4990:5010]); err != nil {
		t.Errorf("a small binary: %v", err)
	}
}

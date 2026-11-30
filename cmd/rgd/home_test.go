// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/code2rich/rigdepot/internal/cliout"
)

// A home directory that does not exist, or is a file, is the person's to fix: the error says
// which directory and what to do, never that something inside rgd broke.
func TestHomeDirectoryMissing(t *testing.T) {
	w := newWorld(t)
	env := "HOME"
	if runtime.GOOS == "windows" {
		env = "USERPROFILE"
	}
	missing := filepath.Join(w.home, "no-such-home")
	w.home = missing
	for _, args := range [][]string{{"status"}, {"sync", "--repo", w.repo}, {"uninstall"}} {
		r := w.must(cliout.ExitFailure, args...)
		if strings.Contains(r.stderr, "Internal error") || !strings.Contains(r.stderr, "Your home directory "+missing+" does not exist") ||
			!strings.Contains(r.stderr, "Create it, or set "+env) {
			t.Errorf("rgd %s, stderr:\n%s", strings.Join(args, " "), r.stderr)
		}
	}
	doc := document(t, w.must(cliout.ExitFailure, "--json", "status"), "rgd.error/v1")
	if e, _ := doc["error"].(map[string]any); e == nil || e["code"] != "home_missing" {
		t.Errorf("--json error: %v", doc["error"])
	}

	file := filepath.Join(t.TempDir(), "home")
	w.home = filepath.Dir(file)
	w.write("~/home", "a file\n")
	w.home = file
	r := w.must(cliout.ExitFailure, "--home", t.TempDir(), "status") // the local data elsewhere

	if !strings.Contains(r.stderr, "Your home directory "+file+" is not a directory") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
}

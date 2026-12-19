// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// What may leave this computer through the MCP tools: files in the directories a person named
// with --draft-source, as the preview showed them, for a few minutes.

const (
	// planLifetime is how long a preview can be submitted.
	planLifetime = 10 * time.Minute
	// maxUploadBinary is the largest file that is not text a draft may hold.
	maxUploadBinary = 256 << 10
)

// uploadDirs are the directories files may be uploaded from, with symbolic links resolved.
type uploadDirs []string

func openUploadDirs(dirs []string) (uploadDirs, error) {
	var out uploadDirs
	for _, d := range dirs {
		full, err := resolveDir(d)
		if err != nil {
			return nil, fmt.Errorf("--draft-source: %w", err)
		}
		out = append(out, full)
	}
	return out, nil
}

func resolveDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	full, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return full, nil
}

// resolve returns dir with its symbolic links resolved, if that is inside an allowed directory.
func (u uploadDirs) resolve(dir string) (string, error) {
	full, err := resolveDir(dir)
	if err != nil {
		return "", err
	}
	for _, allowed := range u {
		if rel, err := filepath.Rel(allowed, full); err == nil && filepath.IsLocal(rel) {
			return full, nil
		}
	}
	return "", fmt.Errorf("%s is outside the directories named with --draft-source; only the user can allow another one", dir)
}

// planID identifies a preview of key made in the minute of at. It needs no record of previews:
// planCurrent tries the minutes a preview lives.
func planID(key []byte, at time.Time) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d\n", at.Unix()/60)
	h.Write(key)
	return hex.EncodeToString(h.Sum(nil))
}

func planCurrent(id string, key []byte, now time.Time) bool {
	for age := time.Duration(0); age <= planLifetime; age += time.Minute {
		if id == planID(key, now.Add(-age)) {
			return true
		}
	}
	return false
}

// uploadFS leaves out the paths skip reports, and lists them for the preview.
type uploadFS struct {
	fs.FS
	skip    func(path string) bool
	skipped *[]string
}

func (f uploadFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(f.FS, dir)
	if err != nil {
		return nil, err
	}
	var kept []fs.DirEntry
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		if !f.skip(p) {
			kept = append(kept, e)
			continue
		}
		if e.IsDir() {
			p += "/"
		}
		*f.skipped = append(*f.skipped, p)
	}
	return kept, nil
}

// checkUploadFile refuses a large file that is not text.
func checkUploadFile(name string, data []byte) error {
	if len(data) > maxUploadBinary && bytes.IndexByte(data, 0) >= 0 {
		return fmt.Errorf("%s is a binary file over %d KiB; leave it out of the skill", name, maxUploadBinary>>10)
	}
	return nil
}

func ignoreUploadName(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch path.Ext(name) {
	case ".pyc", ".key", ".pem", ".p12", ".pfx":
		return true
	}
	switch name {
	case "node_modules", "venv", "plans", "audit.jsonl", "__pycache__", "id_rsa", "id_ecdsa", "id_ed25519":
		return true
	}
	return false
}

var errPlanStale = errors.New("the preview expired, or the files or destination changed; preview again")

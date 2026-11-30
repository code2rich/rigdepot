// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package credshape

import (
	"fmt"
	"slices"
	"testing"

	"github.com/code2rich/rigdepot/ext/check/checktest"
)

func TestMain(m *testing.M) { checktest.Main(m) }

func TestFind(t *testing.T) {
	cases := map[string][]string{
		"-----BEGIN OPENSSH PRIVATE KEY-----":                                  {"private_key -----BEGIN 0-35"},
		"id AKIAIOSFODNN7EXAMPLE and ghp_EXAMPLE0example0EXAMPLE0example0EXAM": {"aws_access_key AKIA 3-23", "github_token gh*_ 28-68"},
		"-----BEGIN PUBLIC KEY-----":                                           nil,
		"sk-short, AKIA, glpat-":                                               nil,
	}
	for line, want := range cases {
		var got []string
		for _, m := range Find(line) {
			got = append(got, fmt.Sprintf("%s %s %d-%d", m.Kind, m.Prefix, m.Start, m.End))
		}
		if !slices.Equal(got, want) {
			t.Errorf("Find(%q) = %v, want %v", line, got, want)
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package credshape recognises credentials by their shape: private key blocks and the tokens of
// well-known services. The check rules secrets and envcreds share it, so that both see the same
// things as credentials.
package credshape

import "regexp"

// Format is a credential with a recognisable shape.
type Format struct {
	// Kind names the format in findings: "private_key", "github_token", …
	Kind string
	// Prefix is the fixed, public part of the shape. It is the only part of a match a finding
	// may show.
	Prefix string
	re     *regexp.Regexp
}

// Match is one credential found in a line.
type Match struct {
	Format
	// Start and End are the byte offsets of the match in the line.
	Start, End int
}

var formats = []Format{
	{"private_key", "-----BEGIN", regexp.MustCompile(`-----BEGIN ((RSA|DSA|EC|OPENSSH|PGP|ENCRYPTED) )?PRIVATE KEY( BLOCK)?-----`)},
	{"aws_access_key", "AKIA", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"github_token", "gh*_", regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}\b|\bgithub_pat_[A-Za-z0-9_]{60,}`)},
	{"gitlab_token", "glpat-", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"slack_token", "xox*-", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"api_key", "sk-", regexp.MustCompile(`\bsk-(ant-|proj-)?[A-Za-z0-9_-]{20,}`)},
	{"google_api_key", "AIza", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{"jwt", "eyJ", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
}

// Find returns every credential of a known shape in one line of text, format by format in a
// fixed order and left to right within a format.
func Find(line string) []Match {
	var out []Match
	for _, f := range formats {
		for _, m := range f.re.FindAllStringIndex(line, -1) {
			out = append(out, Match{Format: f, Start: m[0], End: m[1]})
		}
	}
	return out
}

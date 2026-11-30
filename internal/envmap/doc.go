// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package envmap renders the environment map: the one skill that tells the AI which
// environments, servers and databases a person has, what each is for, and what it may and must
// not do with them. Its input is the map entries (kind.Mapper) of everything the person gets and
// what the person can do with each; its output is a skill directory with SKILL.md (one table) and
// references/<environment>.md (one page per environment), in the repository's language.
//
// The package is pure: it reads no files and keeps no state. The map never holds a password, a
// key, a token or a ${secret:NAME} reference, and never shows how to connect by hand: it only
// sends the AI to the tools the product delivered.
package envmap

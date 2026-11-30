// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package server is the server resource kind: servers/<code>.yaml, one machine (or jump host)
// an AI may need to look at. schema.json has the shape.
//
// A server is a description: where it is, what runs there, how people log in, which
// directories are worth reading and what the AI may do there through Rigdepot. It grants no
// access by itself. It belongs to an environment (env:) and takes its tier from there, and it
// may be reached through another server (via:, a jump host). Both are codes of other resources
// of the repository, which the core checks are there (kind.Referrer); that env: names an
// environment and via: a server, and that jump hosts do not go round in a circle, needs the rest
// of the repository and is the check envref's. Parse refuses what one file shows on its own: a
// server that is its own jump host, or whose jump host is its own environment.
//
// # Secrets
//
// login.key and login.password may hold a personal secret, written ${secret:NAME} as the whole
// value (the schema refuses anything else there). A ${secret:…} in any other field is refused:
// it would reach the environment map as text. The secrets referred to are reported through
// kind.SecretUser, so that the core checks rigdepot.yaml defines them. A literal password is
// read, and is the check envcreds's to refuse.
//
// # Access
//
// access.level is none, read or exec; left out, it follows the tier (kind.DefaultLevel).
// access.allow narrows the commands of the read level and can only name commands of
// ReadCommands, the built-in list: a list may be narrowed in the repository, never widened.
//
// # Delivery
//
// The kind has no forms. A server reaches the AI tools only as an entry of the environment map
// (kind.Mapper), which holds the description and the login's user name, never a secret, not
// even as a reference.
package server

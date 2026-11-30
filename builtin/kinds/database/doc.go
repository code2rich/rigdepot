// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package database is the database resource kind: databases/<code>.yaml, one database an AI may
// need to query, described: its engine, address and name, its accounts, a few notes on its tables
// and the AI's access level. schema.json has the shape.
//
// A database gives no access to anything. It is not delivered on its own (Forms is empty): its
// entry (kind.Mapper) goes into the environment map, and an MCP server that names it in
// database: is the channel to it.
//
// # References
//
// env: is the environment the database belongs to and takes its tier from, via: the server it is
// reached through; both are codes of the same repository (kind.Referrer), so that a database of
// an environment the repository does not have is refused while the rest is read. That they are
// an environment and a server is checked by the rule envref.
//
// # Secrets
//
// The passwords of accounts.read and accounts.write may refer to a personal secret, and only as
// the whole value: password: "${secret:NAME}". A reference spliced into other text (a DSN, two
// references in a row), a malformed one, or one anywhere else in the file is refused: whatever is
// not one of those two passwords ends up in the environment map, which the AI reads. The secrets
// referred to are reported through kind.SecretUser; the entry holds the user names only. A
// password written as text is read, and left to the rule envcreds.
//
// # Access level
//
// access.level is none, read or write. Only postgres and mysql can be given more than none,
// because only their statements can be classified as reading or writing; for any other engine
// a level left out is none, and the entry says so. For postgres and mysql a level left out stays
// empty in the entry, and the core takes kind.DefaultLevel of the environment's tier.
package database

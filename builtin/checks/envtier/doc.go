// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package envtier is the check rule for what the tier of an environment allows on its servers,
// databases and MCP servers. Must fix; a write account the AI may use is advisory on dev and
// test.
//
// Until the platform can proxy access, the servers and databases of a production environment
// take the access level none; on staging the highest is read. On staging and production a
// database's write account must say ai: false. A database the AI reads (access.level read, or
// no level on dev and test, where read is the default for MySQL and PostgreSQL) needs a
// read-only account in accounts.read: the account is the hardest limit there is. An MCP server
// bound to a staging or production environment must not have a tool that writes. And a
// repository with such an MCP server must say in rigdepot.yaml that it needs rgd 0.2.0 or later
// (requires.rgd): an older rgd does not know env and would deliver the server like any other.
//
// The tier comes from the environment, which the rule finds among Input.Peers through envpeers.
// A resource checked on its own has no tier, and then only an explicit read level without a
// read-only account is reported. The requires.rgd check needs the repository (Input.Repo.Known);
// a resource checked without it, such as one registered on the web, is not held to it.
//
// Message keys, all under check.envtier.:
//
//	prod_level            a production server or database has a level other than none  {level}
//	staging_level         a staging server or database has a level above read          {level}
//	write_account_ai      the write account does not say ai: false                     {user, tier}
//	read_without_account  the AI reads, but there is no accounts.read                  {}
//	write_tool            an MCP server bound to staging or production has a write tool {tool, env, tier}
//	requires_rgd          requires.rgd is missing or below the version that knows env  {env, tier, min}
package envtier

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package envref is the check rule for what environments, servers, databases and MCP servers
// refer to. Must fix; the two comparisons of addresses are advisory.
//
// An environment names the environments it depends on (depends[].env); a server and a database
// name their environment (env) and the server they are reached through (via); an MCP server
// names the environment it is bound to (env) and the database it is the channel of (database).
// Each must name a resource of the repository of the right kind; following via from server to
// server must not come back to where it started; and an MCP server bound to a database must be
// bound to the database's environment too. Where an MCP server's definition says which host and
// database it connects to (MYSQL_HOST, PGDATABASE, --host, a mysql:// or postgres:// address),
// they should be the ones the database describes: the address is written twice, and the two
// copies drift apart.
//
// The rule compares the resource with Input.Peers, through envpeers. A resource checked on its
// own has nothing to compare with, and then only a server that names itself as via is reported.
//
// Message keys, all under check.envref.:
//
//	missing        the code names no resource of the repository        {field, code, want}
//	wrong_kind     the code names a resource of another kind            {field, code, kind, want}
//	via_cycle      following via comes back to this server              {chain}
//	env_mismatch   the MCP server's env is not its database's            {env, database, database_env}
//	host_mismatch  the MCP server connects to another host (advisory)    {host, database, database_host}
//	name_mismatch  the MCP server uses another database name (advisory)  {name, database, database_name}
package envref

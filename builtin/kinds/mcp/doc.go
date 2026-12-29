// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package mcp is the MCP server resource kind: mcp/<code>.yaml, one server, how it is delivered
// and which tools it offers. schema.json has the shape.
//
// # Secrets
//
// A personal secret is written ${secret:NAME}. It may only be in the values of server.env and
// server.headers, and only at the end of one: "Bearer ${secret:JIRA_API_TOKEN}". Anywhere else
// (the URL, the command, its arguments, or any other field) it is refused, because it would end
// up in process lists, logs or a tool's configuration as text. A parsed server holds the
// reference as structure, adapter.Value{Literal: "Bearer ", Secret: "JIRA_API_TOKEN"}; how it
// is written into a tool is the adapter's business (in M0, the tool's own way of reading an
// environment variable). A header with a secret needs an https URL: over plain http to another
// computer the secret could be read on the way, so that is refused too; plain http to localhost
// or a loopback address stays allowed. The secrets a server refers to are reported through
// kind.SecretUser, so that the core checks they are defined in rigdepot.yaml.
//
// # Environment and database
//
// A server that reaches an environment says so with env, the code of its envs/<code>.yaml; a
// server that is the channel to a database names it with database, the code of its
// databases/<code>.yaml, and then has to name the database's environment in env as well. Each
// tool can name with statement the argument that carries the statement it runs, such as the SQL
// of a query tool. All three are optional; a server without them is read exactly as before.
//
// The server hands them over through kind.Connector (Connection.Environment, Database and
// ConnectionTool.Statement); the tier is left for the core to fill in from the environment. It
// refers to the environment and the database through kind.Referrer, so the core fails a server
// bound to one the repository does not have or cannot use, and, having the rest of the
// repository at hand, one whose database belongs to another environment. The binding does not
// change how the server is rendered: which of its tools the AI gets is up to the single entry.
//
// # Forms
//
// In order:
//
//  1. Natively, into the tool's MCP configuration, when the server is meant so ("delivery:
//     native", the default) and the tool takes its transport.
//  2. As a skill, when the server is meant to be used on demand ("delivery: on-demand"). The
//     skill lists the server's tools and tells the AI to call them through the command line
//     ("<cli> mcp call <code> <tool> '<JSON>'"). It holds nothing about how the server is
//     reached, and no secret. Tools the core says the AI is not given (RenderOptions.Hidden:
//     those the tier of the server's environment keeps back) are not listed.
//  3. As the same skill, marked with the explanation "mcp.as_skill", when a server meant to be
//     connected natively cannot be: the tool takes no MCP servers or not this transport. An SSE
//     server always ends up here, because the artifacts know no SSE transport. A server that
//     lists no tools is not delivered this way, since the skill would have nothing to say.
package mcp

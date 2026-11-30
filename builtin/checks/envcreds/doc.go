// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package envcreds is the check rule for credentials written into an environment, a server, a
// database or an MCP server. Must fix.
//
// A password, a private key or a token in these files can only be a reference, and the reference
// must be the whole value: password: "${secret:NAME}". The rule reports:
//
//   - a credential field whose value is anything else: a literal, a placeholder such as
//     "changeme", or a reference with other text around it. The credential fields are every
//     password or passwd key (an environment's accounts[].password, a server's login.password, a
//     database's accounts.*.password), a server's login.key, and in an MCP server bound to an
//     environment the variables under server.env whose names end in PASSWORD, PASSWD, PWD or
//     _PASS (MYSQL_PWD, PGPASSWORD, DB_PASS);
//   - a URL or connection string with a password in it (scheme://user:password@host, and the
//     user:password@tcp(…) form of MySQL), also when the password is a reference: a connection
//     string ends up in process lists and logs;
//   - a private key block or a token of a known service, recognised as the secrets rule does;
//   - an MCP server that is not bound to an environment (no env: or database:) and refers to a
//     secret that rigdepot.yaml marks "shared: true". Shared credentials are for the accounts of
//     environments, servers and databases, which are granted and audited, never for an ordinary
//     MCP server.
//
// In an MCP server that is not bound to an environment, only passwords in URLs and shared secrets
// are looked for. The rest is what the secrets rule, which checks every resource, already reports
// there.
//
// A finding never contains what it matched: only the field, or the kind of credential with the
// fixed public prefix of its format and its length, or the name of the shared secret.
//
// Message keys, all under check.envcreds.:
//
//	literal          a credential field that is not a whole reference  {field}
//	url_password     a password inside a URL or connection string     none
//	token_like       a credential with a known shape                  {kind, masked, length}
//	shared_unbound   a shared secret in an MCP server without env:    {secret}
package envcreds

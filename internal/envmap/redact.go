// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envmap

// Connects reports whether an entry may say how one reaches it: not where the AI must not
// connect (StateForbidden: production, or a level of none) and not where nobody is granted
// access (StateNotGranted: staging, in this version). Such an entry only says that it is there
// and what it is for. The skill and GET /me/envmap both decide by this one function.
func Connects(a Access) bool {
	return a.State != StateForbidden && a.State != StateNotGranted
}

// Redact returns the entry without how one connects to it, when a is an access under which it
// must not say that (Connects is false): an environment's shared accounts; a server's bastion
// (via) and sign-in; a database's port, bastion, accounts, channels and per-query limits. What
// the entry is, where it is (host, database name, directories) and its access level stay. With
// an access that connects, the entry is returned as it is. The returned entry shares nothing
// that was removed with e, and e itself is not changed.
func Redact(e Entry, a Access) Entry {
	if Connects(a) {
		return e
	}
	switch {
	case e.Env != nil:
		env := *e.Env
		env.Accounts = nil
		e.Env = &env
	case e.Server != nil:
		s := *e.Server
		s.Via = ""
		s.Login.Method, s.Login.User = "", ""
		e.Server = &s
	case e.Database != nil:
		d := *e.Database
		d.Port, d.Via, d.Read, d.Write = 0, "", nil, nil
		d.Access.MaxRows, d.Access.Timeout = 0, 0
		e.Database = &d
		e.Channels, e.MissingSecrets = nil, nil
	}
	return e
}

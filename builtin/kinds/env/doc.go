// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package env is the environment resource kind: envs/<code>.yaml, one environment with its tier
// (dev, test, staging or prod), its addresses, the shared accounts people sign in with, what it
// depends on and the rules the AI keeps to there. schema.json has the shape.
//
// An environment is a description. It gives no access to anything, and it is not delivered on
// its own: the kind has no forms. Its Spec is a kind.Mapper, and the core renders the entries of
// every environment, server and database a person gets into one environment map.
//
// # Tiers
//
// The tier is one of the four of resource.Tiers, nothing else: the checks and the single entry
// decide by it whether something is production, which they could not do with a name the
// repository made up.
//
// # Secrets
//
// The one field that may refer to a secret is the password of an account, and the reference is
// the whole value: password: "${secret:SHOP_TEST_OPS_PASSWORD}". A reference inside a longer
// text, or in any other field (an address, a rule), is refused: it would reach the environment
// map, and the AI, as text. A password without a reference is a literal secret; the kind reads
// it so that the check envcreds can report it where it is, and it never reaches the map entry.
// The secrets referred to are reported through kind.SecretUser, so that the core checks they are
// defined in rigdepot.yaml.
//
// # References
//
// depends[].env names another environment of the repository by its code. The codes are reported
// through kind.Referrer: an environment that depends on one the repository does not have, or on
// one that cannot be read, fails, and the others are read as usual. That the code is an
// environment and not, say, a skill is the check envref's to say.
//
// # The map entry
//
// MapEntry gives the tier, the addresses, the accounts by name and user name, the dependencies
// and the rules. It never holds a password, not even as a reference: an address written with a
// password in it (https://user:pass@host/) reaches the entry without the password, whatever the
// checks say about it. The notes of addresses and accounts are for people reading the file; the
// entry has no place for them.
package env

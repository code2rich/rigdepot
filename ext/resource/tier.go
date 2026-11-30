// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package resource

// Tier is the level of an environment: development, test, staging or production. There are
// exactly four, and a repository cannot add its own: check rules, the single entry and the
// environment map decide by the tier whether something is production, which they could not do
// with a name a repository made up.
//
// The empty Tier means "not bound to an environment", such as an MCP server without env:.
type Tier string

const (
	// TierDev is a development environment, usually a person's or a team's own.
	TierDev Tier = "dev"
	// TierTest is a shared test environment.
	TierTest Tier = "test"
	// TierStaging is a pre-production environment, configured like production.
	TierStaging Tier = "staging"
	// TierProd is production. The AI may know about it but never connects to it.
	TierProd Tier = "prod"
)

// Tiers returns the four tiers from the least to the most guarded. The slice is the caller's own.
func Tiers() []Tier {
	return []Tier{TierDev, TierTest, TierStaging, TierProd}
}

// Valid reports whether t is one of the four tiers. The empty Tier is not valid.
func (t Tier) Valid() bool {
	return t == TierDev || t == TierTest || t == TierStaging || t == TierProd
}

// AtLeast reports whether t is as guarded as u or more, in the order dev, test, staging, prod:
// TierStaging.AtLeast(TierTest) is true. The empty Tier is below every tier, so an MCP server
// that is not bound to an environment is never AtLeast(TierDev). A non-empty Tier that is not one
// of the four counts as more guarded than production: whoever reads an unknown tier treats it as
// the strictest, never as unbound.
func (t Tier) AtLeast(u Tier) bool {
	return t.rank() >= u.rank()
}

func (t Tier) rank() int {
	switch t {
	case "":
		return 0
	case TierDev:
		return 1
	case TierTest:
		return 2
	case TierStaging:
		return 3
	case TierProd:
		return 4
	}
	return 5
}

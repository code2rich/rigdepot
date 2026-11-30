// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package all

import (
	"github.com/code2rich/rigdepot/builtin/checks/bundledenv"
	"github.com/code2rich/rigdepot/builtin/checks/dangerous"
	"github.com/code2rich/rigdepot/builtin/checks/description"
	"github.com/code2rich/rigdepot/builtin/checks/envcreds"
	"github.com/code2rich/rigdepot/builtin/checks/envref"
	"github.com/code2rich/rigdepot/builtin/checks/envtier"
	"github.com/code2rich/rigdepot/builtin/checks/frontmatter"
	"github.com/code2rich/rigdepot/builtin/checks/injection"
	"github.com/code2rich/rigdepot/builtin/checks/overlap"
	"github.com/code2rich/rigdepot/builtin/checks/personalpath"
	"github.com/code2rich/rigdepot/builtin/checks/secrets"
	"github.com/code2rich/rigdepot/builtin/checks/structure"
	"github.com/code2rich/rigdepot/ext/check"
)

// rulesetVersion is the version of the built-in rule set. It is recorded with every check
// result. Raise it by one in the commit that adds or removes a rule or changes what a rule
// reports, once a release has shipped with the current number; published resources are then
// checked again, and what the new version finds is shown as advisory for one period before it
// blocks.
const rulesetVersion = 2

func init() {
	check.SetVersion(rulesetVersion)

	// One line per check rule under builtin/checks, in alphabetical order.
	check.Register(bundledenv.New())
	check.Register(dangerous.New())
	check.Register(description.New())
	check.Register(envcreds.New())
	check.Register(envref.New())
	check.Register(envtier.New())
	check.Register(frontmatter.New())
	check.Register(injection.New())
	check.Register(overlap.New())
	check.Register(personalpath.New())
	check.Register(secrets.New())
	check.Register(structure.New())
}

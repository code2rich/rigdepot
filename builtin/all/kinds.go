// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package all

import (
	"github.com/code2rich/rigdepot/builtin/kinds/agent"
	"github.com/code2rich/rigdepot/builtin/kinds/database"
	"github.com/code2rich/rigdepot/builtin/kinds/env"
	"github.com/code2rich/rigdepot/builtin/kinds/knowledge"
	"github.com/code2rich/rigdepot/builtin/kinds/mcp"
	"github.com/code2rich/rigdepot/builtin/kinds/server"
	"github.com/code2rich/rigdepot/builtin/kinds/skill"
	"github.com/code2rich/rigdepot/builtin/kinds/workflow"
	"github.com/code2rich/rigdepot/ext/kind"
)

func init() {
	// One line per resource kind under builtin/kinds, in alphabetical order.
	kind.Register(agent.New())
	kind.Register(database.New())
	kind.Register(env.New())
	kind.Register(knowledge.New())
	kind.Register(mcp.New())
	kind.Register(server.New())
	kind.Register(skill.New())
	kind.Register(workflow.New())
}

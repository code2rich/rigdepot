Fixtures of the probe kind, which exists only in the suite's own tests (kindtest_test.go). The
probe is a single-file kind under probes/<code>.yaml with a prompt and, optionally, a command and
the name of a secret: an MCP server over stdio where the tool takes one, a skill elsewhere.

`mapper/` holds the fixtures of a second test kind, an environment under envs/<code>.yaml with a
tier, an admin address and a shared account. It is a kind.Mapper with no forms of its own, the
way the environment, server and database kinds are.

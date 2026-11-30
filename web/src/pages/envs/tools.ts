// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Which tools of a database's channel (an MCP server bound to an environment) the AI is given through the
// single entry, and why the others are not. The rule is the command line's (internal/mcprun, Server.Hidden)
// for the first stage, which has no grants yet: a dev environment gives every tool; a test one only the
// tools the repository marks with a statement and not with writes; staging and production give none.

import { BRAND } from '../../brand.gen'
import type { Tier } from './tiers'

/** A tool as the MCP server's definition lists it (tools[] of mcp/<code>.yaml). */
export interface ChannelTool {
  name: string
  summary?: string
  writes?: boolean
  statement?: string
}

/** Why a tool is not given: the tier gives none, it writes, or the repository does not say what it does. */
export type Hidden = 'tier' | 'writes' | 'unmarked'

export interface GivenTool extends ChannelTool {
  hidden?: Hidden
}

/** hidden is why the AI is not given a tool of a channel in an environment of tier, or undefined. */
export function hidden(tier: Tier, tool: ChannelTool): Hidden | undefined {
  if (tier === 'staging' || tier === 'prod') return 'tier'
  if (tier !== 'test') return undefined
  if (tool.writes) return 'writes'
  if (!tool.statement) return 'unmarked'
  return undefined
}

/** channelTools reads tools[] from an MCP server's definition, keeping what is well formed. */
export function channelTools(definition: Record<string, unknown> | undefined): ChannelTool[] {
  const list = definition?.tools
  if (!Array.isArray(list)) return []
  const out: ChannelTool[] = []
  for (const x of list as unknown[]) {
    if (typeof x !== 'object' || x === null) continue
    const t = x as Record<string, unknown>
    if (typeof t.name !== 'string' || t.name === '') continue
    out.push({
      name: t.name,
      ...(typeof t.summary === 'string' ? { summary: t.summary } : {}),
      ...(t.writes === true ? { writes: true } : {}),
      ...(typeof t.statement === 'string' && t.statement ? { statement: t.statement } : {}),
    })
  }
  return out
}

/** given lists a channel's tools with why each hidden one is hidden. */
export function given(tier: Tier, tools: readonly ChannelTool[]): GivenTool[] {
  return tools.map((t) => {
    const why = hidden(tier, t)
    return why ? { ...t, hidden: why } : { ...t }
  })
}

/** entryTool is a channel's tool as the single entry names it (shop-db__query). */
export function entryTool(channel: string, tool: string): string {
  return `${channel}__${tool}`
}

/** claudeName is the full name Claude Code shows for a tool of the single entry. */
export function claudeName(channel: string, tool: string): string {
  return `mcp__${BRAND.mcpEntry}__${entryTool(channel, tool)}`
}

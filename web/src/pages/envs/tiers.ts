// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// What the environments page works out from the person's map (GET /api/v1/me/envmap), apart from how it
// looks: the four tiers, how many entries each has, the tier filter, the level the AI gets when an entry
// names none, and the line on an environment's card that says what the AI can do there. The rules are those
// of docs/architecture/14-environments.md for the first stage (v0.2): there are no grants yet, so what the
// AI can do follows only from the tier, the entry's level and its channel.

import type { Schemas } from '../../api/client'

export type EnvMap = Schemas['EnvMap']
export type Env = Schemas['EnvMapEnv']
export type Server = Schemas['EnvMapServer']
export type Database = Schemas['EnvMapDatabase']
export type Tier = Schemas['EnvTier']
export type Access = Schemas['EnvMyAccess']

/** The tiers from the least to the most guarded, the order of the strip and of the lanes. */
export const TIERS: readonly Tier[] = ['dev', 'test', 'staging', 'prod']

/** The tier filter: one tier, or all of them. */
export type TierFilter = Tier | 'all'

/** The three lists of the page. */
export type Tab = 'env' | 'server' | 'database'

/** Counts are how many environments, servers and databases a tier has. */
export interface Counts {
  envs: number
  servers: number
  databases: number
}

/** tierCounts counts the entries of each tier. */
export function tierCounts(map: EnvMap): Record<Tier, Counts> {
  const out = Object.fromEntries(TIERS.map((t) => [t, { envs: 0, servers: 0, databases: 0 }])) as Record<
    Tier,
    Counts
  >
  for (const e of map.envs) out[e.tier].envs++
  for (const s of map.servers) out[s.tier].servers++
  for (const d of map.databases) out[d.tier].databases++
  return out
}

/** inTier says whether an entry passes the tier filter. */
export function inTier(filter: TierFilter, x: { tier: Tier }): boolean {
  return filter === 'all' || x.tier === filter
}

/** toggleTier is the filter after pressing a tier in the strip: pressing the chosen one shows all again. */
export function toggleTier(filter: TierFilter, tier: Tier): TierFilter {
  return filter === tier ? 'all' : tier
}

/** isEmpty says whether the person can see nothing at all. */
export function isEmpty(map: EnvMap): boolean {
  return map.envs.length === 0 && map.servers.length === 0 && map.databases.length === 0
}

/** Level is how far the AI may go: none, read, or write (databases) and exec (servers). */
export type Level = 'none' | 'read' | 'write' | 'exec'

/**
 * level is the AI's level on a server or a database, and whether it is the tier's default because the
 * entry names none: read on dev and test, none on staging and prod (14, "按级别的默认值").
 */
export function level(x: Server | Database): { level: Level; byDefault: boolean } {
  const named = x.access?.level
  if (named) return { level: named, byDefault: false }
  return { level: x.tier === 'dev' || x.tier === 'test' ? 'read' : 'none', byDefault: true }
}

/** Children are an environment's servers and databases. */
export function children(map: EnvMap, env: string): { servers: Server[]; databases: Database[] } {
  return {
    servers: map.servers.filter((s) => s.env === env),
    databases: map.databases.filter((d) => d.env === env),
  }
}

/** One thing the AI can do in an environment: query a database or read on a server, at a level. */
export interface Can {
  kind: 'database' | 'server'
  code: string
  level: Level
  /** The person has to set a secret first. */
  needsSecret: boolean
}

/**
 * CanDo is the card's line about the AI in an environment. `forbidden` for production; `can` when some
 * server or database of it is reachable through Rigdepot (now, or once a secret is set); otherwise why not:
 * `not_granted` (staging until the access module), or `described` (nothing connects the AI to it).
 */
export type CanDo =
  { state: 'forbidden' } | { state: 'can'; items: Can[] } | { state: 'not_granted' } | { state: 'described' }

/** canDo works out an environment's card line from its own access and its servers' and databases'. */
export function canDo(map: EnvMap, env: Env): CanDo {
  if (env.tier === 'prod' || env.my_access.state === 'forbidden') return { state: 'forbidden' }
  const { servers, databases } = children(map, env.code)
  const items: Can[] = []
  const add = (kind: Can['kind'], x: Server | Database) => {
    const a = x.my_access
    if (a.state !== 'allowed' && a.state !== 'needs_secret') return
    items.push({
      kind,
      code: x.code,
      level: a.level ?? level(x).level,
      needsSecret: a.state === 'needs_secret',
    })
  }
  for (const d of databases) add('database', d)
  for (const s of servers) add('server', s)
  if (items.length > 0) return { state: 'can', items }
  if (env.tier === 'staging' || env.my_access.state === 'not_granted') return { state: 'not_granted' }
  return { state: 'described' }
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

import { describe, expect, it } from 'vitest'
import {
  canDo,
  inTier,
  isEmpty,
  level,
  tierCounts,
  toggleTier,
  type Database,
  type Env,
  type EnvMap,
  type Server,
} from './tiers'

const env = (code: string, tier: Env['tier'], my: Env['my_access'] = { state: 'no_channel' }): Env => ({
  code,
  name: code,
  scope: 'shop',
  tier,
  urls: [],
  accounts: [],
  depends: [],
  rules: [],
  my_access: my,
})

const server = (code: string, e: Env, my: Server['my_access'], lvl?: 'none' | 'read' | 'exec'): Server => ({
  code,
  name: code,
  scope: 'shop',
  env: e.code,
  tier: e.tier,
  host: code + '.example.com',
  paths: [],
  ...(lvl ? { access: { level: lvl } } : {}),
  my_access: my,
})

const db = (code: string, e: Env, my: Database['my_access'], lvl?: 'none' | 'read' | 'write'): Database => ({
  code,
  name: code,
  scope: 'shop',
  env: e.code,
  tier: e.tier,
  engine: 'mysql',
  notes: [],
  channels: [],
  ...(lvl ? { access: { level: lvl } } : {}),
  my_access: my,
})

const dev = env('shop-dev', 'dev', { state: 'allowed', level: 'read' })
const test = env('shop-test', 'test', { state: 'allowed', level: 'read' })
const staging = env('shop-staging', 'staging', { state: 'not_granted' })
const prod = env('shop-prod', 'prod', { state: 'forbidden' })

const prodApp = server('shop-prod-app', prod, { state: 'forbidden' })
const devDb = db('shop-dev-mysql', dev, {
  state: 'needs_secret',
  level: 'read',
  missing_secrets: ['SHOP_DEV_DB_RO'],
})
const testDb = db('shop-test-mysql', test, { state: 'allowed', level: 'read' }, 'read')
const testRedis = db('shop-test-redis', test, { state: 'no_channel' }, 'none')

const map: EnvMap = {
  envs: [dev, test, staging, prod],
  servers: [
    server('shop-test-app01', test, { state: 'no_channel' }, 'read'),
    server('shop-staging-app01', staging, { state: 'not_granted' }, 'read'),
    prodApp,
  ],
  databases: [devDb, testDb, testRedis, db('shop-staging-mysql', staging, { state: 'not_granted' }, 'read')],
}

describe('the tier strip', () => {
  it('counts every entry under its own tier', () => {
    expect(tierCounts(map)).toEqual({
      dev: { envs: 1, servers: 0, databases: 1 },
      test: { envs: 1, servers: 1, databases: 2 },
      staging: { envs: 1, servers: 1, databases: 1 },
      prod: { envs: 1, servers: 1, databases: 0 },
    })
  })

  it('filters by one tier, and pressing it again shows all', () => {
    expect(map.databases.filter((d) => inTier('test', d)).map((d) => d.code)).toEqual([
      'shop-test-mysql',
      'shop-test-redis',
    ])
    expect(map.envs.filter((e) => inTier('all', e))).toHaveLength(4)
    expect(toggleTier('all', 'staging')).toBe('staging')
    expect(toggleTier('staging', 'staging')).toBe('all')
    expect(toggleTier('staging', 'prod')).toBe('prod')
  })

  it('knows a map with nothing in it', () => {
    expect(isEmpty({ envs: [], servers: [], databases: [] })).toBe(true)
    expect(isEmpty({ envs: [], servers: [], databases: [devDb] })).toBe(false)
  })
})

describe('the level of a server or a database', () => {
  it('is the one written, else the tier’s default', () => {
    expect(level(testDb)).toEqual({ level: 'read', byDefault: false })
    expect(level(testRedis)).toEqual({ level: 'none', byDefault: false })
    // No access written: read on dev and test, none on staging and production.
    expect(level(devDb)).toEqual({ level: 'read', byDefault: true })
    expect(level(prodApp)).toEqual({ level: 'none', byDefault: true })
    expect(level(server('x', staging, { state: 'not_granted' }))).toEqual({ level: 'none', byDefault: true })
  })
})

describe('what the AI can do in an environment', () => {
  it('forbids production, whatever its entries say', () => {
    expect(canDo(map, prod)).toEqual({ state: 'forbidden' })
  })

  it('lists the databases and servers it can reach, databases first', () => {
    expect(canDo(map, test)).toEqual({
      state: 'can',
      items: [{ kind: 'database', code: 'shop-test-mysql', level: 'read', needsSecret: false }],
    })
    const both: EnvMap = {
      ...map,
      servers: [...map.servers, server('shop-test-app02', test, { state: 'allowed', level: 'read' })],
    }
    expect(canDo(both, test)).toMatchObject({
      state: 'can',
      items: [{ code: 'shop-test-mysql' }, { kind: 'server', code: 'shop-test-app02' }],
    })
  })

  it('counts an entry waiting for a secret, and says so', () => {
    expect(canDo(map, dev)).toEqual({
      state: 'can',
      items: [{ kind: 'database', code: 'shop-dev-mysql', level: 'read', needsSecret: true }],
    })
  })

  it('says staging is not given yet, and an environment without channels is only described', () => {
    expect(canDo(map, staging)).toEqual({ state: 'not_granted' })
    expect(canDo(map, env('pay-test', 'test'))).toEqual({ state: 'described' })
  })
})

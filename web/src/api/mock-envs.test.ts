// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// The stand-in's "what you can do" must be the server's: these are the cases of internal/envmap's TestResolve
// and TestResolveEnvironment (envmap_test.go), so the console shows against the stand-in what it shows
// against a real server.

import { describe, expect, it } from 'vitest'
import type { Schemas } from './client'
import { UNDEFINED_REF } from '../pages/resources/refusal'
import { access, draftRefusal, envAccess, envMap } from './mock-envs'

type Access = Schemas['EnvMyAccess']

describe('access, as envmap.Resolve', () => {
  const ch = true
  const cases: [
    string,
    Schemas['EnvTier'] | '',
    'none' | 'read' | 'write' | undefined,
    boolean,
    string[],
    Access,
  ][] = [
    ['dev, default level', 'dev', undefined, ch, [], { state: 'allowed', level: 'read' }],
    // Until the gate exists the map promises reading, whatever the file allows.
    ['dev, write', 'dev', 'write', ch, [], { state: 'allowed', level: 'read' }],
    ['test, write', 'test', 'write', ch, [], { state: 'allowed', level: 'read' }],
    ['test without a channel', 'test', undefined, false, [], { state: 'no_channel' }],
    ['test at level none', 'test', 'none', ch, [], { state: 'forbidden' }],
    ['test at level none without a channel', 'test', 'none', false, [], { state: 'forbidden' }],
    [
      'test, secrets missing',
      'test',
      undefined,
      ch,
      ['B', 'A'],
      { state: 'needs_secret', level: 'read', missing_secrets: ['A', 'B'] },
    ],
    ['staging', 'staging', 'read', ch, [], { state: 'not_granted' }],
    ['production', 'prod', 'read', ch, [], { state: 'forbidden' }],
    ['no tier', '', 'read', ch, [], { state: 'forbidden' }],
  ]
  for (const [name, tier, level, channel, missing, want] of cases) {
    it(name, () => expect(access(tier, level, channel, missing)).toEqual(want))
  }
})

describe('envAccess, as envmap.Resolve for an environment', () => {
  const server: Access = { state: 'no_channel' }
  const needs: Access = { state: 'needs_secret', level: 'read', missing_secrets: ['X'] }
  it('dev without anything is described only', () =>
    expect(envAccess('dev', [])).toEqual({ state: 'no_channel' }))
  it('test with a server is described only', () =>
    expect(envAccess('test', [server]).state).toBe('no_channel'))
  it('takes the most any child allows', () => expect(envAccess('test', [server, needs])).toEqual(needs))
  it('is forbidden when every child is', () =>
    expect(envAccess('test', [{ state: 'forbidden' }, { state: 'forbidden' }])).toEqual({
      state: 'forbidden',
    }))
  it('staging without anything is not granted', () =>
    expect(envAccess('staging', [])).toEqual({ state: 'not_granted' }))
  it('production without anything is forbidden', () =>
    expect(envAccess('prod', [])).toEqual({ state: 'forbidden' }))
})

describe('the stand-in map', () => {
  const map = envMap(['shop', 'pay'], ([en]) => en, false)
  const of = (code: string) =>
    [...map.envs, ...map.servers, ...map.databases].find((x) => x.code === code)?.my_access

  it('forbids the entries at level none, and hides how to reach them', () => {
    expect(of('shop-test-bastion')).toEqual({ state: 'forbidden' })
    expect(of('shop-test-redis')).toEqual({ state: 'forbidden' })
    const redis = map.databases.find((d) => d.code === 'shop-test-redis')
    expect(redis?.port).toBeUndefined()
    expect(redis?.channels).toEqual([])
  })

  it('promises reading only', () => {
    for (const x of [...map.envs, ...map.servers, ...map.databases]) {
      if (x.my_access.level) expect(x.my_access.level, x.code).toBe('read')
    }
  })
})

describe('draftRefusal, as the server refuses a document that came alone', () => {
  const none = () => undefined
  it('takes references to published entries of the right kind', () => {
    expect(draftRefusal('member-test-mysql', 'database', 'shop', { env: 'shop-test' }, none)).toBe(undefined)
    expect(
      draftRefusal('shop-db2', 'mcp', 'shop', { env: 'shop-test', database: 'shop-test-mysql' }, none),
    ).toBe(undefined)
  })

  it('refuses what is not published, itself, or of the wrong kind, as undefined-ref', () => {
    const codes = (r: ReturnType<typeof draftRefusal>) => [r?.code, ...(r?.errors ?? []).map((e) => e.code)]
    expect(codes(draftRefusal('x-app', 'server', 'org', { env: 'nowhere' }, none))).toEqual([
      'request.invalid',
      UNDEFINED_REF,
    ])
    expect(codes(draftRefusal('x-app', 'server', 'org', { env: 'shop-test', via: 'x-app' }, none))).toEqual([
      'request.invalid',
      UNDEFINED_REF,
    ])
    expect(
      draftRefusal('x-db', 'mcp', 'org', { env: 'shop-test', database: 'shop-test-app01' }, none)?.errors?.[0]
        ?.detail,
    ).toBe('database: "shop-test-app01" is not a database but of kind server')
    expect(
      draftRefusal('x-db', 'mcp', 'org', { env: 'shop-dev', database: 'shop-test-mysql' }, none)?.errors,
    ).toHaveLength(1)
    // Published elsewhere in the stand-in counts.
    expect(draftRefusal('x-app', 'server', 'org', { env: 'web-env' }, () => 'env')).toBe(undefined)
  })

  it('says where the document names each code, as the server does', () => {
    const fields = (r: ReturnType<typeof draftRefusal>) => (r?.errors ?? []).map((e) => e.field)
    expect(fields(draftRefusal('x-app', 'server', 'org', { env: 'nowhere' }, none))).toEqual(['env'])
    expect(fields(draftRefusal('x-app', 'server', 'org', { env: 'shop-test', via: 'x-app' }, none))).toEqual([
      'via',
    ])
    expect(
      fields(
        draftRefusal('x', 'env', 'org', { tier: 'test', depends: [{ name: 'SMS' }, { env: 'gone' }] }, none),
      ),
    ).toEqual(['depends[1].env'])
    expect(
      fields(draftRefusal('x-db', 'mcp', 'org', { env: 'shop-test', database: 'shop-test-app01' }, none)),
    ).toEqual(['database'])
  })

  it('keeps the "me" scope to dev environments, with the tier and the environment', () => {
    expect(draftRefusal('my-vm', 'env', 'me', { tier: 'dev' }, none)).toBe(undefined)
    expect(draftRefusal('my-vm', 'env', 'me', { tier: 'test' }, none)).toMatchObject({
      code: 'resource.personal_env_not_dev',
      params: { tier: 'test' },
    })
    expect(draftRefusal('my-db', 'database', 'me', { env: 'shop-test' }, none)).toMatchObject({
      code: 'resource.personal_env_not_dev',
      params: { tier: 'test', env: 'shop-test' },
    })
    expect(draftRefusal('my-db', 'database', 'me', { env: 'shop-dev' }, none)).toBe(undefined)
  })
})

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

import { describe, expect, it } from 'vitest'
import { blankForm, definitionOf, fileOf, levels, problems, repoPath, request, type Form } from './register'
import { channelTools, claudeName, given, hidden } from './tools'
import { scalar, toYaml } from './yaml'

const env = (patch: Partial<Form> = {}): Form => ({
  ...blankForm('env', 'shop'),
  name: '会员测试环境',
  code: 'member-test',
  ...patch,
})

describe('definitionOf', () => {
  it('writes an environment with only what was filled in', () => {
    const f = env({
      urls: [
        { name: '运营后台', url: 'https://member-test.example.com/admin' },
        { name: '', url: '' },
      ],
      accounts: [{ name: '运营管理员', user: 'ops-admin', secret: 'MEMBER_TEST_OPS' }],
      rules: '测试数据以 e2e- 开头\n\n  每天 02:00 重新部署  \n',
    })
    expect(definitionOf(f)).toEqual({
      tier: 'test',
      urls: [{ name: '运营后台', url: 'https://member-test.example.com/admin' }],
      accounts: [{ name: '运营管理员', user: 'ops-admin', password: '${secret:MEMBER_TEST_OPS}' }],
      rules: ['测试数据以 e2e- 开头', '每天 02:00 重新部署'],
    })
  })

  it('puts a server’s secret where its sign-in method takes it', () => {
    const base = { ...blankForm('server', 'shop', 'shop-test'), code: 'app02', host: 'app02.example.com' }
    expect(definitionOf({ ...base, user: 'deploy', secret: 'SSH_KEY' }).login).toEqual({
      method: 'ssh-key',
      user: 'deploy',
      key: '${secret:SSH_KEY}',
    })
    expect(definitionOf({ ...base, method: 'password', secret: 'APP_PW' }).login).toEqual({
      method: 'password',
      password: '${secret:APP_PW}',
    })
    expect(definitionOf({ ...base, method: 'none', user: 'x', secret: 'APP_PW' }).login).toEqual({
      method: 'none',
    })
    expect(definitionOf({ ...base, level: 'read' }).access).toEqual({ level: 'read' })
    expect(definitionOf(base).access).toBeUndefined()
  })

  it('writes a database with its read account as a reference', () => {
    const f: Form = {
      ...blankForm('database', 'shop', 'shop-test'),
      code: 'member-test-mysql',
      version: '8.0',
      host: 'mysql.member-test.example.com',
      port: '3306',
      database: 'member',
      readUser: 'ai_ro',
      readSecret: 'MEMBER_TEST_DB_RO',
      level: 'read',
    }
    expect(definitionOf(f)).toEqual({
      env: 'shop-test',
      engine: 'mysql',
      version: '8.0',
      host: 'mysql.member-test.example.com',
      port: 3306,
      database: 'member',
      accounts: { read: { user: 'ai_ro', password: '${secret:MEMBER_TEST_DB_RO}' } },
      access: { level: 'read' },
    })
    expect(request(f).kind).toBe('database')
    expect(repoPath('database', f.code)).toBe('databases/member-test-mysql.yaml')
  })
})

describe('problems', () => {
  it('passes a good form', () => {
    expect(problems(env())).toEqual({})
  })

  it('refuses a password typed where a secret name goes', () => {
    const f = env({ accounts: [{ name: 'a', user: 'b', secret: 'hunter2!' }] })
    expect(problems(f)['accounts.0.secret']).toBe('envs.reg.err.secret')
  })

  it('refuses a user name and password in an address', () => {
    const f = env({ urls: [{ name: 'x', url: 'https://ops:pw@example.com/' }] })
    expect(problems(f)['urls.0.url']).toBe('envs.reg.err.url_userinfo')
    expect(problems(env({ urls: [{ name: 'x', url: 'ftp://example.com' }] }))['urls.0.url']).toBe(
      'envs.reg.err.url',
    )
  })

  it('keeps the AI level within what the tier allows', () => {
    const db: Form = { ...blankForm('database', 'shop', 'shop-prod'), name: 'x', code: 'x-db', level: 'read' }
    expect(problems(db, 'prod').level).toBe('envs.reg.err.level')
    expect(problems(db, 'staging').level).toBeUndefined()
    expect(problems({ ...db, level: 'write' }, 'staging').level).toBe('envs.reg.err.level')
    expect(problems({ ...db, engine: 'redis' }, 'test').level).toBe('envs.reg.err.level')
    expect(problems({ ...db, level: '' }, 'prod').level).toBeUndefined()
  })

  it('wants a host without a scheme or a user, and a server not reached through itself', () => {
    const s: Form = { ...blankForm('server', 'shop', 'shop-test'), name: 'x', code: 'app', host: 'ssh://app' }
    expect(problems(s).host).toBe('envs.reg.err.host')
    expect(problems({ ...s, host: 'app', via: 'app' }).via).toBe('envs.reg.err.via_self')
  })
})

describe('levels', () => {
  it('follows the envtier check', () => {
    expect(levels('server', 'prod')).toEqual(['none'])
    expect(levels('database', 'staging', 'postgres')).toEqual(['none', 'read'])
    expect(levels('database', 'test', 'mongodb')).toEqual(['none'])
    expect(levels('server', 'dev')).toEqual(['none', 'read', 'exec'])
    expect(levels('database', 'dev', 'mysql')).toEqual(['none', 'read', 'write'])
  })
})

describe('tools', () => {
  const tools = channelTools({
    tools: [
      { name: 'query', statement: 'sql' },
      { name: 'list_tables' },
      { name: 'execute', writes: true, statement: 'sql' },
      { summary: 'no name' },
    ],
  })

  it('reads the listed tools', () => {
    expect(tools.map((t) => t.name)).toEqual(['query', 'list_tables', 'execute'])
    expect(channelTools(undefined)).toEqual([])
  })

  it('hides as the single entry does', () => {
    expect(given('dev', tools).map((t) => t.hidden)).toEqual([undefined, undefined, undefined])
    expect(given('test', tools).map((t) => t.hidden)).toEqual([undefined, 'unmarked', 'writes'])
    expect(hidden('staging', { name: 'query', statement: 'sql' })).toBe('tier')
    expect(hidden('prod', { name: 'query', statement: 'sql' })).toBe('tier')
  })

  it('names a tool as Claude Code shows it', () => {
    expect(claudeName('shop-db', 'query')).toBe('mcp__rigdepot__shop-db__query')
  })
})

describe('toYaml', () => {
  it('quotes what YAML would read as something else', () => {
    expect(scalar('8.0')).toBe('"8.0"')
    expect(scalar('true')).toBe('"true"')
    expect(scalar('${secret:X}')).toBe('"${secret:X}"')
    expect(scalar('a: b')).toBe('"a: b"')
    expect(scalar('a, b', true)).toBe('"a, b"')
    expect(scalar('商城测试环境')).toBe('商城测试环境')
    expect(scalar('https://x.example.com/a')).toBe('https://x.example.com/a')
    expect(scalar(3306)).toBe('3306')
  })

  it('writes a repository file', () => {
    const f = env({
      urls: [{ name: '运营后台', url: 'https://member-test.example.com/admin' }],
      accounts: [{ name: '运营管理员', user: 'ops-admin', secret: 'MEMBER_TEST_OPS' }],
      rules: '用完自己清理',
    })
    expect(toYaml(fileOf(f))).toBe(
      [
        'meta:',
        '  name: 会员测试环境',
        '  scope: shop',
        '',
        'tier: test',
        '',
        'urls:',
        '  - name: 运营后台',
        '    url: https://member-test.example.com/admin',
        '',
        'accounts:',
        '  - name: 运营管理员',
        '    user: ops-admin',
        '    password: "${secret:MEMBER_TEST_OPS}"',
        '',
        'rules:',
        '  - 用完自己清理',
        '',
      ].join('\n'),
    )
  })

  it('writes nested maps and empty lists', () => {
    expect(toYaml({ env: 'a', login: { method: 'ssh-key' }, paths: [], allow: ['tail', 'grep'] })).toBe(
      'env: a\n\nlogin:\n  method: ssh-key\n\npaths: []\nallow: [tail, grep]\n',
    )
  })
})

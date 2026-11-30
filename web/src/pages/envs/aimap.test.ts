// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

import { describe, expect, it } from 'vitest'
import { goDuration, mapLanguage, renderMap, renderPage } from './aimap'
import type { EnvMap } from './tiers'

// The command line's golden files (internal/envmap/testdata/golden): the console's map must be the same.
const golden = import.meta.glob('../../../../internal/envmap/testdata/golden/**/*.md', {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

function goldenFile(lang: string, path: string): string {
  const key = `../../../../internal/envmap/testdata/golden/${lang}/${path}`
  const text = golden[key]
  if (text === undefined) throw new Error(`no golden file ${key}`)
  return text
}

/**
 * The map of internal/envmap's TestGolden (shop() in envmap_test.go) as GET /me/envmap gives it, with the
 * access envmap.Resolve works out. Like that test, some free text has a secret reference and an address a
 * password, by mistake: neither may reach the map.
 */
const shop: EnvMap = {
  envs: [
    {
      code: 'shop-test',
      name: '商城测试环境',
      summary: '商城的集成测试环境，每天 02:00 从主干自动部署',
      scope: 'shop',
      tier: 'test',
      urls: [
        { name: '运营后台', url: 'https://shop-test.example.com/admin' },
        { name: '接口文档', url: 'https://ops:hunter2@shop-test.example.com/api/docs' },
      ],
      accounts: [{ name: '运营管理员', user: 'ops-admin' }],
      depends: [
        { env: 'shop-staging', note: '上线前在预发验证' },
        { env: 'pay-test', note: '下单走支付测试环境' },
        { name: '短信网关沙箱', url: 'https://sms-sandbox.example.com', note: '验证码固定 000000' },
      ],
      rules: [
        '测试数据一律以 e2e- 开头，用完自己清理',
        '运营后台的口令是 ${secret:SHOP_TEST_OPS_PASSWORD}，找使用者要',
      ],
      my_access: { state: 'allowed', level: 'read' },
    },
    {
      code: 'shop-staging',
      name: '商城预发',
      summary: '和生产同配置',
      scope: 'shop',
      tier: 'staging',
      urls: [{ name: '运营后台', url: 'https://shop-staging.example.com/admin' }],
      accounts: [{ name: '运营管理员', user: 'ops-admin' }],
      depends: [],
      rules: [],
      my_access: { state: 'not_granted' },
    },
    {
      code: 'shop-prod',
      name: '商城生产',
      scope: 'shop',
      tier: 'prod',
      urls: [{ name: '运营后台', url: 'https://admin.shop.example.com/' }],
      accounts: [{ name: '巡检账号', user: 'patrol' }],
      depends: [],
      rules: ['生产的变更一律走变更流程'],
      my_access: { state: 'forbidden' },
    },
  ],
  servers: [
    {
      code: 'shop-test-app01',
      name: '商城测试应用服务器',
      summary: '跑 shop-api 和定时任务 shop-job',
      scope: 'shop',
      env: 'shop-test',
      tier: 'test',
      host: 'app01.shop-test.example.com',
      os: 'linux',
      role: '应用服务器（shop-api、shop-job）',
      via: 'shop-test-bastion',
      login: { method: 'ssh-key', user: 'deploy' },
      paths: [{ path: '/var/log/shop/', note: '应用日志，按天切分' }],
      access: { level: 'read', allow: ['tail', 'grep'] },
      my_access: { state: 'no_channel' },
    },
    {
      code: 'shop-prod-app01',
      name: '商城生产应用服务器',
      scope: 'shop',
      env: 'shop-prod',
      tier: 'prod',
      host: 'app01.shop.example.com',
      os: 'linux',
      role: 'shop-api',
      via: 'shop-prod-bastion',
      login: { method: 'ssh-key', user: 'deploy' },
      paths: [],
      my_access: { state: 'forbidden' },
    },
  ],
  databases: [
    {
      code: 'shop-test-mysql',
      name: '商城测试库',
      summary: '订单、商品、用户',
      scope: 'shop',
      env: 'shop-test',
      tier: 'test',
      engine: 'mysql',
      version: '8.0',
      host: 'mysql.shop-test.example.com',
      port: 3306,
      database: 'shop',
      via: 'shop-test-bastion',
      accounts: { read: { user: 'ai_ro', ai: true }, write: { user: 'shop_app', ai: false } },
      notes: ['金额字段都是「分」，整数', '软删除：deleted_at 不为空的行当作不存在'],
      access: { level: 'read', max_rows: 200, timeout: '30s' },
      channels: [{ code: 'shop-db', kind: 'mcp', name: 'shop-db' }],
      my_access: { state: 'allowed', level: 'read' },
    },
    {
      code: 'shop-test-pg',
      name: '商城测试报表库',
      scope: 'shop',
      env: 'shop-test',
      tier: 'test',
      engine: 'postgres',
      host: 'pg.shop-test.example.com',
      database: 'report',
      accounts: { read: { user: 'report_ro', ai: true } },
      notes: [],
      channels: [{ code: 'shop-report-db', kind: 'mcp', name: 'shop-report-db' }],
      my_access: {
        state: 'needs_secret',
        level: 'read',
        missing_secrets: ['SHOP_TEST_PG_RO', 'SHOP_TEST_PG_RO'],
      },
    },
    {
      code: 'shop-test-redis',
      name: '商城测试缓存',
      scope: 'shop',
      env: 'shop-test',
      tier: 'test',
      engine: 'redis',
      host: 'redis.shop-test.example.com',
      port: 6379,
      notes: [],
      access: { level: 'none' },
      channels: [],
      my_access: { state: 'forbidden' },
    },
    {
      code: 'shop-staging-mysql',
      name: '商城预发库',
      scope: 'shop',
      env: 'shop-staging',
      tier: 'staging',
      engine: 'mysql',
      host: 'mysql.shop-staging.example.com',
      port: 3306,
      database: 'shop',
      via: 'shop-staging-bastion',
      accounts: { read: { user: 'ai_ro', ai: true } },
      notes: [],
      access: { level: 'read' },
      channels: [{ code: 'shop-staging-db', kind: 'mcp', name: 'shop-staging-db' }],
      my_access: { state: 'not_granted' },
    },
    {
      code: 'shop-prod-mysql',
      name: '商城生产库',
      scope: 'shop',
      env: 'shop-prod',
      tier: 'prod',
      engine: 'mysql',
      host: 'mysql.shop.example.com',
      port: 3306,
      database: 'shop',
      accounts: { read: { user: 'ai_ro', ai: true } },
      notes: [],
      channels: [{ code: 'shop-prod-db', kind: 'mcp', name: 'shop-prod-db' }],
      my_access: { state: 'forbidden' },
    },
  ],
}

describe('renderMap', () => {
  for (const lang of ['en', 'zh-CN']) {
    it(`writes what the command line writes · ${lang}`, () => {
      const out = renderMap(shop, lang)
      expect(out.skill).toBe(goldenFile(lang, 'SKILL.md'))
      expect(out.pages.map((p) => p.env)).toEqual(['shop-test', 'shop-staging', 'shop-prod'])
      for (const p of out.pages) expect(p.text, p.env).toBe(goldenFile(lang, `references/${p.env}.md`))
    })
  }

  it('never writes a secret reference or a password in an address', () => {
    const out = renderMap(shop, 'en')
    for (const text of [out.skill, ...out.pages.map((p) => p.text)]) {
      expect(text).not.toContain('${secret:')
      expect(text).not.toContain('hunter2')
    }
  })

  it('gives servers and databases whose environment is not in the map a page of their own', () => {
    const map: EnvMap = {
      envs: [],
      servers: [],
      databases: shop.databases.filter((d) => d.env === 'shop-test'),
    }
    const page = renderPage(map, 'shop-test', 'en')
    expect(page).toContain("This environment's own description is not in your map")
    // The most its databases allow.
    expect(page).toContain('- **What you can do**: Query the database (read-only)\n')
    expect(renderPage(map, 'shop-prod', 'en')).toBeUndefined()
  })
})

describe('mapLanguage', () => {
  it('falls back to English', () => {
    expect(mapLanguage('zh-TW')).toBe('zh-CN')
    expect(mapLanguage('fr')).toBe('en')
    expect(mapLanguage('en-XA')).toBe('en')
  })
})

describe('goDuration', () => {
  it('prints a timeout as Go does', () => {
    expect(goDuration('30s')).toBe('30s')
    expect(goDuration('90s')).toBe('1m30s')
    expect(goDuration('2m')).toBe('2m0s')
    expect(goDuration('1h')).toBe('1h0m0s')
    expect(goDuration('500ms')).toBe('500ms')
    expect(goDuration('2000ms')).toBe('2s')
  })
})

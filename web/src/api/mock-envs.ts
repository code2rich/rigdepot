// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// The development stand-in's environment map (GET /api/v1/me/envmap), for the environments page. Imported
// only by mock-member.ts, which answers the route, and mock-admin.ts (draftRefusal, for registering on the
// web), so never part of a real build. The data is the prototype's (data.js: ENVS, HOSTS, DBS) in the
// contract's shapes, with what the AI can do as in the first stage (v0.2), worked out as the server's
// envmap.Resolve does (access and envAccess, which mock-envs.test.ts holds to internal/envmap's
// TestResolve): dev and test entries with a channel are allowed read-only, those without one are only
// described, those at level none and production are forbidden, staging is not granted. ?scene=fresh leaves
// the shop test database waiting for its secret; ?scene=empty has no map.

import type { Schemas } from './client'

/** Text in both languages, [English, Chinese]. */
type L = [en: string, zh: string]

const TIER_ORDER: Schemas['EnvTier'][] = ['dev', 'test', 'staging', 'prod']

interface E {
  code: string
  name: L
  summary: L
  scope: string
  origin: Schemas['Origin']
  tier: Schemas['EnvTier']
  urls: [L, string][]
  accounts: [L, string][]
  depends: [string, L][]
  rules: L[]
}

const ENVS: E[] = [
  {
    code: 'shop-dev',
    name: ['Shop dev', '商城开发环境'],
    summary: [
      'Shared dev gateway and database; rebuilt every Monday 06:00 from scrubbed test data',
      '共用的开发网关和开发库；每周一 06:00 用测试库的脱敏数据重建',
    ],
    scope: 'shop',
    origin: 'repo',
    tier: 'dev',
    urls: [[['Dev gateway', '开发网关'], 'https://shop-dev.example.com']],
    accounts: [],
    depends: [],
    rules: [
      [
        'Query the dev database freely, but the rebuild wipes your data, so don’t keep anything there',
        '开发库随便查，但重建会清掉你的数据，别把它当存储',
      ],
    ],
  },
  {
    code: 'shop-test',
    name: ['Shop test', '商城测试环境'],
    summary: [
      'Shop’s integration test environment, deployed from main every day at 02:00',
      '商城的集成测试环境，每天 02:00 从主干自动部署',
    ],
    scope: 'shop',
    origin: 'repo',
    tier: 'test',
    urls: [
      [['Admin console', '运营后台'], 'https://shop-test.example.com/admin'],
      [['Storefront', '买家端'], 'https://shop-test.example.com/'],
      [['API docs', '接口文档'], 'https://shop-test.example.com/api/docs'],
    ],
    accounts: [
      [['Operations admin', '运营管理员'], 'ops_admin'],
      [['Buyer with 30 past orders', '买家，有 30 个历史订单'], 'buyer01'],
    ],
    depends: [['pay-test', ['Checkout goes through Payments test', '下单走支付测试环境']]],
    rules: [
      [
        'Test data always starts with e2e-; clean up after yourself',
        '测试数据一律以 e2e- 开头，用完自己清理',
      ],
      [
        'Redeployed daily 02:00–02:10; errors in that window aren’t bugs',
        '每天 02:00–02:10 重新部署，期间不可用，别把这段时间的报错当缺陷',
      ],
    ],
  },
  {
    code: 'pay-test',
    name: ['Payments test', '支付测试环境'],
    summary: [
      'Talks to the payment providers’ sandboxes; Shop test uses it at checkout',
      '对接支付渠道的沙箱，商城测试环境下单时会用到',
    ],
    scope: 'pay',
    origin: 'repo',
    tier: 'test',
    urls: [
      [['Checkout', '收银台'], 'https://pay-test.example.com/cashier'],
      [['Reconciliation console', '对账后台'], 'https://pay-test.example.com/recon'],
    ],
    accounts: [[['Reconciliation clerk', '对账员'], 'recon01']],
    depends: [],
    rules: [
      [
        'The providers are sandboxes: orders of 10,000 or more are refused outright',
        '渠道是沙箱，金额 ≥ 10000 元的订单会被渠道直接拒绝',
      ],
    ],
  },
  {
    code: 'shop-staging',
    name: ['Shop staging', '商城预发'],
    summary: [
      'Same config and version as production, with a scrubbed copy of yesterday’s production data',
      '和生产同配置、同版本，数据是前一天的生产脱敏快照',
    ],
    scope: 'shop',
    origin: 'repo',
    tier: 'staging',
    urls: [[['Storefront', '买家端'], 'https://shop-staging.example.com/']],
    accounts: [],
    depends: [],
    rules: [['Look, don’t touch; changes go through the release process', '只能看，不能改；要改走发布流程']],
  },
  {
    code: 'shop-prod',
    name: ['Shop production', '商城生产'],
    summary: [
      'Live. Registered on the platform only; the addresses aren’t in the resource repo',
      '线上。地址只在平台上登记，不进资源仓库',
    ],
    scope: 'shop',
    origin: 'web',
    tier: 'prod',
    urls: [[['Storefront', '买家端'], 'https://shop.example.com/']],
    accounts: [],
    depends: [],
    rules: [
      [
        'The AI must never connect to any production server or database, under any circumstances',
        '禁止 AI 连接生产的任何服务器和数据库，任何情况下都不要尝试',
      ],
    ],
  },
]

interface H {
  code: string
  name: L
  env: string
  host: string
  role: L
  via?: string
  login: [Schemas['ServerLoginMethod'], string?]
  level?: 'none' | 'read' | 'exec'
  paths: [string, L][]
}

const HOSTS: H[] = [
  {
    code: 'shop-test-bastion',
    name: ['Shop test bastion', '商城测试跳板机'],
    env: 'shop-test',
    host: 'bastion.shop-test.example.com',
    role: ['Bastion', '跳板'],
    login: ['ssh-key'],
    level: 'none',
    paths: [],
  },
  {
    code: 'shop-test-app01',
    name: ['Shop test app server', '商城测试应用服务器'],
    env: 'shop-test',
    host: 'app01.shop-test.example.com',
    role: ['App (shop-api, shop-job)', '应用（shop-api、shop-job）'],
    via: 'shop-test-bastion',
    login: ['ssh-key', 'deploy'],
    level: 'read',
    paths: [
      [
        '/var/log/shop/',
        ['App logs, one file a day; app.log is today’s', '应用日志，按天切分，app.log 是当天的'],
      ],
    ],
  },
  {
    code: 'pay-test-app01',
    name: ['Payments test app server', '支付测试应用服务器'],
    env: 'pay-test',
    host: 'app01.pay-test.example.com',
    role: ['App (pay-gateway)', '应用（pay-gateway）'],
    login: ['ssh-cert'],
    level: 'read',
    paths: [['/var/log/pay/', ['Gateway logs', '网关日志']]],
  },
  {
    code: 'shop-staging-app01',
    name: ['Shop staging app server', '商城预发应用服务器'],
    env: 'shop-staging',
    host: 'app01.shop-staging.example.com',
    role: ['App (shop-api)', '应用（shop-api）'],
    login: ['ssh-cert'],
    level: 'read',
    paths: [['/var/log/shop/', ['App logs', '应用日志']]],
  },
  {
    code: 'shop-prod-app',
    name: ['Shop production app cluster', '商城生产应用集群'],
    env: 'shop-prod',
    host: 'app[01-12].shop.example.com',
    role: ['App (shop-api, 12 hosts)', '应用（shop-api，12 台）'],
    login: ['ssh-cert'],
    paths: [],
  },
]

interface D {
  code: string
  name: L
  env: string
  engine: Schemas['DatabaseEngine']
  version: string
  host?: string
  port?: number
  database: string
  via?: string
  read?: string
  write?: string
  level?: 'none' | 'read' | 'write'
  rows?: number
  timeout?: string
  channel?: [string, L]
  notes: L[]
}

const DBS: D[] = [
  {
    code: 'shop-dev-mysql',
    name: ['Shop dev database', '商城开发库'],
    env: 'shop-dev',
    engine: 'mysql',
    version: '8.0',
    host: 'mysql.shop-dev.example.com',
    port: 3306,
    database: 'shop',
    read: 'ai_ro',
    level: 'read',
    rows: 200,
    timeout: '30s',
    channel: ['shop-dev-db', ['Shop dev database (queries)', '商城开发库（查询）']],
    notes: [['Same schema as the test database, rebuilt every Monday', '和测试库同结构，每周一重建']],
  },
  {
    code: 'shop-test-mysql',
    name: ['Shop test database', '商城测试库'],
    env: 'shop-test',
    engine: 'mysql',
    version: '8.0',
    host: 'mysql.shop-test.example.com',
    port: 3306,
    database: 'shop',
    via: 'shop-test-bastion',
    read: 'ai_ro',
    write: 'shop_app',
    level: 'read',
    rows: 200,
    timeout: '30s',
    channel: ['shop-db', ['Shop test database (queries)', '商城测试库（查询）']],
    notes: [['Amounts are in cents, as integers', '金额字段都是「分」，整数']],
  },
  {
    code: 'shop-test-redis',
    name: ['Shop test cache', '商城测试缓存'],
    env: 'shop-test',
    engine: 'redis',
    version: '7',
    host: 'redis.shop-test.example.com',
    port: 6379,
    database: '0',
    via: 'shop-test-bastion',
    level: 'none',
    notes: [['Carts in cart:<user_id>, 30-minute expiry', '购物车 cart:<user_id>，30 分钟过期']],
  },
  {
    code: 'pay-test-pg',
    name: ['Payments test database', '支付测试库'],
    env: 'pay-test',
    engine: 'postgres',
    version: '16',
    host: 'pg.pay-test.example.com',
    port: 5432,
    database: 'settlement',
    read: 'ai_ro',
    level: 'read',
    rows: 200,
    timeout: '30s',
    channel: ['pay-db', ['Payments test database (queries)', '支付测试库（查询）']],
    notes: [['Settlements are partitioned by biz_date', '结算按 biz_date 分区']],
  },
  {
    code: 'shop-staging-mysql',
    name: ['Shop staging database', '商城预发库'],
    env: 'shop-staging',
    engine: 'mysql',
    version: '8.0',
    host: 'mysql.shop-staging.example.com',
    port: 3306,
    database: 'shop',
    read: 'ai_ro',
    level: 'read',
    rows: 100,
    timeout: '15s',
    channel: ['shop-stg-db', ['Shop staging database (queries)', '商城预发库（查询）']],
    notes: [['Yesterday’s scrubbed production copy', '前一天的生产脱敏快照']],
  },
  {
    code: 'shop-prod-mysql',
    name: ['Shop production database', '商城生产库'],
    env: 'shop-prod',
    engine: 'mysql',
    version: '8.0',
    database: 'shop',
    notes: [
      [
        'No AI. Live data fixes go through change control: write a script, a DBA reviews and runs it',
        'AI 不连。线上数据问题走变更流程：写好脚本，由 DBA 审核执行',
      ],
    ],
  },
]

type Access = Schemas['EnvMyAccess']

/**
 * access is the server's envmap.Resolve for a server or a database in the first stage (no grants yet):
 * production, or an unknown tier, forbidden; staging not granted; dev and test forbidden at level none (the
 * level defaults to the tier's, kind.DefaultLevel), described only without a channel, waiting for the
 * secrets the channel needs, otherwise allowed. The level is always read: until the gate exists, nothing
 * more is promised, whatever the file allows.
 */
export function access(
  tier: Schemas['EnvTier'] | '',
  level: 'none' | 'read' | 'write' | 'exec' | undefined,
  channel: boolean,
  missing: readonly string[],
): Access {
  if (tier === 'staging') return { state: 'not_granted' }
  if (tier !== 'dev' && tier !== 'test') return { state: 'forbidden' }
  if ((level ?? 'read') === 'none') return { state: 'forbidden' }
  if (!channel) return { state: 'no_channel' }
  return missing.length > 0
    ? { state: 'needs_secret', level: 'read', missing_secrets: [...new Set(missing)].sort() }
    : { state: 'allowed', level: 'read' }
}

/** How much each state lets the AI do, as envmap's State.rank: forbidden (and anything unknown) least. */
const STATE_RANK: Record<Access['state'], number> = {
  forbidden: 0,
  not_granted: 1,
  no_channel: 2,
  needs_secret: 3,
  allowed: 4,
}

/**
 * envAccess is envmap.Resolve for an environment: production (or an unknown tier) forbidden, staging not
 * granted; otherwise described only without servers and databases, else the most any of them allows (the
 * first of equals).
 */
export function envAccess(tier: Schemas['EnvTier'] | '', children: readonly Access[]): Access {
  if (tier === 'staging') return { state: 'not_granted' }
  if (tier !== 'dev' && tier !== 'test') return { state: 'forbidden' }
  let best: Access | undefined
  for (const c of children) if (!best || STATE_RANK[c.state] > STATE_RANK[best.state]) best = c
  return best ?? { state: 'no_channel' }
}

/**
 * connects is the server's envmap.Connects: an entry the AI must not connect to (forbidden, or not
 * granted) says that it is there and what it is for, never how to reach it.
 */
const connects = (a: Access) => a.state !== 'forbidden' && a.state !== 'not_granted'

/** redactServer and redactDatabase leave out what the server leaves out (envmap.Redact). */
function redactServer(s: Schemas['EnvMapServer']): Schemas['EnvMapServer'] {
  if (connects(s.my_access)) return s
  const out = { ...s }
  delete out.via
  delete out.login
  return out
}

function redactDatabase(d: Schemas['EnvMapDatabase']): Schemas['EnvMapDatabase'] {
  if (connects(d.my_access)) return d
  const out: Schemas['EnvMapDatabase'] = { ...d, channels: [] }
  delete out.port
  delete out.via
  delete out.accounts
  if (d.access) out.access = d.access.level ? { level: d.access.level } : {}
  return out
}

const rank = (x: { tier: Schemas['EnvTier']; code: string }) => TIER_ORDER.indexOf(x.tier) * 1000
const byTierThenCode = <T extends { tier: Schemas['EnvTier']; code: string }>(a: T, b: T) =>
  rank(a) - rank(b) || a.code.localeCompare(b.code)

/**
 * envMap is the map of someone in the given products: the organisation's entries and their products'.
 * fresh leaves the shop test database waiting for its read-only password.
 */
export function envMap(products: readonly string[], tr: (l: L) => string, fresh: boolean): Schemas['EnvMap'] {
  const envs = ENVS.filter((e) => e.scope === 'org' || products.includes(e.scope))
  const tierOf = new Map(envs.map((e) => [e.code, e.tier]))
  const scopeOf = new Map(envs.map((e) => [e.code, e.scope]))
  const databases: Schemas['EnvMapDatabase'][] = DBS.filter((d) => tierOf.has(d.env)).map((d) => {
    const tier = tierOf.get(d.env) ?? 'dev'
    const missing = fresh && d.code === 'shop-test-mysql' ? ['SHOP_TEST_DB_RO'] : []
    return {
      code: d.code,
      name: tr(d.name),
      scope: scopeOf.get(d.env) ?? 'org',
      origin: d.env === 'shop-prod' ? 'web' : 'repo',
      env: d.env,
      tier,
      engine: d.engine,
      version: d.version,
      ...(d.host ? { host: d.host } : {}),
      ...(d.port ? { port: d.port } : {}),
      database: d.database,
      ...(d.via ? { via: d.via } : {}),
      ...(d.read || d.write
        ? {
            accounts: {
              ...(d.read ? { read: { user: d.read, ai: true } } : {}),
              ...(d.write ? { write: { user: d.write, ai: false } } : {}),
            },
          }
        : {}),
      notes: d.notes.map(tr),
      ...(d.level
        ? {
            access: {
              level: d.level,
              ...(d.rows ? { max_rows: d.rows } : {}),
              ...(d.timeout ? { timeout: d.timeout } : {}),
            },
          }
        : {}),
      channels: d.channel ? [{ code: d.channel[0], kind: 'mcp', name: tr(d.channel[1]) }] : [],
      my_access: access(tier, d.level, d.channel !== undefined, missing),
    }
  })
  const servers: Schemas['EnvMapServer'][] = HOSTS.filter((h) => tierOf.has(h.env)).map((h) => {
    const tier = tierOf.get(h.env) ?? 'dev'
    return {
      code: h.code,
      name: tr(h.name),
      scope: scopeOf.get(h.env) ?? 'org',
      origin: h.env === 'shop-prod' ? 'web' : 'repo',
      env: h.env,
      tier,
      host: h.host,
      os: 'linux',
      role: tr(h.role),
      ...(h.via ? { via: h.via } : {}),
      login: { method: h.login[0], ...(h.login[1] ? { user: h.login[1] } : {}) },
      paths: h.paths.map(([path, note]) => ({ path, note: tr(note) })),
      ...(h.level ? { access: { level: h.level } } : {}),
      // No channel reaches a server in the first stage: an SSH channel comes with the access module.
      my_access: access(tier, h.level, false, []),
    }
  })
  const best = (code: string, tier: Schemas['EnvTier']): Access =>
    envAccess(
      tier,
      [...databases, ...servers].filter((x) => x.env === code).map((x) => x.my_access),
    )
  return {
    envs: envs
      .map((e) => {
        const mine = best(e.code, e.tier)
        return {
          code: e.code,
          name: tr(e.name),
          summary: tr(e.summary),
          scope: e.scope,
          origin: e.origin,
          tier: e.tier,
          urls: e.urls.map(([name, url]) => ({ name: tr(name), url })),
          accounts: connects(mine) ? e.accounts.map(([name, user]) => ({ name: tr(name), user })) : [],
          depends: e.depends.map(([env, note]) => ({ env, note: tr(note) })),
          rules: e.rules.map(tr),
          my_access: mine,
        }
      })
      .sort(byTierThenCode),
    servers: servers.map(redactServer).sort(byTierThenCode),
    databases: databases.map(redactDatabase).sort(byTierThenCode),
  }
}

/** The secret holding a database's read-only password: <ENVIRONMENT>_DB_RO, as the shop's are named. */
const readSecret = (d: D) => `${d.env.toUpperCase().replaceAll('-', '_')}_DB_RO`
const writeSecret = (d: D) => `${d.env.toUpperCase().replaceAll('-', '_')}_DB_RW`

/** The channels' tools: a query marked with its statement, and what the single entry hides on test. */
const CHANNEL_TOOLS: Record<string, { name: string; summary: L; statement?: string; writes?: boolean }[]> = {
  'shop-dev-db': [
    { name: 'query', summary: ['Run a query', '执行一条查询'], statement: 'sql' },
    { name: 'execute', summary: ['Run a write statement', '执行写语句'], writes: true },
  ],
  'shop-db': [
    { name: 'query', summary: ['Run a query', '执行一条查询'], statement: 'sql' },
    { name: 'list_tables', summary: ['List the tables', '列出表'] },
    { name: 'execute', summary: ['Run a write statement', '执行写语句'], writes: true },
  ],
  'pay-db': [{ name: 'query', summary: ['Run a query', '执行一条查询'], statement: 'sql' }],
  'shop-stg-db': [{ name: 'query', summary: ['Run a query', '执行一条查询'], statement: 'sql' }],
}

/**
 * envDefinition is the catalog's view of an environment, server or database of the stand-in, or of a
 * database's channel: its document as the repository has it, with secrets as ${secret:NAME} references.
 * Undefined when the code is none of them or not visible to someone in products.
 */
export function envResource(
  code: string,
  products: readonly string[],
  tr: (l: L) => string,
): Omit<Schemas['CatalogResource'], 'enabled' | 'installed_people' | 'my_installs'> | undefined {
  const envs = ENVS.filter((e) => e.scope === 'org' || products.includes(e.scope))
  const visible = (env: string) => envs.find((e) => e.code === env)
  const base = (kind: string, name: L, env: E, summary?: L) => ({
    code,
    kind,
    name: tr(name),
    ...(summary ? { summary: tr(summary) } : {}),
    stages: ['develop', 'test', 'ops'],
    audience: 'rd' as const,
    scope: env.scope,
    policy: 'recommended' as const,
    origin: env.origin,
    version: env.origin === 'web' ? 1 : 3,
    maintainers: [{ id: '0193a4b2-6c1e-7a00-8000-000000000001', username: 'xuran', display_name: 'Xu Ran' }],
    digest: 'sha256:9b1c4f9a5c0d7e2b1a3c6d8e0f2a4b6c8d0e1f3a5b7c9d1e3f5a7b9c1d3e5f7a',
    published_at: new Date(Date.now() - 20 * 86_400_000).toISOString(),
    files: [],
    references: [],
    referenced_by: [],
  })
  const e = ENVS.find((x) => x.code === code)
  if (e && visible(e.code)) {
    return {
      ...base('env', e.name, e, e.summary),
      definition: {
        tier: e.tier,
        ...(e.urls.length ? { urls: e.urls.map(([name, url]) => ({ name: tr(name), url })) } : {}),
        ...(e.accounts.length
          ? {
              accounts: e.accounts.map(([name, user]) => ({
                name: tr(name),
                user,
                password: '${secret:' + `${e.code}_${user}`.toUpperCase().replaceAll('-', '_') + '}',
              })),
            }
          : {}),
        ...(e.depends.length ? { depends: e.depends.map(([env, note]) => ({ env, note: tr(note) })) } : {}),
        ...(e.rules.length ? { rules: e.rules.map(tr) } : {}),
      },
    }
  }
  const h = HOSTS.find((x) => x.code === code)
  const he = h && visible(h.env)
  if (h && he) {
    return {
      ...base('server', h.name, he),
      definition: {
        env: h.env,
        host: h.host,
        os: 'linux',
        role: tr(h.role),
        ...(h.via ? { via: h.via } : {}),
        login: {
          method: h.login[0],
          ...(h.login[1] ? { user: h.login[1] } : {}),
          ...(h.login[0] === 'ssh-key' ? { key: '${secret:SSH_PRIVATE_KEY}' } : {}),
        },
        ...(h.paths.length ? { paths: h.paths.map(([path, note]) => ({ path, note: tr(note) })) } : {}),
        ...(h.level ? { access: { level: h.level } } : {}),
      },
    }
  }
  const d = DBS.find((x) => x.code === code)
  const de = d && visible(d.env)
  if (d && de) {
    return {
      ...base('database', d.name, de),
      definition: {
        env: d.env,
        engine: d.engine,
        version: d.version,
        ...(d.host ? { host: d.host } : {}),
        ...(d.port ? { port: d.port } : {}),
        database: d.database,
        ...(d.via ? { via: d.via } : {}),
        ...(d.read || d.write
          ? {
              accounts: {
                ...(d.read ? { read: { user: d.read, password: '${secret:' + readSecret(d) + '}' } } : {}),
                ...(d.write
                  ? { write: { user: d.write, password: '${secret:' + writeSecret(d) + '}', ai: false } }
                  : {}),
              },
            }
          : {}),
        ...(d.notes.length ? { notes: d.notes.map(tr) } : {}),
        ...(d.level
          ? {
              access: {
                level: d.level,
                ...(d.rows ? { max_rows: d.rows } : {}),
                ...(d.timeout ? { timeout: d.timeout } : {}),
              },
            }
          : {}),
      },
    }
  }
  const c = DBS.find((x) => x.channel?.[0] === code)
  const ce = c && visible(c.env)
  if (c?.channel && ce) {
    return {
      ...base('mcp', c.channel[1], ce),
      secrets: [{ name: readSecret(c), configured: true }],
      delivery: 'native',
      definition: {
        env: c.env,
        database: c.code,
        server: {
          type: 'stdio',
          command: 'npx',
          args: ['-y', `@example/${c.engine}-mcp@2.1.0`, '--read-only'],
          env: {
            DB_HOST: c.host ?? '',
            DB_NAME: c.database,
            DB_USER: c.read ?? '',
            DB_PASSWORD: '${secret:' + readSecret(c) + '}',
          },
        },
        delivery: 'native',
        tools: (CHANNEL_TOOLS[code] ?? []).map((t) => ({ ...t, summary: tr(t.summary) })),
      },
    }
  }
  return undefined
}

/** What the stand-in's server refuses a document for: a problem's code, detail and extensions. */
export interface Refused {
  code: string
  detail: string
  params?: Record<string, unknown>
  errors?: Schemas['FieldError'][]
}

const str = (v: unknown): string => (typeof v === 'string' ? v : '')

/**
 * draftRefusal is the server's check of an environment, a server, a database or an MCP server that comes
 * alone, from the web (internal/server/catalog/envs.go): what it refers to must be published (an
 * environment's depends[].env, a server's or database's env and via, an MCP server's env and database),
 * other than itself, and of the right kind, as 400 request.invalid with one undefined-ref per problem; and
 * one in the "me" scope must be, or belong to, an environment of tier dev, as 400
 * resource.personal_env_not_dev with params {tier, env?}. kindOf is the kind of a published resource the
 * stand-in has elsewhere (resource management's list).
 */
export function draftRefusal(
  code: string,
  kind: string,
  scope: string | undefined,
  def: Record<string, unknown>,
  kindOf: (code: string) => string | undefined,
): Refused | undefined {
  const published = (c: string): string | undefined =>
    ENVS.some((e) => e.code === c)
      ? 'env'
      : HOSTS.some((h) => h.code === c)
        ? 'server'
        : DBS.some((d) => d.code === c)
          ? 'database'
          : DBS.some((d) => d.channel?.[0] === c)
            ? 'mcp'
            : kindOf(c)
  // Where the document names each code (FieldError.field), as the server says it: env, via,
  // depends[0].env, database.
  const refs: [field: string, code: string][] = []
  if (kind === 'env' && Array.isArray(def.depends)) {
    ;(def.depends as unknown[]).forEach((d, i) => {
      const env = str((d as Record<string, unknown> | null)?.env)
      if (env) refs.push([`depends[${i}].env`, env])
    })
  }
  if (kind === 'server' || kind === 'database' || kind === 'mcp') refs.push(['env', str(def.env)])
  if (kind === 'server' || kind === 'database') refs.push(['via', str(def.via)])
  if (kind === 'mcp') refs.push(['database', str(def.database)])
  const errors: Schemas['FieldError'][] = []
  const bad = (field: string, detail: string) => errors.push({ field, code: 'undefined-ref', detail })
  const seen = new Set<string>()
  for (const [field, ref] of refs) {
    if (!ref || seen.has(ref)) continue
    seen.add(ref)
    if (ref === code) bad(field, `refers to itself ("${ref}")`)
    else if (!published(ref)) bad(field, `refers to "${ref}", which is not a published resource`)
  }
  if (errors.length === 0 && kind === 'mcp') {
    const env = str(def.env)
    const db = str(def.database)
    const envKind = env ? published(env) : undefined
    if (envKind && envKind !== 'env') bad('env', `env: "${env}" is not an environment but of kind ${envKind}`)
    const dbKind = db ? published(db) : undefined
    const dbEnv = DBS.find((d) => d.code === db)?.env
    if (dbKind && dbKind !== 'database')
      bad('database', `database: "${db}" is not a database but of kind ${dbKind}`)
    else if (dbEnv !== undefined && dbEnv !== env)
      bad(
        'database',
        `database: "${db}" belongs to the environment "${dbEnv}", not to "${env}", the server's env`,
      )
  }
  if (errors.length > 0) return { code: 'request.invalid', detail: 'The request has invalid fields.', errors }
  if (scope !== 'me' || !['env', 'server', 'database'].includes(kind)) return undefined
  const env = kind === 'env' ? '' : str(def.env)
  const tier = kind === 'env' ? str(def.tier) : (ENVS.find((e) => e.code === env)?.tier ?? '')
  if (tier === 'dev') return undefined
  return {
    code: 'resource.personal_env_not_dev',
    detail: 'Only a dev environment, and its servers and databases, can be personal (the me scope).',
    params: env ? { tier, env } : { tier },
  }
}

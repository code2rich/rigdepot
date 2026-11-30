// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Registering an environment, a server or a database (the prototype's envNew dialog, and the same three
// kinds in resource management): the form people fill in, what is wrong with it, and the document it
// becomes. A password or key is never typed here: the form only holds the NAME of a secret, and the
// document gets a whole ${secret:NAME} reference (docs/architecture/14-environments.md, 密钥与安全). Which AI
// levels a tier allows is the envtier check's rule, so a form the check would refuse cannot be sent.

import type { Schemas } from '../../api/client'
import type { MessageKey } from '../../i18n'
import type { Level, Tier } from './tiers'

export type RegKind = 'env' | 'server' | 'database'

export const REG_KINDS: readonly RegKind[] = ['env', 'server', 'database']

export interface Link {
  name: string
  url: string
}

export interface Account {
  name: string
  user: string
  /** The name of the secret holding the password; empty for none. */
  secret: string
}

/** The level field: one of the levels, or empty for the tier's default. */
export type LevelChoice = '' | Level

export interface Form {
  kind: RegKind
  name: string
  code: string
  summary: string
  scope: string
  // An environment.
  tier: Tier
  urls: Link[]
  accounts: Account[]
  /** Rules for the AI, one per line. */
  rules: string
  // A server or a database.
  env: string
  host: string
  via: string
  level: LevelChoice
  // A server.
  os: '' | Schemas['ServerOS']
  role: string
  method: Schemas['ServerLoginMethod']
  user: string
  secret: string
  // A database.
  engine: Schemas['DatabaseEngine']
  version: string
  port: string
  database: string
  readUser: string
  readSecret: string
}

/** blankForm is a new form of a kind, in a scope. */
export function blankForm(kind: RegKind, scope: string, env = ''): Form {
  return {
    kind,
    name: '',
    code: '',
    summary: '',
    scope,
    tier: 'test',
    urls: [{ name: '', url: '' }],
    accounts: [],
    rules: '',
    env,
    host: '',
    via: '',
    level: '',
    os: 'linux',
    role: '',
    method: 'ssh-key',
    user: '',
    secret: '',
    engine: 'mysql',
    version: '',
    port: '',
    database: '',
    readUser: '',
    readSecret: '',
  }
}

/** The repository directory of each kind. */
export const DIRS: Record<RegKind, string> = { env: 'envs', server: 'servers', database: 'databases' }

/** repoPath is where a resource of the kind is written in the resource repository. */
export function repoPath(kind: RegKind, code: string): string {
  return `${DIRS[kind]}/${code || '<code>'}.yaml`
}

/** ref is a whole reference to a secret, the only way the document holds a password or a key. */
export function ref(name: string): string {
  return '${secret:' + name + '}'
}

export const CODE = /^[a-z0-9]+(-[a-z0-9]+)*$/
export const SECRET_NAME = /^[A-Z][A-Z0-9_]{1,63}$/
const HOST = /^[^\s/@]+$/
const ADDRESS = /^https?:\/\/[^\s/?#]+/

/** Engines whose statements the gate can classify; the others are only described. */
export const GATED_ENGINES: readonly Schemas['DatabaseEngine'][] = ['mysql', 'postgres']

/**
 * levels are the AI levels a server or database may have in an environment of tier (the envtier check):
 * none in production, at most read on staging, and only none for an engine without a gate.
 */
export function levels(
  kind: 'server' | 'database',
  tier: Tier | undefined,
  engine?: Schemas['DatabaseEngine'],
): Level[] {
  if (kind === 'database' && engine && !GATED_ENGINES.includes(engine)) return ['none']
  if (tier === undefined || tier === 'prod') return ['none']
  if (tier === 'staging') return ['none', 'read']
  return kind === 'server' ? ['none', 'read', 'exec'] : ['none', 'read', 'write']
}

const trimmed = (s: string) => s.trim()
const filled = (l: Link) => l.name.trim() !== '' || l.url.trim() !== ''
const accountFilled = (a: Account) => a.name.trim() !== '' || a.user.trim() !== '' || a.secret !== ''

/** definitionOf is the document a form makes: the kind's file without meta. */
export function definitionOf(f: Form): Record<string, unknown> {
  const def: Record<string, unknown> = {}
  if (f.kind === 'env') {
    def.tier = f.tier
    const urls = f.urls.filter(filled).map((u) => ({ name: u.name.trim(), url: u.url.trim() }))
    if (urls.length) def.urls = urls
    const accounts = f.accounts.filter(accountFilled).map((a) => ({
      name: a.name.trim(),
      user: a.user.trim(),
      ...(a.secret ? { password: ref(a.secret) } : {}),
    }))
    if (accounts.length) def.accounts = accounts
    const rules = f.rules.split('\n').map(trimmed).filter(Boolean)
    if (rules.length) def.rules = rules
    return def
  }
  def.env = f.env
  if (f.kind === 'server') {
    def.host = f.host.trim()
    if (f.os) def.os = f.os
    if (f.role.trim()) def.role = f.role.trim()
    if (f.via) def.via = f.via
    const login: Record<string, unknown> = { method: f.method }
    if (f.method !== 'none') {
      if (f.user.trim()) login.user = f.user.trim()
      if (f.secret) login[f.method === 'password' ? 'password' : 'key'] = ref(f.secret)
    }
    def.login = login
  } else {
    def.engine = f.engine
    if (f.version.trim()) def.version = f.version.trim()
    if (f.host.trim()) def.host = f.host.trim()
    if (f.port.trim()) def.port = Number(f.port.trim())
    if (f.database.trim()) def.database = f.database.trim()
    if (f.via) def.via = f.via
    if (f.readUser.trim()) {
      def.accounts = {
        read: { user: f.readUser.trim(), ...(f.readSecret ? { password: ref(f.readSecret) } : {}) },
      }
    }
  }
  if (f.level) def.access = { level: f.level }
  return def
}

/** metaOf is the resource's meta: what every kind has. */
export function metaOf(f: Form): Schemas['PutDraftRequest']['meta'] {
  return {
    name: f.name.trim(),
    ...(f.summary.trim() ? { summary: f.summary.trim() } : {}),
    scope: f.scope,
    policy: 'recommended',
  }
}

/** fileOf is the whole repository file: meta first, then the document. */
export function fileOf(f: Form): Record<string, unknown> {
  const meta = metaOf(f)
  return {
    meta: { name: meta.name, ...(meta.summary ? { summary: meta.summary } : {}), scope: meta.scope },
    ...definitionOf(f),
  }
}

/** Problems are what is wrong with a form, by field: urls.0.url, accounts.1.secret, host… */
export type Problems = Record<string, MessageKey>

/**
 * problems checks a form against what the repository's schema and the envtier check require. envTier is
 * the tier of the environment a server or database belongs to, when known.
 */
export function problems(f: Form, envTier?: Tier): Problems {
  const out: Problems = {}
  if (!f.name.trim()) out.name = 'envs.reg.err.name'
  if (!CODE.test(f.code) || f.code.length < 2 || f.code.length > 48) out.code = 'envs.reg.err.code'
  const secret = (field: string, name: string) => {
    if (name && !SECRET_NAME.test(name)) out[field] = 'envs.reg.err.secret'
  }
  if (f.kind === 'env') {
    f.urls.forEach((u, i) => {
      if (!filled(u)) return
      if (!u.name.trim()) out[`urls.${i}.name`] = 'envs.reg.err.url_name'
      if (!ADDRESS.test(u.url.trim())) out[`urls.${i}.url`] = 'envs.reg.err.url'
      else if (/^https?:\/\/[^/?#]*@/.test(u.url.trim())) out[`urls.${i}.url`] = 'envs.reg.err.url_userinfo'
    })
    f.accounts.forEach((a, i) => {
      if (!accountFilled(a)) return
      if (!a.name.trim()) out[`accounts.${i}.name`] = 'envs.reg.err.account_name'
      if (!a.user.trim()) out[`accounts.${i}.user`] = 'envs.reg.err.account_user'
      secret(`accounts.${i}.secret`, a.secret)
    })
    return out
  }
  if (!CODE.test(f.env)) out.env = 'envs.reg.err.env'
  if (f.via && f.via === f.code) out.via = 'envs.reg.err.via_self'
  if (f.kind === 'server') {
    if (!HOST.test(f.host.trim())) out.host = 'envs.reg.err.host'
    if (f.method !== 'none') secret('secret', f.secret)
  } else {
    if (f.host.trim() && !HOST.test(f.host.trim())) out.host = 'envs.reg.err.host'
    const port = f.port.trim()
    if (port && !(/^[0-9]+$/.test(port) && Number(port) >= 1 && Number(port) <= 65535))
      out.port = 'envs.reg.err.port'
    secret('readSecret', f.readSecret)
  }
  if (f.level && !levels(f.kind, envTier, f.engine).includes(f.level)) out.level = 'envs.reg.err.level'
  return out
}

/** request is what PUT /resources/{code}/draft takes to register the form on the web. */
export function request(f: Form): Schemas['PutDraftRequest'] {
  return { kind: f.kind, meta: metaOf(f), definition: definitionOf(f) }
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// What the AI reads: the environment map skill (SKILL.md and references/<environment>.md), written from the
// person's map the way the command line writes it (internal/envmap, render.go), so the details drawer and
// the delivery preview can show it. The texts are the command line's own (locales/<tag>/envmap.json), and
// aimap.test.ts compares the output with internal/envmap's golden files, so the two cannot drift apart
// unnoticed. Like the command line, it never writes a ${secret:NAME} reference, a password in an address,
// or a way to connect by hand. The map is written in the console's language here; the command line uses
// the resource repository's.

import { BRAND } from '../../brand.gen'
import { FALLBACK, matchLocale } from '../../i18n/runtime'
import type { Access, Database, Env, EnvMap, Server, Tier } from './tiers'
import { TIERS } from './tiers'

type Messages = Readonly<Record<string, string>>

const files = import.meta.glob('../../../../locales/*/envmap.json', {
  import: 'default',
  eager: true,
}) as Record<string, Messages>

const catalogues = new Map(Object.entries(files).map(([path, m]) => [path.split('/').at(-2) ?? '', m]))

/** The name of the map's skill: the prefix and a fixed word, as the command line names it. */
export const MAP_SKILL = `${BRAND.prefix}environments`

/** mapLanguage is the language the map is written in for a console language: the best match, or English. */
export function mapLanguage(tag: string): string {
  return matchLocale([tag], [...catalogues.keys()])
}

/** The rank of an access when an environment takes the most its servers and databases allow. */
function rank(a: Access): number {
  switch (a.state) {
    case 'not_granted':
      return 1
    case 'no_channel':
      return 2
    case 'needs_secret':
      return 3
    case 'allowed':
      return 4
    default:
      return 0
  }
}

function tierRank(t: Tier): number {
  const i = TIERS.indexOf(t)
  return i < 0 ? TIERS.length : i
}

/** envAccess is an environment's access when it is not in the map itself: the most its entries allow. */
function envAccess(tier: Tier, children: readonly Access[]): Access {
  if (tier === 'prod' || !TIERS.includes(tier)) return { state: 'forbidden' }
  if (tier === 'staging') return { state: 'not_granted' }
  let best: Access | undefined
  for (const c of children) if (!best || rank(c) > rank(best)) best = c
  return best ?? { state: 'no_channel' }
}

/** A group is one environment of the map with its servers and databases. */
interface Group {
  code: string
  /** The environment's own entry; absent when only its servers or databases are in the map. */
  self?: Env
  tier: Tier
  access: Access
  servers: Server[]
  databases: Database[]
}

const byCode = (a: { code: string }, b: { code: string }) => (a.code < b.code ? -1 : a.code > b.code ? 1 : 0)

/** group puts the servers and databases under their environments, ordered by tier, then code. */
function group(map: EnvMap): Group[] {
  const groups = new Map<string, Group>()
  const get = (code: string, tier: Tier): Group => {
    let g = groups.get(code)
    if (!g) {
      g = { code, tier, access: { state: 'no_channel' }, servers: [], databases: [] }
      groups.set(code, g)
    }
    return g
  }
  for (const e of map.envs) {
    const g = get(e.code, e.tier)
    g.self = e
    g.tier = e.tier
    g.access = e.my_access
  }
  for (const s of [...map.servers].sort(byCode)) get(s.env, s.tier).servers.push(s)
  for (const d of [...map.databases].sort(byCode)) get(d.env, d.tier).databases.push(d)
  for (const g of groups.values()) {
    if (g.self) continue
    const children = [...g.servers, ...g.databases]
    g.tier = children.at(-1)?.tier ?? g.tier
    g.access = envAccess(
      g.tier,
      children.map((x) => x.my_access),
    )
  }
  return [...groups.values()].sort((a, b) => tierRank(a.tier) - tierRank(b.tier) || byCode(a, b))
}

const secretRef = /\$\{secret:([^}]*)\}/g

/** code writes s as inline code; empty stays empty. */
function code(s: string): string {
  if (s === '') return ''
  let fence = '`'
  while (s.includes(fence)) fence += '`'
  if (s.startsWith('`') || s.endsWith('`')) return `${fence} ${s} ${fence}`
  return fence + s + fence
}

/** cell makes text safe for a cell of a Markdown table. */
function cell(s: string): string {
  return s.replaceAll('|', '\\|')
}

/** withoutUserInfo drops the user name and password of an address that has them. */
function withoutUserInfo(address: string): string {
  try {
    const u = new URL(address)
    if (!u.username && !u.password) return address
    u.username = ''
    u.password = ''
    return u.toString()
  } catch {
    return address
  }
}

/** goDuration writes a timeout such as 90s the way Go prints a time.Duration (1m30s), as the map does. */
export function goDuration(timeout: string): string {
  const m = /^([1-9][0-9]*)(ms|s|m|h)$/.exec(timeout)
  if (!m) return timeout
  const n = Number(m[1])
  if (m[2] === 'ms') {
    if (n < 1000) return `${n}ms`
    if (n % 1000 === 0) return goDuration(`${n / 1000}s`)
    const s = n / 1000
    return s < 60 ? `${s}s` : timeout
  }
  const secs = m[2] === 's' ? n : m[2] === 'm' ? n * 60 : n * 3600
  if (secs < 60) return `${secs}s`
  const h = Math.floor(secs / 3600)
  const min = Math.floor((secs % 3600) / 60)
  const s = secs % 60
  return h > 0 ? `${h}h${min}m${s}s` : `${min}m${s}s`
}

const ENGINE: Readonly<Record<string, string>> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  sqlite: 'SQLite',
  redis: 'Redis',
  mongodb: 'MongoDB',
}

/**
 * connects says whether the map may say how the AI reaches an entry: not where it must not connect. It is
 * internal/envmap's Connects; the server already leaves those details out of GET /me/envmap (envmap.Redact),
 * so this only keeps the preview right for older data.
 */
function connects(a: Access): boolean {
  return a.state !== 'forbidden' && a.state !== 'not_granted'
}

/** Writer writes the map's Markdown in one language. */
class Writer {
  private readonly msgs: Messages
  private readonly fallback: Messages

  constructor(lang: string) {
    this.fallback = catalogues.get(FALLBACK) ?? {}
    this.msgs = catalogues.get(mapLanguage(lang)) ?? this.fallback
  }

  t(key: string, params: Readonly<Record<string, string>> = {}): string {
    const all: Record<string, string> = { product: BRAND.name, cli: BRAND.cli, ...params }
    const text = this.msgs[key] ?? this.fallback[key] ?? key
    return text.replace(/\{\{([A-Za-z0-9_]+)\}\}/g, (match, name: string) => all[name] ?? match)
  }

  /** text is free text on one line, with every secret reference turned into the secret's name. */
  text(s: string | undefined): string {
    const one = (s ?? '').split(/\s+/).filter(Boolean).join(' ')
    return one
      .replace(secretRef, (_m, name: string) => this.t('envmap.secret_ref', { name }))
      .replaceAll('${secret:', 'secret:')
  }

  tier(t: Tier): string {
    return TIERS.includes(t) ? this.t(`envmap.tier.${t}`) : this.t('envmap.tier.unknown')
  }

  label(label: string, value: string): string {
    if (value === '') return this.t('envmap.label_only', { label })
    return this.t('envmap.label', { label, value })
  }

  field(key: string, value: string): string {
    return this.label(this.t(key), value)
  }

  link(name: string | undefined, address: string | undefined): string {
    const a = withoutUserInfo(this.text(address))
    const n = this.text(name)
    return n === '' ? a : this.label(n, a)
  }

  names(names: readonly string[]): string {
    return [...new Set(names)].sort().map(code).join(this.t('envmap.name_separator'))
  }

  access(kind: '' | 'server' | 'database', a: Access): string {
    switch (a.state) {
      case 'allowed':
      case 'needs_secret':
        break
      case 'no_channel':
        return this.t('envmap.access.no_channel')
      case 'not_granted':
        return this.t('envmap.access.not_granted')
      default:
        return this.t('envmap.access.forbidden')
    }
    const need = a.state === 'needs_secret' ? '_needs_secret' : ''
    let key = `envmap.access.database.read${need}`
    if (kind === 'server') key = `envmap.access.server.${a.level === 'exec' ? 'exec' : 'read'}${need}`
    else if (a.level === 'write') key = `envmap.access.database.write${need}`
    return this.t(key, { secrets: this.names(a.missing_secrets ?? []) })
  }

  envAccess(g: Group): string {
    if (g.access.state !== 'allowed' && g.access.state !== 'needs_secret') return this.access('', g.access)
    const phrases: string[] = []
    const add = (kind: 'server' | 'database', x: Server | Database) => {
      if (x.my_access.state !== g.access.state) return
      const s = this.access(kind, x.my_access)
      if (!phrases.includes(s)) phrases.push(s)
    }
    for (const d of g.databases) add('database', d)
    for (const s of g.servers) add('server', s)
    if (phrases.length === 0) return this.access('database', g.access)
    return phrases.join(this.t('envmap.list_separator'))
  }

  title(code: string, name: string | undefined): string {
    const n = this.text(name)
    return n !== '' && n !== code ? `${code} ${n}` : code
  }

  skill(groups: readonly Group[]): string {
    const out: string[] = []
    out.push(
      `---\nname: ${JSON.stringify(MAP_SKILL)}\ndescription: ${JSON.stringify(this.t('envmap.description'))}\n---\n\n`,
    )
    out.push(`# ${this.t('envmap.title')}\n\n`)
    out.push(
      `| ${this.t('envmap.table.env')} | ${this.t('envmap.table.tier')} | ${this.t('envmap.table.summary')} | ${this.t('envmap.table.access')} |\n`,
    )
    out.push('| --- | --- | --- | --- |\n')
    for (const g of groups) {
      let title = `[${g.code}](references/${g.code}.md)`
      let summary = ''
      if (g.self) {
        const name = this.text(g.self.name)
        if (name !== '' && name !== g.code) title += ` ${cell(name)}`
        summary = cell(this.text(g.self.summary))
      }
      out.push(`| ${title} | ${this.tier(g.tier)} | ${summary || '—'} | ${this.envAccess(g)} |\n`)
    }
    out.push(`\n${this.t('envmap.rules.heading')}\n\n`)
    for (const k of ['tools', 'refused', 'secrets', 'production'])
      out.push(`- ${this.t(`envmap.rules.${k}`)}\n`)
    out.push(`\n${this.t('envmap.references')}\n`)
    return out.join('')
  }

  page(g: Group, groups: readonly Group[]): string {
    const out: string[] = []
    out.push(`# ${this.title(g.code, g.self?.name)}\n\n`)
    const summary = this.text(g.self?.summary)
    if (summary) out.push(`${summary}\n\n`)
    out.push(`- ${this.field('envmap.field.tier', this.tier(g.tier))}\n`)
    out.push(`- ${this.field('envmap.field.access', this.envAccess(g))}\n\n`)
    if (g.access.state === 'forbidden') out.push(`> ${this.t('envmap.page.forbidden')}\n\n`)
    if (g.access.state === 'not_granted') out.push(`> ${this.t('envmap.page.not_granted')}\n\n`)
    if (!g.self) out.push(`${this.t('envmap.page.not_in_map')}\n\n`)
    const self = g.self
    if (self && self.urls.length > 0) {
      out.push(`## ${this.t('envmap.section.urls')}\n\n`)
      for (const u of self.urls) out.push(`- ${this.link(u.name, u.url)}\n`)
      out.push('\n')
    }
    if (self && self.accounts.length > 0 && connects(g.access)) {
      out.push(`## ${this.t('envmap.section.accounts')}\n\n`)
      for (const a of self.accounts) out.push(`- ${this.label(this.text(a.name), code(this.text(a.user)))}\n`)
      out.push(`\n${this.t('envmap.accounts.note')}\n\n`)
    }
    if (g.servers.length > 0) {
      out.push(`## ${this.t('envmap.section.servers')}\n\n`)
      for (const s of g.servers) out.push(this.server(s))
    }
    if (g.databases.length > 0) {
      out.push(`## ${this.t('envmap.section.databases')}\n\n`)
      for (const d of g.databases) out.push(this.database(d))
    }
    if (self && self.rules.length > 0) {
      out.push(`## ${this.t('envmap.section.rules')}\n\n`)
      for (const r of self.rules) out.push(`- ${this.text(r)}\n`)
      out.push('\n')
    }
    if (self && self.depends.length > 0) {
      out.push(`## ${this.t('envmap.section.depends')}\n\n`)
      for (const d of self.depends) {
        let item: string
        if (d.env) {
          item = groups.some((x) => x.code === d.env) ? `[${d.env}](${d.env}.md)` : code(d.env)
        } else {
          item = this.link(d.name, d.url)
        }
        const note = this.text(d.note)
        if (note) item += ` — ${note}`
        out.push(`- ${item}\n`)
      }
      out.push('\n')
    }
    return `${out.join('').replace(/\n+$/, '')}\n`
  }

  heading(x: Server | Database): string {
    const summary = this.text(x.summary)
    return `### ${this.title(x.code, x.name)}\n\n${summary ? `${summary}\n\n` : ''}`
  }

  lines(): { out: string[]; line: (key: string, value: string) => void } {
    const out: string[] = []
    return { out, line: (key, value) => void (value && out.push(`- ${this.field(key, value)}\n`)) }
  }

  login(method: string | undefined): string {
    switch (method) {
      case 'ssh-key':
        return this.t('envmap.login.ssh_key')
      case 'ssh-cert':
        return this.t('envmap.login.ssh_cert')
      case 'password':
        return this.t('envmap.login.password')
      case 'none':
        return this.t('envmap.login.none')
    }
    return this.text(method)
  }

  server(s: Server): string {
    const { out, line } = this.lines()
    const open = connects(s.my_access)
    line('envmap.field.host', code(this.text(s.host)))
    line('envmap.field.os', this.text(s.os))
    line('envmap.field.role', this.text(s.role))
    if (open) {
      line('envmap.field.via', code(s.via ?? ''))
      line('envmap.field.login', this.login(s.login?.method))
      line('envmap.field.login_user', code(this.text(s.login?.user)))
    }
    line('envmap.field.access', this.access('server', s.my_access))
    if (s.paths.length > 0) {
      out.push(`- ${this.field('envmap.field.paths', '')}\n`)
      for (const p of s.paths) {
        const note = this.text(p.note)
        out.push(`  - ${code(this.text(p.path))}${note ? ` — ${note}` : ''}\n`)
      }
    }
    return `${this.heading(s)}${out.join('')}\n`
  }

  account(a: { user: string; ai: boolean }): string {
    const user = code(this.text(a.user))
    return a.ai ? user : this.t('envmap.account.no_ai', { user })
  }

  database(d: Database): string {
    const { out, line } = this.lines()
    const open = connects(d.my_access)
    const version = this.text(d.version)
    line('envmap.field.engine', (ENGINE[d.engine] ?? d.engine) + (version ? ` ${version}` : ''))
    line('envmap.field.host', code(this.text(d.host)))
    if (open && d.port) line('envmap.field.port', String(d.port))
    line('envmap.field.database', code(this.text(d.database)))
    if (open) {
      line('envmap.field.via', code(d.via ?? ''))
      if (d.accounts?.read) line('envmap.field.read_account', this.account(d.accounts.read))
      if (d.accounts?.write) line('envmap.field.write_account', this.account(d.accounts.write))
      line(
        'envmap.field.channels',
        [...new Set(d.channels.map((c) => c.code))].sort().map(code).join(this.t('envmap.name_separator')),
      )
      if (d.access?.max_rows) line('envmap.field.max_rows', String(d.access.max_rows))
      if (d.access?.timeout) line('envmap.field.timeout', goDuration(d.access.timeout))
    }
    line('envmap.field.access', this.access('database', d.my_access))
    if (d.notes.length > 0) {
      out.push(`- ${this.field('envmap.field.notes', '')}\n`)
      for (const n of d.notes) out.push(`  - ${this.text(n)}\n`)
    }
    return `${this.heading(d)}${out.join('')}\n`
  }
}

/** The map's skill directory: SKILL.md and one page per environment, by path. */
export interface MapFiles {
  skill: string
  /** references/<environment>.md, by environment code, in the order of the table. */
  pages: { env: string; text: string }[]
}

/** renderMap writes the person's map as the command line would, in the given language. */
export function renderMap(map: EnvMap, lang: string): MapFiles {
  const w = new Writer(lang)
  const groups = group(map)
  return {
    skill: w.skill(groups),
    pages: groups.map((g) => ({ env: g.code, text: w.page(g, groups) })),
  }
}

/** renderPage is references/<env>.md of the map, or undefined when the environment is not in it. */
export function renderPage(map: EnvMap, env: string, lang: string): string | undefined {
  return renderMap(map, lang).pages.find((p) => p.env === env)?.text
}

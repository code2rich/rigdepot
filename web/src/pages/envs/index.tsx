// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// A-06 环境 (the prototype's V.envs): the environments, servers and databases the person can see, from
// their environment map (GET /api/v1/me/envmap). The tier strip on top counts each tier and filters by it;
// below are three tabs: the environments in one lane per tier, then the servers and the databases as tables.
// This is the first stage (v0.2, docs/architecture/14-environments.md): what the AI can do follows from the
// tier, the level and the channel only. The details drawer behind /envs/<kind>/<code>, registering, and the
// delivery preview come next (ENV1-23); requests, grants and the operations log with the access module.

import type { ComponentChildren } from 'preact'
import { useState } from 'preact/hooks'
import { api, unwrap } from '../../api/client'
import { t, type MessageKey } from '../../i18n'
import { href } from '../../router/paths'
import { Seg } from '../../ui/controls'
import { Empty } from '../../ui/empty'
import { Icon, type IconName } from '../../ui/icons'
import { LoadError, Loading, useLoad } from '../../ui/load'
import { PageHeader } from '../../ui/page-header'
import { scopeName } from '../../ui/resource'
import { SelfTip } from '../../ui/say'
import {
  TIERS,
  canDo,
  children,
  inTier,
  isEmpty,
  level,
  tierCounts,
  toggleTier,
  type Access,
  type Can,
  type Database,
  type Env,
  type EnvMap,
  type Level,
  type Server,
  type Tab,
  type Tier,
  type TierFilter,
} from './tiers'
import './envs.css'

/** Each tier: its name, its badge style, and the two lines of the strip (the AI's default, who gets it). */
const TIER: Record<Tier, [MessageKey, string, MessageKey, MessageKey]> = {
  dev: ['envs.tier.dev', '', 'envs.tier.dev.level', 'envs.tier.dev.who'],
  test: ['envs.tier.test', 'info', 'envs.tier.test.level', 'envs.tier.test.who'],
  staging: ['envs.tier.staging', 'warn', 'envs.tier.staging.level', 'envs.tier.staging.who'],
  prod: ['envs.tier.prod', 'bad', 'envs.tier.prod.level', 'envs.tier.prod.who'],
}

const LEVEL: Record<Level, [MessageKey, string]> = {
  none: ['envs.level.none', ''],
  read: ['envs.level.read', 'ok'],
  write: ['envs.level.write', 'warn'],
  exec: ['envs.level.exec', 'warn'],
}

const ACCESS: Record<Access['state'], [MessageKey, string]> = {
  allowed: ['envs.access.allowed', 'ok'],
  needs_secret: ['envs.access.needs_secret', 'warn'],
  no_channel: ['envs.access.no_channel', ''],
  not_granted: ['envs.access.not_granted', ''],
  forbidden: ['envs.access.forbidden', 'bad'],
}

function TierBadge(props: { tier: Tier }) {
  const [name, cls] = TIER[props.tier]
  return (
    <span class={`badge ${cls}`.trim()} data-tier={props.tier}>
      {t(name)}
    </span>
  )
}

/** LevelBadge is the AI's level, and says so when it is the tier's default because none is written. */
function LevelBadge(props: { x: Server | Database }) {
  const { level: l, byDefault } = level(props.x)
  const [name, cls] = LEVEL[l]
  return (
    <>
      <span class={`badge ${cls}`.trim()}>{t(name)}</span>
      {byDefault && <div class="sub">{t('envs.level.default')}</div>}
    </>
  )
}

function AccessBadge(props: { a: Access }) {
  const [name, cls] = ACCESS[props.a.state]
  return (
    <span class={`badge ${cls}`.trim()}>
      {props.a.state === 'forbidden' && <Icon name="ban" />}
      {t(name)}
    </span>
  )
}

/** My access: the badge, and the secrets to set when that is what is missing. */
function AccessCell(props: { a: Access }) {
  const missing = props.a.state === 'needs_secret' ? (props.a.missing_secrets ?? []) : []
  return (
    <>
      <AccessBadge a={props.a} />
      {missing.length > 0 && (
        <div class="sub">
          <span class="mono">{missing.join(' · ')}</span> ·{' '}
          <a class="link" href={href('/keys')}>
            {t('envs.access.set_secret')}
          </a>
        </div>
      )}
    </>
  )
}

/** Counted is an icon with a number; the sentence for screen readers says what is counted. */
function Counted(props: { icon: IconName; n: number; label: string }) {
  return (
    <span class="tier-n-i">
      <Icon name={props.icon} />
      <span aria-hidden="true">{props.n}</span>
      <span class="sr">{props.label}</span>
    </span>
  )
}

function TierStrip(props: { map: EnvMap; filter: TierFilter; onPick: (t: Tier) => void }) {
  const counts = tierCounts(props.map)
  return (
    <div class="tier-strip mb" role="group" aria-label={t('envs.tier.filter')}>
      {TIERS.map((tier) => {
        const n = counts[tier]
        const on = props.filter === tier
        return (
          <button
            key={tier}
            type="button"
            class={on ? 'tier-c on' : 'tier-c'}
            data-tier={tier}
            aria-pressed={on}
            onClick={() => props.onPick(tier)}
          >
            <span class="tier-c-top">
              <TierBadge tier={tier} />
              <span class="tier-n">
                <Counted icon="globe" n={n.envs} label={t('envs.count.envs', { count: n.envs })} />
                <Counted icon="server" n={n.servers} label={t('envs.count.servers', { count: n.servers })} />
                <Counted
                  icon="db"
                  n={n.databases}
                  label={t('envs.count.databases', { count: n.databases })}
                />
              </span>
            </span>
            <b>{t(TIER[tier][2])}</b>
            <span class="faint t12">{t(TIER[tier][3])}</span>
          </button>
        )
      })}
    </div>
  )
}

const CAN: Record<Can['kind'], Partial<Record<Level, MessageKey>>> = {
  database: { read: 'envs.can.query.read', write: 'envs.can.query.write' },
  server: { read: 'envs.can.server.read', exec: 'envs.can.server.exec' },
}

/** CanDoLine is the right end of a card's foot: what the AI can do in this environment. */
function CanDoLine(props: { map: EnvMap; env: Env }) {
  const c = canDo(props.map, props.env)
  if (c.state === 'forbidden') return <AccessBadge a={{ state: 'forbidden' }} />
  if (c.state === 'not_granted') return <span class="dim">{t('envs.can.not_granted')}</span>
  if (c.state === 'described') return <span class="dim">{t('envs.can.described')}</span>
  return (
    <span class="ec-can">
      {c.items.map((it) => {
        const key = CAN[it.kind][it.level]
        return (
          <span key={it.code} class="dim">
            {it.needsSecret
              ? t('envs.can.needs_secret', { code: it.code })
              : key
                ? t(key, { code: it.code })
                : it.code}
          </span>
        )
      })}
    </span>
  )
}

function originName(origin: Env['origin']): string {
  if (origin === 'web') return t('catalog.origin.web')
  if (origin === 'upload') return t('catalog.origin.upload')
  return t('catalog.origin.repo')
}

function EnvCard(props: { map: EnvMap; env: Env }) {
  const { env } = props
  const { servers, databases } = children(props.map, env.code)
  return (
    <article class="ec" data-tier={env.tier}>
      <div class="ec-n">
        {env.name}
        <span class="mono">{env.code}</span>
      </div>
      {env.summary && <div class="ec-d">{env.summary}</div>}
      <div class="ec-m">
        <span>
          <Icon name="server" />
          {t('envs.count.servers', { count: servers.length })}
        </span>
        <span>
          <Icon name="db" />
          {t('envs.count.databases', { count: databases.length })}
        </span>
        <span>
          <Icon name="globe" />
          {t('envs.count.urls', { count: env.urls.length })}
        </span>
      </div>
      <div class="ec-f">
        <span>
          {scopeName(env.scope)} · {originName(env.origin)}
        </span>
        <CanDoLine map={props.map} env={env} />
      </div>
    </article>
  )
}

function Lanes(props: { map: EnvMap; filter: TierFilter }) {
  return (
    <div class="env-lanes">
      {TIERS.filter((tier) => props.filter === 'all' || props.filter === tier).map((tier) => {
        const envs = props.map.envs.filter((e) => e.tier === tier)
        return (
          <section key={tier} class="lane" data-tier={tier} aria-label={t(TIER[tier][0])}>
            <div class="lane-h">
              <TierBadge tier={tier} />
              <span class="faint t12">{t('envs.count.envs', { count: envs.length })}</span>
            </div>
            {envs.length > 0 ? (
              envs.map((e) => <EnvCard key={e.code} map={props.map} env={e} />)
            ) : (
              <p class="faint t12 lane-none">{t('envs.lane.none')}</p>
            )}
          </section>
        )
      })}
    </div>
  )
}

/** EnvCell is the environment column of the two tables: its name and its tier. */
function EnvCell(props: { map: EnvMap; x: Server | Database }) {
  const e = props.map.envs.find((v) => v.code === props.x.env)
  return (
    <td class="ev-nw">
      {e?.name ?? <span class="mono">{props.x.env}</span>} <TierBadge tier={props.x.tier} />
    </td>
  )
}

/** TableCard is a table in a card, with the note under it; an empty list says so. */
function TableCard(props: {
  head: MessageKey[]
  rows: ComponentChildren[]
  none: MessageKey
  note: MessageKey
  filtered: boolean
}) {
  return (
    <section class="card">
      {props.rows.length === 0 ? (
        <Empty
          title={t(props.none)}
          why={props.filtered ? t('envs.none.why.tier') : t('envs.none.why.all')}
        />
      ) : (
        <div class="tbl-wrap" tabIndex={0}>
          <table>
            <thead>
              <tr>
                {props.head.map((h) => (
                  <th key={h}>{t(h)}</th>
                ))}
              </tr>
            </thead>
            <tbody>{props.rows}</tbody>
          </table>
        </div>
      )}
      <p class="card-f">{t(props.note)}</p>
    </section>
  )
}

const LOGIN: Record<string, MessageKey> = {
  'ssh-key': 'envs.login.ssh-key',
  'ssh-cert': 'envs.login.ssh-cert',
  password: 'envs.login.password',
  none: 'envs.login.none',
}

function Servers(props: { map: EnvMap; filter: TierFilter }) {
  const rows = props.map.servers
    .filter((s) => inTier(props.filter, s))
    .map((s) => (
      <tr key={s.code}>
        <td>
          <div class="nm">{s.name}</div>
          <div class="sub mono">{s.code}</div>
        </td>
        <EnvCell map={props.map} x={s} />
        <td class="code ev-any">
          {s.host}
          {s.role && <div class="sub">{s.role}</div>}
          {s.via && <div class="sub">{t('envs.via', { code: s.via })}</div>}
        </td>
        <td class="t12">
          {s.login ? (
            <>
              {t(LOGIN[s.login.method] ?? 'envs.login.none')}
              {s.login.user && <div class="sub mono">{s.login.user}</div>}
            </>
          ) : (
            <span class="faint">—</span>
          )}
        </td>
        <td>
          <LevelBadge x={s} />
        </td>
        <td>
          <AccessCell a={s.my_access} />
        </td>
      </tr>
    ))
  return (
    <TableCard
      head={[
        'envs.col.server',
        'envs.col.env',
        'envs.col.host',
        'envs.col.login',
        'envs.col.level',
        'envs.col.access',
      ]}
      rows={rows}
      none="envs.none.servers"
      note="envs.servers.note"
      filtered={props.filter !== 'all'}
    />
  )
}

const ENGINE: Record<string, string> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  sqlite: 'SQLite',
  redis: 'Redis',
  mongodb: 'MongoDB',
}

function Databases(props: { map: EnvMap; filter: TierFilter }) {
  const rows = props.map.databases
    .filter((d) => inTier(props.filter, d))
    .map((d) => {
      const engine = ENGINE[d.engine] ?? t('envs.engine.other')
      const l = level(d).level
      return (
        <tr key={d.code}>
          <td>
            <div class="nm">{d.name}</div>
            <div class="sub mono">{d.code}</div>
          </td>
          <EnvCell map={props.map} x={d} />
          <td class="dim ev-nw">{d.version ? `${engine} ${d.version}` : engine}</td>
          <td class="code ev-any">
            {d.host ? d.port ? `${d.host}:${d.port}` : d.host : <span class="faint">—</span>}
            {d.database && <div class="sub">{d.database}</div>}
            {d.via && <div class="sub">{t('envs.via', { code: d.via })}</div>}
          </td>
          <td class="ev-nw">
            <LevelBadge x={d} />
            {l !== 'none' && (d.access?.max_rows || d.access?.timeout) && (
              <div class="sub">
                {d.access.max_rows && d.access.timeout
                  ? t('envs.db.limits', { count: d.access.max_rows, timeout: d.access.timeout })
                  : d.access.max_rows
                    ? t('envs.db.rows', { count: d.access.max_rows })
                    : t('envs.db.timeout', { timeout: d.access.timeout ?? '' })}
              </div>
            )}
          </td>
          <td class="code">
            {d.channels.length > 0 ? (
              d.channels.map((c) => <div key={c.code}>mcp/{c.code}</div>)
            ) : (
              <span class="faint">—</span>
            )}
          </td>
          <td>
            <AccessCell a={d.my_access} />
          </td>
        </tr>
      )
    })
  return (
    <TableCard
      head={[
        'envs.col.database',
        'envs.col.env',
        'envs.col.engine',
        'envs.col.address',
        'envs.col.level',
        'envs.col.channel',
        'envs.col.access',
      ]}
      rows={rows}
      none="envs.none.databases"
      note="envs.databases.note"
      filtered={props.filter !== 'all'}
    />
  )
}

export default function Envs() {
  const data = useLoad(async () => unwrap(await api.GET('/api/v1/me/envmap')))
  const [tab, setTab] = useState<Tab>('env')
  const [filter, setFilter] = useState<TierFilter>('all')

  const header = <PageHeader page="envs" title={t('nav.envs')} lead={t('envs.lead')} />

  const map = data.data
  if (!map) {
    return (
      <>
        {header}
        <div class="card">
          {data.state === 'loading' ? <Loading /> : <LoadError error={data.error} retry={data.reload} />}
        </div>
      </>
    )
  }

  if (isEmpty(map)) {
    return (
      <>
        {header}
        <div class="card">
          <Empty title={t('envs.empty.title')} why={t('envs.empty.why')} />
        </div>
      </>
    )
  }

  const n = (xs: readonly { tier: Tier }[]) => xs.filter((x) => inTier(filter, x)).length
  const tabs: [Tab, ComponentChildren][] = [
    [
      'env',
      <>
        {t('envs.tab.envs')} <span class="faint">{n(map.envs)}</span>
      </>,
    ],
    [
      'server',
      <>
        {t('envs.tab.servers')} <span class="faint">{n(map.servers)}</span>
      </>,
    ],
    [
      'database',
      <>
        {t('envs.tab.databases')} <span class="faint">{n(map.databases)}</span>
      </>,
    ],
  ]

  return (
    <>
      {header}
      <div class="mb">
        <SelfTip>
          {t('envs.tip')}{' '}
          <a class="link" href={href('/keys')}>
            {t('envs.tip.keys')}
          </a>
        </SelfTip>
      </div>
      <TierStrip map={map} filter={filter} onPick={(tier) => setFilter(toggleTier(filter, tier))} />
      <div class="mb">
        <Seg value={tab} items={tabs} onChange={setTab} lined label={t('envs.tabs')} />
      </div>
      {tab === 'env' ? (
        <Lanes map={map} filter={filter} />
      ) : tab === 'server' ? (
        <Servers map={map} filter={filter} />
      ) : (
        <Databases map={map} filter={filter} />
      )}
    </>
  )
}

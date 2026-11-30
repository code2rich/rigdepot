// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// The details of an environment, a server or a database (the prototype's envDrawer), behind
// /envs/<kind>/<code>. Three tabs: the overview (what it is, where, and what the AI can do with it), what the
// AI sees (the environment's page of the map skill and the tools of the single entry), and the repository
// file (envs/, servers/ or databases/<code>.yaml, and a database's channel). This is the first stage: there
// are no grants, so nothing here requests access, shows a password or lists operations; those come with the
// access module.

import type { ComponentChildren } from 'preact'
import { useState } from 'preact/hooks'
import { api, unwrap, type Schemas } from '../../api/client'
import { BRAND } from '../../brand.gen'
import { locale, t, type MessageKey } from '../../i18n'
import { href } from '../../router/paths'
import { Seg } from '../../ui/controls'
import { Empty } from '../../ui/empty'
import { Icon } from '../../ui/icons'
import { LoadError, Loading, useLoad } from '../../ui/load'
import { Drawer } from '../../ui/overlay'
import { KindIcon, kindName, scopeName } from '../../ui/resource'
import { CodeBox } from '../../ui/say'
import { MAP_SKILL, goDuration, renderPage } from './aimap'
import { AccessBadge, ENGINE, LEVEL, LOGIN, LevelBadge, TIER, TierBadge } from './parts'
import { DIRS } from './register'
import { children, type Access, type Database, type Env, type EnvMap, type Server } from './tiers'
import { channelTools, claudeName, given, type GivenTool } from './tools'
import { toYaml } from './yaml'

export type EntryKind = 'env' | 'server' | 'database'

/** isEntryKind says whether a path segment names one of the three kinds the drawer shows. */
export function isEntryKind(kind: string | undefined): kind is EntryKind {
  return kind === 'env' || kind === 'server' || kind === 'database'
}

type Entry = { kind: 'env'; x: Env } | { kind: 'server'; x: Server } | { kind: 'database'; x: Database }

function find(map: EnvMap, kind: EntryKind, code: string): Entry | undefined {
  if (kind === 'env') {
    const x = map.envs.find((e) => e.code === code)
    return x && { kind, x }
  }
  if (kind === 'server') {
    const x = map.servers.find((e) => e.code === code)
    return x && { kind, x }
  }
  const x = map.databases.find((e) => e.code === code)
  return x && { kind, x }
}

type DTab = 'over' | 'ai' | 'file'

const DTAB: Record<DTab, MessageKey> = {
  over: 'envs.d.tab.over',
  ai: 'envs.d.tab.ai',
  file: 'envs.d.tab.file',
}

export function EnvDrawer(props: { map: EnvMap; kind: EntryKind; code: string; onClose: () => void }) {
  const [tab, setTab] = useState<DTab>('over')
  const e = find(props.map, props.kind, props.code)
  const label = e?.x.name ?? props.code
  return (
    <Drawer
      label={label}
      onClose={props.onClose}
      head={
        <div class="row ev-head">
          <KindIcon kind={props.kind} />
          <div style={{ minWidth: 0 }}>
            <h2>{label}</h2>
            <p class="mono">
              {e
                ? t('envs.d.sub', {
                    kind: kindName(props.kind),
                    code: props.code,
                    tier: t(TIER[e.x.tier][0]),
                  })
                : `${kindName(props.kind)} · ${props.code}`}
            </p>
          </div>
        </div>
      }
      tabs={
        e && (
          <Seg
            value={tab}
            onChange={setTab}
            lined
            label={t('envs.d.tabs')}
            items={(Object.keys(DTAB) as DTab[]).map((d) => [d, t(DTAB[d])])}
          />
        )
      }
    >
      {!e ? (
        <Empty title={t('envs.d.missing.title')} why={t('envs.d.missing.why')} />
      ) : tab === 'over' ? (
        <Overview map={props.map} e={e} />
      ) : tab === 'ai' ? (
        <AiSees map={props.map} e={e} />
      ) : (
        <RepoFile e={e} />
      )}
    </Drawer>
  )
}

/** Section is a titled part of a tab, with an optional note after the title. */
function Section(props: { title: string; note?: string; children: ComponentChildren }) {
  return (
    <div>
      <div class="sect-t">
        {props.title} {props.note && <span class="n">{props.note}</span>}
      </div>
      {props.children}
    </div>
  )
}

/** EntryLink names another entry of the map and opens its details; one not in the map is only named. */
function EntryLink(props: { map: EnvMap; kind: EntryKind; code: string }) {
  const e = find(props.map, props.kind, props.code)
  if (!e) return <span class="mono">{props.code}</span>
  return (
    <>
      <a class="link" href={href(`/envs/${props.kind}/${encodeURIComponent(props.code)}`)}>
        {e.x.name}
      </a>{' '}
      <span class="mono faint t12">{props.code}</span>
    </>
  )
}

function sourceOf(kind: EntryKind, x: Env | Server | Database): ComponentChildren {
  if (x.origin === 'web') return t('envs.d.source.web')
  if (x.origin === 'upload') return t('catalog.origin.upload')
  return <span class="mono">{`${DIRS[kind]}/${x.code}.yaml`}</span>
}

const ACCESS_TEXT: Record<Access['state'], [MessageKey, string]> = {
  allowed: ['envs.d.access.allowed', 'ok'],
  needs_secret: ['envs.d.access.needs_secret', ''],
  no_channel: ['envs.d.access.no_channel', 'plain'],
  not_granted: ['envs.d.access.not_granted', 'plain'],
  forbidden: ['envs.d.access.forbidden', 'bad'],
}

/** MyAccess says what the AI can do with the entry for the person, and what to do about it. */
function MyAccess(props: { a: Access }) {
  const [key, cls] = ACCESS_TEXT[props.a.state]
  const missing = props.a.missing_secrets ?? []
  return (
    <Section title={t('envs.d.access')}>
      <div class={`callout ${cls}`.trim()}>
        <AccessBadge a={props.a} />
        <span class="t13 grow">
          {t(key, {
            level: props.a.level ? t(LEVEL[props.a.level][0]) : '',
            secrets: missing.join(' · '),
          })}{' '}
          {props.a.state === 'needs_secret' && (
            <a class="link" href={href('/keys')}>
              {t('envs.access.set_secret')}
            </a>
          )}
        </span>
      </div>
    </Section>
  )
}

function Overview(props: { map: EnvMap; e: Entry }) {
  const { e, map } = props
  if (e.kind === 'env') return <EnvOverview map={map} x={e.x} />
  const env = map.envs.find((v) => v.code === e.x.env)
  const head = (
    <dl class="kv lined">
      <dt>{t('envs.d.env')}</dt>
      <dd>
        {env ? <EntryLink map={map} kind="env" code={env.code} /> : <span class="mono">{e.x.env}</span>}{' '}
        <TierBadge tier={e.x.tier} />
      </dd>
      {e.kind === 'database' ? (
        <>
          <dt>{t('envs.d.engine')}</dt>
          <dd>
            {ENGINE[e.x.engine] ?? t('envs.engine.other')}
            {e.x.version && ` ${e.x.version}`}
          </dd>
        </>
      ) : (
        e.x.role && (
          <>
            <dt>{t('envs.d.role')}</dt>
            <dd>{e.x.role}</dd>
          </>
        )
      )}
      <dt>{t('envs.d.address')}</dt>
      <dd>
        {e.x.host ? (
          <span class="mono ev-any">
            {e.kind === 'database' && e.x.port ? `${e.x.host}:${e.x.port}` : e.x.host}
          </span>
        ) : (
          <span class="faint">—</span>
        )}
        {e.kind === 'database' && e.x.database && (
          <>
            {' '}
            <span class="faint">·</span> <span class="mono">{e.x.database}</span>
          </>
        )}
      </dd>
      {e.kind === 'server' && e.x.os && (
        <>
          <dt>{t('envs.d.os')}</dt>
          <dd>{e.x.os}</dd>
        </>
      )}
      {e.x.via && (
        <>
          <dt>{t('envs.d.via')}</dt>
          <dd>
            <EntryLink map={map} kind="server" code={e.x.via} />
          </dd>
        </>
      )}
      <dt>{t('envs.d.scope')}</dt>
      <dd>{scopeName(e.x.scope)}</dd>
      <dt>{t('envs.d.source')}</dt>
      <dd>{sourceOf(e.kind, e.x)}</dd>
    </dl>
  )
  if (e.kind === 'server') {
    const s = e.x
    return (
      <>
        {s.summary && <p class="dim t13">{s.summary}</p>}
        {head}
        {s.login && (
          <Section title={t('envs.d.login')}>
            <p class="t13">
              {t(LOGIN[s.login.method] ?? 'envs.login.none')}
              {s.login.user && (
                <>
                  {' '}
                  · <span class="mono">{s.login.user}</span>
                </>
              )}
            </p>
            <p class="hint">{t('envs.d.login.note')}</p>
          </Section>
        )}
        <Section title={t('envs.d.level')} note={t('envs.d.level.note')}>
          <dl class="kv lined">
            <dt>{t('envs.d.level.short')}</dt>
            <dd>
              <LevelBadge x={s} />
            </dd>
            {s.access?.allow && s.access.allow.length > 0 && (
              <>
                <dt>{t('envs.d.allow')}</dt>
                <dd>
                  <div class="row" style={{ gap: '4px' }}>
                    {s.access.allow.map((c) => (
                      <span key={c} class="badge mono">
                        {c}
                      </span>
                    ))}
                  </div>
                </dd>
              </>
            )}
          </dl>
        </Section>
        {s.paths.length > 0 && (
          <Section title={t('envs.d.paths')}>
            <div class="list">
              {s.paths.map((p) => (
                <div key={p.path} class="li ev-li">
                  <div class="grow">
                    <div class="mono t13">{p.path}</div>
                    {p.note && <div class="desc">{p.note}</div>}
                  </div>
                </div>
              ))}
            </div>
          </Section>
        )}
        <MyAccess a={s.my_access} />
      </>
    )
  }
  const d = e.x
  const accounts = [
    d.accounts?.read && { use: 'read' as const, ...d.accounts.read },
    d.accounts?.write && { use: 'write' as const, ...d.accounts.write },
  ].filter((a) => !!a)
  return (
    <>
      {d.summary && <p class="dim t13">{d.summary}</p>}
      {head}
      {accounts.length > 0 && (
        <Section title={t('envs.d.accounts.db')}>
          <div class="list">
            {accounts.map((a) => (
              <div key={a.use} class="li ev-li">
                <div class="grow">
                  <div class="t13">
                    {t(a.use === 'read' ? 'envs.d.account.read' : 'envs.d.account.write')}{' '}
                    <span class="mono dim">{a.user}</span>
                  </div>
                  <div class="desc">{t(a.ai ? 'envs.d.account.ai' : 'envs.d.account.no_ai')}</div>
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
      <Section title={t('envs.d.level')} note={t('envs.d.level.note')}>
        <dl class="kv lined">
          <dt>{t('envs.d.level.short')}</dt>
          <dd>
            <LevelBadge x={d} />
            {(d.access?.max_rows || d.access?.timeout) && (
              <div class="sub">
                {[
                  d.access.max_rows ? t('envs.db.rows', { count: d.access.max_rows }) : '',
                  d.access.timeout ? t('envs.db.timeout', { timeout: goDuration(d.access.timeout) }) : '',
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </div>
            )}
          </dd>
          <dt>{t('envs.d.channel')}</dt>
          <dd>
            {d.channels.length === 0 ? (
              <span class="faint">{t('envs.d.channel.none')}</span>
            ) : (
              d.channels.map((c) => <ChannelTools key={c.code} channel={c.code} tier={d.tier} />)
            )}
          </dd>
        </dl>
      </Section>
      {d.notes.length > 0 && (
        <Section title={t('envs.d.notes')} note={t('envs.d.notes.note')}>
          <ul class="ev-bul">
            {d.notes.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        </Section>
      )}
      <MyAccess a={d.my_access} />
    </>
  )
}

function EnvOverview(props: { map: EnvMap; x: Env }) {
  const { map, x } = props
  const { servers, databases } = children(map, x.code)
  return (
    <>
      {x.summary && <p class="dim t13">{x.summary}</p>}
      <dl class="kv lined">
        <dt>{t('envs.d.tier')}</dt>
        <dd>
          <TierBadge tier={x.tier} /> <span class="faint t12">{t(TIER[x.tier][2])}</span>
        </dd>
        <dt>{t('envs.d.scope')}</dt>
        <dd>{scopeName(x.scope)}</dd>
        <dt>{t('envs.d.source')}</dt>
        <dd>{sourceOf('env', x)}</dd>
      </dl>
      {x.urls.length > 0 && (
        <Section title={t('envs.d.urls')}>
          <div class="list">
            {x.urls.map((u) => (
              <div key={u.url + u.name} class="li ev-li">
                <div class="grow">
                  <div class="t13">{u.name}</div>
                  <div class="desc mono">{u.url}</div>
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
      {x.accounts.length > 0 && (
        <Section title={t('envs.d.accounts')} note={t('envs.d.accounts.note')}>
          <div class="list">
            {x.accounts.map((a) => (
              <div key={a.user} class="li ev-li">
                <div class="grow t13">
                  <span class="mono">{a.user}</span> <span class="dim">{a.name}</span>
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
      {x.rules.length > 0 && (
        <Section title={t('envs.d.rules')} note={t('envs.d.rules.note')}>
          <ul class="ev-bul">
            {x.rules.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
        </Section>
      )}
      {x.depends.length > 0 && (
        <Section title={t('envs.d.depends')}>
          <div class="list">
            {x.depends.map((d, i) => (
              <div key={i} class="li ev-li">
                <div class="grow t13">
                  {d.env ? <EntryLink map={map} kind="env" code={d.env} /> : d.name}
                  {d.url && <div class="desc mono">{d.url}</div>}
                  {d.note && <div class="desc">{d.note}</div>}
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
      <Section title={t('envs.tab.servers')} note={String(servers.length)}>
        <Children map={map} kind="server" items={servers} />
      </Section>
      <Section title={t('envs.tab.databases')} note={String(databases.length)}>
        <Children map={map} kind="database" items={databases} />
      </Section>
      <MyAccess a={x.my_access} />
    </>
  )
}

/** Children lists an environment's servers or databases, each opening its own details. */
function Children(props: { map: EnvMap; kind: 'server' | 'database'; items: (Server | Database)[] }) {
  if (props.items.length === 0) return <p class="faint t13">—</p>
  return (
    <div class="list">
      {props.items.map((x) => (
        <div key={x.code} class="li ev-li">
          <KindIcon kind={props.kind} />
          <div class="grow">
            <div class="name">
              <a class="link" href={href(`/envs/${props.kind}/${encodeURIComponent(x.code)}`)}>
                {x.name}
              </a>{' '}
              <span class="mono">{x.code}</span>
            </div>
            <div class="desc mono">{x.host ?? '—'}</div>
          </div>
          <LevelBadge x={x} />
        </div>
      ))}
    </div>
  )
}

/** useChannel loads an MCP server from the catalog: its definition holds the tools and how they are marked. */
function useChannel(code: string) {
  return useLoad(
    async () => unwrap(await api.GET('/api/v1/catalog/{code}', { params: { path: { code } } })),
    [code],
  )
}

const HIDDEN: Record<NonNullable<GivenTool['hidden']>, MessageKey> = {
  tier: 'envs.d.tool.hidden.tier',
  writes: 'envs.d.tool.hidden.writes',
  unmarked: 'envs.d.tool.hidden.unmarked',
}

/** hiddenText says why a tool is not given, with the tier's name. */
export function hiddenText(tool: GivenTool, tier: Env['tier']): string {
  return tool.hidden ? t(HIDDEN[tool.hidden], { tier: t(TIER[tier][0]) }) : t('envs.d.tool.given')
}

/** ChannelTools is a channel and its tools: which the single entry gives the AI and why not the others. */
function ChannelTools(props: { channel: string; tier: Env['tier'] }) {
  const res = useChannel(props.channel)
  const tools = res.data ? given(props.tier, channelTools(res.data.definition)) : []
  return (
    <div class="ev-ch">
      <span class="mono">mcp/{props.channel}</span>
      {res.state === 'loading' && <span class="faint t12"> …</span>}
      {res.state === 'failed' && (
        <p class="faint t12">{t('envs.d.channel.failed', { code: props.channel })}</p>
      )}
      {res.data && tools.length === 0 && <p class="faint t12">{t('envs.d.channel.unlisted')}</p>}
      {tools.length > 0 && (
        <div class="list">
          {tools.map((tool) => (
            <div key={tool.name} class="li ev-tool">
              <span class={tool.hidden ? 'sq off' : 'sq ok'} />
              <span class="grow mono t12">{tool.name}</span>
              <span class={tool.hidden ? 'faint t12' : 'dim t12'}>{hiddenText(tool, props.tier)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function AiSees(props: { map: EnvMap; e: Entry }) {
  const env = props.e.kind === 'env' ? props.e.x.code : props.e.x.env
  const page = renderPage(props.map, env, locale.value)
  const databases =
    props.e.kind === 'env'
      ? children(props.map, env).databases
      : props.e.kind === 'database'
        ? [props.e.x]
        : []
  return (
    <>
      <p class="dim t13">{t('envs.ai.lead', { skill: MAP_SKILL, env })}</p>
      {page && <CodeBox text={page} label={`references/${env}.md`} />}
      <p class="hint">{t('envs.ai.lang')}</p>
      <Section title={t('envs.ai.tools')} note={t('envs.ai.tools.note', { entry: BRAND.mcpEntry })}>
        {props.e.kind === 'server' ? (
          <p class="faint t13">{t('envs.ai.tools.server')}</p>
        ) : databases.some((d) => d.channels.length > 0) ? (
          <div class="list">
            {databases.flatMap((d) =>
              d.channels.map((c) => (
                <GivenNames key={`${d.code}/${c.code}`} channel={c.code} tier={d.tier} />
              )),
            )}
          </div>
        ) : (
          <p class="faint t13">{t('envs.ai.tools.none')}</p>
        )}
      </Section>
    </>
  )
}

/** GivenNames lists the full names of a channel's tools the AI is given, as Claude Code shows them. */
function GivenNames(props: { channel: string; tier: Env['tier'] }) {
  const res = useChannel(props.channel)
  if (res.state === 'loading') return <Loading />
  if (res.state === 'failed') {
    return <p class="faint t12">{t('envs.d.channel.failed', { code: props.channel })}</p>
  }
  const tools = given(props.tier, channelTools(res.data.definition))
  const shown = tools.filter((x) => !x.hidden)
  if (shown.length === 0) {
    return (
      <div class="li ev-tool">
        <span class="sq off" />
        <span class="grow mono t12">mcp/{props.channel}</span>
        <span class="faint t12">
          {tools[0] ? hiddenText(tools[0], props.tier) : t('envs.d.channel.unlisted')}
        </span>
      </div>
    )
  }
  return (
    <>
      {shown.map((x) => (
        <div key={x.name} class="li ev-tool">
          <span class="sq ok" />
          <span class="grow mono t12 ev-any">{claudeName(props.channel, x.name)}</span>
        </div>
      ))}
    </>
  )
}

/** fileOf is a catalog resource as its repository file: meta first, then its document. */
function fileOf(r: Schemas['CatalogResource']): string {
  const meta: Record<string, unknown> = { name: r.name }
  if (r.summary) meta.summary = r.summary
  meta.scope = r.scope
  meta.policy = r.policy
  if (r.stages.length) meta.stages = r.stages
  if (r.maintainers?.length) meta.maintainers = r.maintainers.map((m) => m.username)
  return toYaml({ meta, ...(r.definition as Record<string, unknown>) })
}

function RepoFile(props: { e: Entry }) {
  const { e } = props
  const res = useLoad(
    async () => unwrap(await api.GET('/api/v1/catalog/{code}', { params: { path: { code: e.x.code } } })),
    [e.x.code],
  )
  const path = `${DIRS[e.kind]}/${e.x.code}.yaml`
  return (
    <>
      <p class="dim t13">{e.x.origin === 'web' ? t('envs.file.web') : t('envs.file.repo', { path })}</p>
      {res.state === 'loading' && <Loading />}
      {res.state === 'failed' && <LoadError error={res.error} retry={res.reload} />}
      {res.data && <CodeBox text={fileOf(res.data)} label={path} />}
      {e.kind === 'database' && e.x.channels.map((c) => <ChannelFile key={c.code} code={c.code} />)}
      <p class="hint">
        <Icon name="shield" /> {t('envs.file.checks')}
      </p>
    </>
  )
}

function ChannelFile(props: { code: string }) {
  const res = useChannel(props.code)
  const path = `mcp/${props.code}.yaml`
  return (
    <Section title={t('envs.file.channel', { path })}>
      {res.state === 'loading' && <Loading />}
      {res.state === 'failed' && <LoadError error={res.error} retry={res.reload} />}
      {res.data && <CodeBox text={fileOf(res.data)} label={path} />}
    </Section>
  )
}

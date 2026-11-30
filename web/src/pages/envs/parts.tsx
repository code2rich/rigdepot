// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// The small pieces the environments page, its details drawer and its dialogs share: the tier, level and
// access badges, and the names of sign-in methods, engines and origins.

import { t, type MessageKey } from '../../i18n'
import { href } from '../../router/paths'
import { Icon } from '../../ui/icons'
import { level, type Access, type Database, type Env, type Level, type Server, type Tier } from './tiers'

/** Each tier: its name, its badge style, and the two lines of the strip (the AI's default, who gets it). */
export const TIER: Record<Tier, [MessageKey, string, MessageKey, MessageKey]> = {
  dev: ['envs.tier.dev', '', 'envs.tier.dev.level', 'envs.tier.dev.who'],
  test: ['envs.tier.test', 'info', 'envs.tier.test.level', 'envs.tier.test.who'],
  staging: ['envs.tier.staging', 'warn', 'envs.tier.staging.level', 'envs.tier.staging.who'],
  prod: ['envs.tier.prod', 'bad', 'envs.tier.prod.level', 'envs.tier.prod.who'],
}

export const LEVEL: Record<Level, [MessageKey, string]> = {
  none: ['envs.level.none', ''],
  read: ['envs.level.read', 'ok'],
  write: ['envs.level.write', 'warn'],
  exec: ['envs.level.exec', 'warn'],
}

export const ACCESS: Record<Access['state'], [MessageKey, string]> = {
  allowed: ['envs.access.allowed', 'ok'],
  needs_secret: ['envs.access.needs_secret', 'warn'],
  no_channel: ['envs.access.no_channel', ''],
  not_granted: ['envs.access.not_granted', ''],
  forbidden: ['envs.access.forbidden', 'bad'],
}

export function TierBadge(props: { tier: Tier }) {
  const [name, cls] = TIER[props.tier]
  return (
    <span class={`badge ${cls}`.trim()} data-tier={props.tier}>
      {t(name)}
    </span>
  )
}

/** LevelBadge is the AI's level, and says so when it is the tier's default because none is written. */
export function LevelBadge(props: { x: Server | Database }) {
  const { level: l, byDefault } = level(props.x)
  const [name, cls] = LEVEL[l]
  return (
    <>
      <span class={`badge ${cls}`.trim()}>{t(name)}</span>
      {byDefault && <div class="sub">{t('envs.level.default')}</div>}
    </>
  )
}

export function AccessBadge(props: { a: Access }) {
  const [name, cls] = ACCESS[props.a.state]
  return (
    <span class={`badge ${cls}`.trim()}>
      {props.a.state === 'forbidden' && <Icon name="ban" />}
      {t(name)}
    </span>
  )
}

/** My access: the badge, and the secrets to set when that is what is missing. */
export function AccessCell(props: { a: Access }) {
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

export const LOGIN: Record<string, MessageKey> = {
  'ssh-key': 'envs.login.ssh-key',
  'ssh-cert': 'envs.login.ssh-cert',
  password: 'envs.login.password',
  none: 'envs.login.none',
}

export const ENGINE: Record<string, string> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  sqlite: 'SQLite',
  redis: 'Redis',
  mongodb: 'MongoDB',
}

/** originName says where an entry was registered: the resource repository, an upload or the web. */
export function originName(origin: Env['origin']): string {
  if (origin === 'web') return t('catalog.origin.web')
  if (origin === 'upload') return t('catalog.origin.upload')
  return t('catalog.origin.repo')
}

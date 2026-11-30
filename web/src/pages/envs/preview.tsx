// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// The delivery preview (the prototype's envPreview): what the person's next sync writes for environments,
// as the environments part of `rgd sync --plan` shows it. The map skill with how many environments of each
// tier, then the single entry: which tools of each database's channel the AI is given, and why not the
// others. Below, the map's SKILL.md itself. There is no guard hook in the first stage, so none is listed.

import { api, unwrap } from '../../api/client'
import { BRAND } from '../../brand.gen'
import { locale, t } from '../../i18n'
import { LoadError, Loading, useLoad } from '../../ui/load'
import { Modal } from '../../ui/overlay'
import { CodeBox } from '../../ui/say'
import { MAP_SKILL, renderMap } from './aimap'
import { hiddenText } from './drawer'
import { TIER } from './parts'
import { TIERS, type EnvMap, type Tier } from './tiers'
import { channelTools, entryTool, given, type ChannelTool } from './tools'

/** A channel of the map: the MCP server bound to a database, and the tier it is bound to. */
interface Channel {
  code: string
  tier: Tier
}

function channelsOf(map: EnvMap): Channel[] {
  const seen = new Map<string, Channel>()
  for (const d of map.databases)
    for (const c of d.channels) if (!seen.has(c.code)) seen.set(c.code, { code: c.code, tier: d.tier })
  return [...seen.values()].sort(
    (a, b) => TIERS.indexOf(a.tier) - TIERS.indexOf(b.tier) || a.code.localeCompare(b.code),
  )
}

/** planLines writes the single entry's part of the plan, one line a tool (or a channel that gives none). */
export function planLines(
  channels: readonly { code: string; tier: Tier; tools?: ChannelTool[] }[],
): string[] {
  const out: string[] = []
  const line = (sign: string, name: string, why: string) => out.push(`  ${sign} ${name.padEnd(26)} ${why}`)
  for (const c of channels) {
    if (!c.tools) {
      line('?', c.code, t('envs.d.channel.failed', { code: c.code }))
      continue
    }
    const tools = given(c.tier, c.tools)
    const shown = tools.filter((x) => !x.hidden)
    if (shown.length === 0) {
      line(
        '-',
        c.code,
        tools[0] ? hiddenText(tools[0], c.tier) : t('envs.pv.unlisted', { tier: t(TIER[c.tier][0]) }),
      )
      continue
    }
    for (const x of tools) {
      line(
        x.hidden ? '-' : '+',
        entryTool(c.code, x.name),
        x.hidden ? hiddenText(x, c.tier) : t('envs.pv.given', { tier: t(TIER[c.tier][0]) }),
      )
    }
  }
  return out
}

export function Preview(props: { map: EnvMap; onClose: () => void }) {
  const channels = channelsOf(props.map)
  const tools = useLoad(
    async () =>
      Promise.all(
        channels.map((c) =>
          api
            .GET('/api/v1/catalog/{code}', { params: { path: { code: c.code } } })
            .then(unwrap)
            .then(
              (r) => ({ ...c, tools: channelTools(r.definition) as ChannelTool[] | undefined }),
              () => ({ ...c, tools: undefined }),
            ),
        ),
      ),
    [props.map],
  )
  const files = renderMap(props.map, locale.value)
  const tiers = TIERS.map((tier) => [tier, props.map.envs.filter((e) => e.tier === tier).length] as const)
    .filter(([, n]) => n > 0)
    .map(([tier, n]) => `${t(TIER[tier][0])} ${n}`)
    .join(' · ')

  const plan = tools.data && [
    `$ ${BRAND.cli} sync --plan`,
    '',
    t('envs.pv.map', { count: files.pages.length, tiers }),
    `  + ${`${MAP_SKILL}/`.padEnd(26)} ${t('envs.pv.map.files', { count: files.pages.length })}`,
    '',
    t('envs.pv.entry', { entry: BRAND.mcpEntry }),
    ...(channels.length > 0 ? planLines(tools.data) : [`  ${t('envs.pv.entry.none')}`]),
  ]

  return (
    <Modal
      title={t('envs.pv.title')}
      onClose={props.onClose}
      wide
      foot={
        <button type="button" class="btn primary" onClick={props.onClose}>
          {t('envs.pv.ok')}
        </button>
      }
    >
      <p class="dim t13">{t('envs.pv.lead')}</p>
      {tools.state === 'loading' && <Loading />}
      {tools.state === 'failed' && <LoadError error={tools.error} retry={tools.reload} />}
      {plan && (
        <div class="ev-plan">
          <CodeBox text={plan.join('\n')} label={t('envs.pv.plan')} />
        </div>
      )}
      <div class="sect-t">{`${MAP_SKILL}/SKILL.md`}</div>
      <CodeBox text={files.skill} label={`${MAP_SKILL}/SKILL.md`} />
      <p class="hint">{t('envs.ai.lang')}</p>
    </Modal>
  )
}

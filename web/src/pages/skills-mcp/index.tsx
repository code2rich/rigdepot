// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

import { BRAND } from '../../brand.gen'
import { t } from '../../i18n'
import { href } from '../../router/paths'
import { PageHeader } from '../../ui/page-header'
import { Cmd } from '../../ui/say'
import { loginCommand } from '../connect/commands'

const CLI = BRAND.cli
const SERVER_NAME = `${BRAND.cliLong}-skills`

export default function SkillsMCP() {
  return (
    <>
      <PageHeader page="skills-mcp" title={t('nav.skills_mcp')} lead={t('skills_mcp.lead')} />
      <div class="grid g-main">
        <div class="grid" style={{ alignContent: 'start' }}>
          <section class="card pad">
            <h3>{t('skills_mcp.setup')}</h3>
            <p class="dim t13">{t('skills_mcp.setup_desc')}</p>
            <Cmd text={loginCommand()} />
            <a class="btn" href={href('/connect')}>
              {t('skills_mcp.connect')}
            </a>
          </section>
          <section class="card pad">
            <h3>{t('skills_mcp.clients')}</h3>
            <p class="dim t13">{t('skills_mcp.clients_desc')}</p>
            <h4>Codex</h4>
            <Cmd text={`codex mcp add ${SERVER_NAME} -- ${CLI} mcp skills`} />
            <h4>Claude Code</h4>
            <Cmd text={`claude mcp add --scope user ${SERVER_NAME} -- ${CLI} mcp skills`} />
            <h4>Pi</h4>
            <Cmd text={`pi mcp add ${SERVER_NAME} -- ${CLI} mcp skills`} />
            <h4>DeepSeek Harness</h4>
            <Cmd
              text={`- id: ${SERVER_NAME}\n  name: "@deepseek-ai/dsh-mcp-client"\n  config:\n    serverName: ${SERVER_NAME}\n    transport: stdio\n    command: ${CLI}\n    args: [mcp, skills]`}
            />
            <h4>{t('skills_mcp.generic')}</h4>
            <p class="dim t13">{t('skills_mcp.generic_desc')}</p>
          </section>
        </div>
        <div class="grid" style={{ alignContent: 'start' }}>
          <section class="card pad">
            <h3>{t('skills_mcp.operations')}</h3>
            <p class="dim t13">{t('skills_mcp.operations_desc')}</p>
            <Cmd text={`${CLI} mcp skills --allow-install`} />
            <p class="dim t13">{t('skills_mcp.return_desc')}</p>
          </section>
          <section class="card pad">
            <h3>{t('skills_mcp.intake')}</h3>
            <p class="dim t13">{t('skills_mcp.intake_desc')}</p>
            <Cmd text={`${CLI} mcp skills --draft-source "/absolute/path/to/my-skills"`} />
            <Cmd
              text={`${CLI} mcp skills --draft-source "$HOME/.claude/skills" --allow-install --allow-draft-update`}
            />
          </section>
        </div>
      </div>
    </>
  )
}

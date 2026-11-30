// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// A-06 环境 against the development stand-in: what pages.spec.ts cannot reach by opening an address. The
// tier strip filters and counts, each of the three tabs lists what the stand-in's map has, production is
// off limits; every card and row opens the details drawer with its three tabs; the delivery preview lists
// the map and the single entry's tools; registering takes secret references and never a password. Every
// tab, the drawer and both dialogs pass axe and keep within 390 px, in Chinese and English, light and dark.

import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { noSidewaysScroll, ready } from '../lib/console'

async function axe(page: Page): Promise<string[]> {
  const result = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  return result.violations.map(
    (v) => `${v.id}: ${v.help} — ${v.nodes.map((n) => n.target.join(' ')).join(' | ')}`,
  )
}

const TABS = {
  'zh-CN': ['环境', '服务器', '数据库'],
  en: ['Environments', 'Servers', 'Databases'],
} as const

const DRAWER_TABS = {
  'zh-CN': ['概览', 'AI 看到的', '仓库文件'],
  en: ['Overview', 'What the AI sees', 'Repository file'],
} as const

/** The header's two dialogs, by the button that opens each and the one that closes it. */
const DIALOGS = {
  'zh-CN': [
    ['下发预览', '知道了'],
    ['登记', '取消'],
  ],
  en: [
    ['Delivery preview', 'Got it'],
    ['Register', 'Cancel'],
  ],
} as const

test.describe('environments', () => {
  test('a member of the shop sees its map by tier', async ({ page }) => {
    await page.goto('/envs?mock=member&lang=en')
    await ready(page)
    await expect(page.locator('.eyebrow')).toContainText('A-06')
    await expect(page.getByRole('navigation').getByRole('link', { name: 'Environments' })).toHaveAttribute(
      'aria-current',
      'page',
    )

    // One lane per tier; the payments environment is not the shop member's.
    const lanes = page.locator('.lane')
    await expect(lanes).toHaveCount(4)
    await expect(page.locator('.ec')).toHaveCount(4)
    await expect(page.getByText('Payments test')).toHaveCount(0)
    await expect(page.locator('.lane[data-tier="prod"] .ec')).toContainText('Off limits to AI')
    await expect(page.locator('.lane[data-tier="test"] .ec')).toContainText(
      'Query shop-test-mysql (read-only)',
    )
    await expect(page.locator('.lane[data-tier="staging"] .ec')).toContainText('Not given to the AI yet')

    // The strip filters, and pressing the same tier again shows every tier.
    const testTier = page.locator('.tier-c[data-tier="test"]')
    await testTier.click()
    await expect(testTier).toHaveAttribute('aria-pressed', 'true')
    await expect(lanes).toHaveCount(1)
    await page.getByRole('button', { name: /^Databases/ }).click()
    await expect(page.locator('tbody tr')).toHaveCount(2)
    await testTier.click()
    await expect(page.locator('tbody tr')).toHaveCount(5)
    await expect(page.locator('tbody tr', { hasText: 'shop-prod-mysql' })).toContainText('Off limits to AI')
    await expect(page.locator('tbody tr', { hasText: 'shop-test-mysql' })).toContainText('mcp/shop-db')
  })

  test('a newcomer is told which secret a database waits for', async ({ page }) => {
    await page.goto('/envs?mock=member&scene=fresh&lang=en')
    await ready(page)
    await page.getByRole('button', { name: /^Databases/ }).click()
    const row = page.locator('tbody tr', { hasText: 'shop-test-mysql' })
    await expect(row).toContainText('Secret missing')
    await expect(row).toContainText('SHOP_TEST_DB_RO')
    await expect(row.getByRole('link', { name: 'set it' })).toHaveAttribute('href', /\/keys$/)
  })

  test('nothing registered yet says how to start', async ({ page }) => {
    await page.goto('/envs?mock=member&scene=empty&lang=en')
    await ready(page)
    await expect(page.getByText('No environments yet')).toBeVisible()
  })

  test('a card opens the details drawer of its environment', async ({ page }) => {
    await page.goto('/envs?mock=admin&lang=en')
    await ready(page)
    await page.locator('.ec', { hasText: 'shop-test' }).click()
    await expect(page).toHaveURL(/\/envs\/env\/shop-test(\?|$)/)
    const drawer = page.getByRole('dialog', { name: 'Shop test' })
    await expect(drawer).toContainText('Environment · shop-test · Test')
    await expect(drawer).toContainText('https://shop-test.example.com/admin')
    await expect(drawer).toContainText('ops_admin')
    // No password, nor a way to see one, in the first stage.
    await expect(drawer.getByRole('button', { name: /show|password/i })).toHaveCount(0)

    await drawer.getByRole('button', { name: 'What the AI sees' }).click()
    const page_ = drawer.locator('pre.code').first()
    await expect(page_).toContainText('# shop-test Shop test')
    await expect(page_).toContainText('**What you can do**: Query the database (read-only)')
    await expect(page_).not.toContainText('${secret:')
    await expect(drawer).toContainText('mcp__rigdepot__shop-db__query')
    await expect(drawer).not.toContainText('shop-db__execute')

    await drawer.getByRole('button', { name: 'Repository file' }).click()
    await expect(drawer).toContainText('envs/shop-test.yaml in the resource repository')
    await expect(drawer.locator('pre.code')).toContainText('password: "${secret:SHOP_TEST_OPS_ADMIN}"')

    // A server of the environment opens its own details.
    await drawer.getByRole('button', { name: 'Overview' }).click()
    await drawer.getByRole('link', { name: 'Shop test app server' }).click()
    await expect(page).toHaveURL(/\/envs\/server\/shop-test-app01(\?|$)/)
    await expect(page.getByRole('dialog', { name: 'Shop test app server' })).toContainText(
      'Described only: the AI knows where it is',
    )
    await page.keyboard.press('Escape')
    await expect(page).toHaveURL(/\/envs(\?|$)/)
    await expect(page.getByRole('dialog')).toHaveCount(0)
  })

  test('a database row shows which tools of its channel the AI gets', async ({ page }) => {
    await page.goto('/envs?mock=admin&lang=en')
    await ready(page)
    await page.getByRole('button', { name: /^Databases/ }).click()
    await page.locator('tbody tr', { hasText: 'shop-test-mysql' }).click()
    const drawer = page.getByRole('dialog', { name: 'Shop test database' })
    const tool = (name: string) =>
      drawer.locator('.ev-tool').filter({ has: page.getByText(name, { exact: true }) })
    await expect(tool('query')).toContainText('Given to the AI')
    await expect(tool('list_tables')).toContainText('Test: not marked as a query')
    await expect(tool('execute')).toContainText('Test: writes, so not given to the AI')
    await expect(drawer).toContainText('ai_ro')
    await expect(drawer).toContainText('Listed so people know it exists')

    await page.goto('/envs/database/shop-staging-mysql?mock=admin&lang=en')
    await ready(page)
    const staging = page.getByRole('dialog', { name: 'Shop staging database' })
    await expect(staging).toContainText('Not given to the AI in this version')
    // Staging says that it is there and what it is for, never how to reach it (envmap.Redact): no
    // channel, bastion, port or accounts, as in the map.
    await expect(staging).toContainText('None: the AI knows where it is but can’t reach it')
    await expect(staging).toContainText('mysql.shop-staging.example.com')
    for (const hidden of ['mcp/shop-stg-db', ':3306', 'ai_ro', '100 rows'])
      await expect(staging).not.toContainText(hidden)
  })

  test('production is off limits in the drawer and the map', async ({ page }) => {
    await page.goto('/envs/env/shop-prod?mock=member&lang=en')
    await ready(page)
    const drawer = page.getByRole('dialog', { name: 'Shop production' })
    await expect(drawer.locator('.callout.bad')).toContainText('off limits to the AI, for everyone')
    await drawer.getByRole('button', { name: 'What the AI sees' }).click()
    await expect(drawer.locator('pre.code')).toContainText('**Never connect, under any circumstances**')
    await expect(drawer.locator('pre.code')).not.toContainText('Shared accounts')
    await drawer.getByRole('button', { name: 'Repository file' }).click()
    await expect(drawer).toContainText('Registered on the web')
  })

  test('an entry not in the map says so', async ({ page }) => {
    await page.goto('/envs/env/pay-test?mock=member&lang=en')
    await ready(page)
    await expect(page.getByRole('dialog')).toContainText('Not in your environment map')
  })

  test('the delivery preview lists the map and the single entry', async ({ page }) => {
    await page.goto('/envs?mock=member&lang=en')
    await ready(page)
    await page.getByRole('button', { name: 'Delivery preview' }).click()
    const dialog = page.getByRole('dialog', { name: 'Delivery preview: environments' })
    const plan = dialog.locator('.ev-plan pre')
    await expect(plan).toContainText('$ rgd sync --plan')
    await expect(plan).toContainText(
      'Environment map (4 environments: Dev 1 · Test 1 · Staging 1 · Production 1)',
    )
    await expect(plan).toContainText('+ rgd-environments/')
    await expect(plan).toContainText(/\+ shop-db__query +Test: given to the AI/)
    await expect(plan).toContainText(/- shop-db__execute +Test: writes/)
    await expect(plan).toContainText(/\+ shop-dev-db__execute +Dev: given to the AI/)
    // GET /me/envmap names no channel of a staging or production database (envmap.Redact), so the
    // preview lists none: no tool of theirs reaches the AI in this version anyway.
    await expect(plan).not.toContainText('shop-stg-db')
    await expect(dialog.locator('pre').nth(1)).toContainText('name: "rgd-environments"')
    // A member has nothing to register.
    await dialog.getByRole('button', { name: 'Got it' }).click()
    await expect(page.getByRole('button', { name: 'Register', exact: true })).toHaveCount(0)
  })

  test('registering takes secret references, never a password', async ({ page }) => {
    await page.goto('/envs?mock=owner&lang=en')
    await ready(page)
    await page.getByRole('button', { name: 'Register', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Register an environment, server or database' })
    for (const kind of ['Environment', 'Server', 'Database']) {
      await dialog.getByRole('button', { name: kind, exact: true }).click()
      if (kind === 'Environment') await dialog.getByRole('button', { name: 'Add an account' }).click()
      await expect(dialog.locator('input[type="password"]'), kind).toHaveCount(0)
      await expect(
        dialog.locator('input[autocomplete="current-password"], input[autocomplete="new-password"]'),
      ).toHaveCount(0)
    }

    // A database, into the repository: the file has the reference, and a password typed as a name is refused.
    await dialog.getByLabel('Name', { exact: true }).fill('Membership test database')
    await dialog.getByLabel('Code', { exact: true }).fill('member-test-mysql')
    await dialog.getByLabel('Environment').selectOption('shop-test')
    await dialog.getByLabel('Host').fill('mysql.member-test.example.com')
    await dialog.getByLabel('The AI’s read-only account').fill('ai_ro')
    const secret = dialog.getByLabel('Secret with its password', { exact: true })
    await expect(secret.locator('option', { hasText: '${secret:JIRA_API_TOKEN}' })).toHaveCount(1)
    await secret.selectOption({ label: 'A new secret name…' })
    const name = dialog.getByLabel(/Name of the new secret/)
    await name.fill('hunter2!')
    await dialog.getByRole('button', { name: 'Copy the file' }).click()
    await expect(dialog).toContainText('Never the password itself')
    await name.fill('MEMBER_TEST_DB_RO')
    // Staging allows read-only at most, production nothing.
    await dialog.getByLabel('Environment').selectOption('shop-prod')
    await expect(dialog.getByRole('group', { name: 'AI level' }).getByRole('button')).toHaveText([
      'The tier’s default',
      'No AI access',
    ])
    await dialog.getByLabel('Environment').selectOption('shop-test')
    await dialog.getByRole('group', { name: 'AI level' }).getByRole('button', { name: 'Read-only' }).click()
    const file = dialog.locator('pre.code')
    await expect(file).toContainText('password: "${secret:MEMBER_TEST_DB_RO}"')
    await expect(file).toContainText('env: shop-test')
    await expect(file).toContainText('level: read')

    // On the web only: it becomes a draft in resource management.
    await dialog.getByRole('button', { name: 'On the web only' }).click()
    await dialog.getByRole('button', { name: 'Register as a draft' }).click()
    await expect(page).toHaveURL(/\/manage\/resources\/member-test-mysql(\?|$)/)
    await expect(page.getByRole('dialog')).toContainText('Membership test database')
  })

  test('resource management registers the three kinds field by field', async ({ page }) => {
    await page.goto('/manage/resources?mock=admin&lang=en')
    await ready(page)
    await page.getByRole('button', { name: 'New resource' }).first().click()
    const pick = (kind: string) =>
      page.locator('button.pick', { has: page.locator('.pk-t', { hasText: new RegExp(`^${kind} ·`) }) })
    for (const kind of ['Environment', 'Server', 'Database']) await expect(pick(kind)).toHaveCount(1)
    await pick('Server').click()
    const drawer = page.getByRole('dialog', { name: 'New Server' })
    await expect(drawer.locator('textarea.mono')).toHaveCount(0)
    await expect(drawer.locator('input[type="password"]')).toHaveCount(0)
    await drawer.getByLabel('Name', { exact: true }).fill('Membership app server')
    await drawer.getByLabel('Code', { exact: true }).fill('member-app01')
    await drawer.getByLabel('Host').fill('app01.member.example.com')
    await drawer.getByRole('button', { name: 'Save as draft' }).click()
    await expect(page).toHaveURL(/\/manage\/resources\/member-app01(\?|$)/)
  })

  test('a channel that names an environment nobody published is refused, saying which', async ({ page }) => {
    await page.goto('/manage/resources?mock=admin&lang=en')
    await ready(page)
    await page.getByRole('button', { name: 'New resource' }).first().click()
    await page.locator('button.pick', { has: page.locator('.pk-t', { hasText: /^MCP ·/ }) }).click()
    const drawer = page.getByRole('dialog', { name: 'New MCP' })
    await drawer.getByLabel('Name', { exact: true }).fill('Membership test database (queries)')
    await drawer.getByLabel('Code', { exact: true }).fill('member-db')
    await drawer.locator('textarea.mono').fill(
      JSON.stringify({
        env: 'member-test',
        database: 'member-test-mysql',
        server: { type: 'stdio', command: 'mysql-mcp' },
        tools: [{ name: 'query', statement: 'sql' }],
      }),
    )
    await drawer.getByRole('button', { name: 'Save as draft' }).click()
    const alert = drawer.locator('.callout.bad')
    await expect(alert).toContainText('It refers to something that is not published')
    await expect(alert).toContainText('"member-test", which is not a published resource')
    await expect(alert).toContainText('"member-test-mysql", which is not a published resource')
    await expect(page).toHaveURL(/\/manage\/resources(\?|$)/)
  })

  for (const lang of ['zh-CN', 'en'] as const) {
    for (const theme of ['light', 'dark'] as const) {
      for (const width of [390, 1440]) {
        test(`every tab · ${lang} · ${theme} · ${width}px`, async ({ page, browserName }) => {
          await page.setViewportSize({ width, height: width < 600 ? 844 : 900 })
          await page.emulateMedia({ colorScheme: theme, reducedMotion: 'reduce' })
          await page.goto(`/envs?mock=owner&lang=${lang}`)
          await ready(page)
          for (const tab of TABS[lang]) {
            await test.step(tab, async () => {
              await page.locator('main .seg.lined button', { hasText: tab }).click()
              await noSidewaysScroll(page)
              // axe reads the page the same way in both engines; once is enough.
              if (browserName === 'chromium') expect.soft(await axe(page), `${tab} (${theme})`).toEqual([])
            })
          }
          for (const path of ['env/shop-test', 'server/shop-test-app01', 'database/shop-test-mysql']) {
            await page.goto(`/envs/${path}?mock=owner&lang=${lang}`)
            await ready(page)
            const drawer = page.getByRole('dialog')
            for (const tab of DRAWER_TABS[lang]) {
              await test.step(`${path} · ${tab}`, async () => {
                await drawer.locator('.d-tabs button', { hasText: tab }).click()
                await expect(drawer.locator('[aria-busy="true"], .loading')).toHaveCount(0)
                await noSidewaysScroll(page)
                if (browserName === 'chromium') expect.soft(await axe(page), `${path} ${tab}`).toEqual([])
              })
            }
          }
          await page.goto(`/envs?mock=owner&lang=${lang}`)
          await ready(page)
          for (const [button, ok] of DIALOGS[lang]) {
            await test.step(button, async () => {
              await page.getByRole('button', { name: button, exact: true }).click()
              const dialog = page.getByRole('dialog')
              await expect(dialog).toBeVisible()
              await noSidewaysScroll(page)
              if (browserName === 'chromium') expect.soft(await axe(page), button).toEqual([])
              await dialog.getByRole('button', { name: ok, exact: true }).click()
              await expect(dialog).toBeHidden()
            })
          }
        })
      }
    }
  }
})

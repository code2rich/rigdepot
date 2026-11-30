// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// A-06 环境 against a real server (ENV1-32), after the wizard (setup.spec.ts): the administrator registers a
// test environment, its database and the database's channel (an MCP server bound to both) on the web, and a
// staging environment with its database, publishing each from resource management. The environments page
// then shows what GET /api/v1/me/envmap says and the drawer what GET /api/v1/catalog/{code} holds: the
// lanes and what the AI can do, the database waiting for its secret, which channel tools the single entry
// gives the AI, the repository file with its secret reference, the delivery preview, and staging without a
// way in. A channel that names a database nobody published is refused, saying which (request.invalid with
// undefined-ref). Each browser uses codes of its own, so both can run against one server.

import { expect, test, type Locator, type Page } from '@playwright/test'
import { BRAND } from '../../src/brand.gen'
import {
  noMessageKeys,
  noSidewaysScroll,
  ready,
  recordData,
  shot,
  untranslated,
  watchErrors,
} from '../lib/console'
import { ADMIN, signIn } from '../lib/real'

test.describe.configure({ mode: 'serial' })

let page: Page
let errors: string[]
const notImplemented: string[] = []

test.beforeAll(async ({ browser }) => {
  page = await browser.newPage()
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await recordData(page)
  errors = watchErrors(page, notImplemented)
})

test.afterAll(async () => {
  if (notImplemented.length) {
    test.info().annotations.push({ type: 'not implemented (501)', description: notImplemented.join(' ') })
  }
  await page.close()
})

test.afterEach(() => {
  expect(errors, 'errors in the browser').toEqual([])
  errors.length = 0
})

async function check(where: string) {
  await ready(page)
  await expect(page.locator('main h1'), where).toBeVisible()
  await noSidewaysScroll(page)
  await noMessageKeys(page)
}

/** The codes of one browser's entries: e2e-test-c, e2e-test-c-mysql … for Chromium. */
function codes(browserName: string) {
  const b = browserName.slice(0, 1)
  const B = b.toUpperCase()
  return {
    b: B,
    env: `e2e-test-${b}`,
    db: `e2e-test-${b}-mysql`,
    channel: `e2e-test-${b}-db`,
    secret: `E2E_TEST_${B}_DB_RO`,
    staging: `e2e-stg-${b}`,
    stagingDb: `e2e-stg-${b}-mysql`,
  }
}

/** publish publishes the draft open in resource management's drawer, once its checks have passed. */
async function publish(code: string) {
  await expect(page).toHaveURL(new RegExp(`/manage/resources/${code}`))
  const drawer = page.getByRole('dialog')
  const button = drawer.getByRole('button', { name: 'Publish', exact: true })
  await expect(button, `${code}: publishing waits for the checks to pass`).toBeEnabled()
  await button.click()
  await expect(
    page.locator('main tr').filter({ hasText: code }).getByText('Published v1', { exact: true }),
  ).toBeVisible()
}

/** register fills the environments page's register dialog for the web and sends it. */
async function register(kind: 'Environment' | 'Database', fill: (dialog: Locator) => Promise<void>) {
  await page.goto('/envs?lang=en')
  await check('environments')
  await page
    .getByRole('button', { name: /^Register( the first environment)?$/ })
    .first()
    .click()
  const dialog = page.getByRole('dialog', { name: 'Register an environment, server or database' })
  await dialog.getByRole('button', { name: kind, exact: true }).click()
  await dialog.getByRole('button', { name: 'On the web only' }).click()
  await fill(dialog)
  await expect(dialog.locator('input[type="password"]')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Register as a draft' }).click()
}

async function environment(dialog: Locator, name: string, code: string, tier: 'Test' | 'Staging') {
  await dialog.getByLabel('Name', { exact: true }).fill(name)
  await dialog.getByLabel('Code', { exact: true }).fill(code)
  await dialog.getByRole('group', { name: 'Tier' }).getByRole('button', { name: tier, exact: true }).click()
  await dialog.getByRole('button', { name: 'Add a URL' }).click()
  await dialog.getByLabel('What it is').first().fill('Admin console')
  await dialog.getByLabel('URL', { exact: true }).first().fill(`https://${code}.example.com/admin`)
  await dialog.getByLabel('House rules for the AI').fill('Test data starts with e2e-')
}

async function database(dialog: Locator, name: string, code: string, env: string, secret: string) {
  await dialog.getByLabel('Name', { exact: true }).fill(name)
  await dialog.getByLabel('Code', { exact: true }).fill(code)
  await dialog.getByLabel('Environment').selectOption(env)
  await dialog.getByLabel('Host').fill(`mysql.${env}.example.com`)
  await dialog.getByLabel('Port').fill('3306')
  await dialog.getByLabel('Database name').fill('shop')
  await dialog.getByLabel('The AI’s read-only account').fill('ai_ro')
  await dialog
    .getByLabel('Secret with its password', { exact: true })
    .selectOption({ label: 'A new secret name…' })
  await dialog.getByLabel(/Name of the new secret/).fill(secret)
}

test('sign in', async () => {
  await signIn(page, ADMIN)
})

test('register and publish a test environment and its database', async ({ browserName }, info) => {
  const c = codes(browserName)
  await register('Environment', (d) => environment(d, `Shop test ${c.b}`, c.env, 'Test'))
  await publish(c.env)
  await register('Database', (d) => database(d, `Shop test database ${c.b}`, c.db, c.env, c.secret))
  await publish(c.db)
  await shot(page, info, `${browserName}-envs-db-published`)
})

test('a channel naming a database nobody published is refused, then registered', async ({ browserName }) => {
  const c = codes(browserName)
  await page.goto('/manage/resources?lang=en')
  await check('resources')
  await page.getByRole('button', { name: 'New resource' }).first().click()
  await page.locator('button.pick', { has: page.locator('.pk-t', { hasText: /^MCP ·/ }) }).click()
  const drawer = page.getByRole('dialog', { name: 'New MCP' })
  await drawer.getByLabel('Name', { exact: true }).fill(`Shop test database ${c.b} (queries)`)
  await drawer.getByLabel('Code', { exact: true }).fill(c.channel)
  const definition = (db: string) =>
    JSON.stringify(
      {
        env: c.env,
        database: db,
        server: {
          type: 'stdio',
          command: 'npx',
          args: ['-y', '@example/mysql-mcp@2.1.0', '--read-only'],
          env: {
            MYSQL_HOST: `mysql.${c.env}.example.com`,
            MYSQL_USER: 'ai_ro',
            MYSQL_PASSWORD: `\${secret:${c.secret}}`,
          },
        },
        tools: [
          { name: 'query', summary: 'Run a query', statement: 'sql' },
          { name: 'execute', summary: 'Run a write statement', writes: true },
        ],
      },
      null,
      2,
    )
  const json = drawer.locator('textarea.mono')
  await json.fill(definition(`${c.db}-gone`))
  await drawer.getByRole('button', { name: 'Save as draft' }).click()
  const refused = drawer.locator('.callout.bad')
  await expect(refused).toContainText(
    'It refers to something that is not published, or is not of the right kind',
  )
  await expect(refused).toContainText(`"${c.db}-gone"`)

  await json.fill(definition(c.db))
  await drawer.getByRole('button', { name: 'Save as draft' }).click()
  await publish(c.channel)
})

test('register and publish a staging environment and its database', async ({ browserName }) => {
  const c = codes(browserName)
  await register('Environment', (d) => environment(d, `Shop staging ${c.b}`, c.staging, 'Staging'))
  await publish(c.staging)
  await register('Database', (d) =>
    database(d, `Shop staging database ${c.b}`, c.stagingDb, c.staging, `E2E_STG_${c.b}_DB_RO`),
  )
  await publish(c.stagingDb)
})

test('the page shows the map the server works out', async ({ browserName }, info) => {
  const c = codes(browserName)
  await page.goto('/envs?lang=en')
  await check('environments')
  const card = page.locator('.lane[data-tier="test"] .ec', { hasText: c.env })
  await expect(card).toBeVisible()
  await expect(page.locator('.lane[data-tier="staging"] .ec', { hasText: c.staging })).toContainText(
    'Not given to the AI yet',
  )
  await page.getByRole('button', { name: /^Databases/ }).click()
  const row = page.locator('tbody tr', { hasText: c.db })
  // Nobody set the channel's secret yet.
  await expect(row).toContainText('Secret missing')
  await expect(row).toContainText(c.secret)
  await expect(row).toContainText(`mcp/${c.channel}`)
  await expect(page.locator('tbody tr', { hasText: c.stagingDb })).toContainText('Not given yet')
  await shot(page, info, `${browserName}-envs-databases`)
})

test('the drawer: overview, what the AI sees, the repository file', async ({ browserName }, info) => {
  const c = codes(browserName)
  await page.goto(`/envs/database/${c.db}?lang=en`)
  await check('database drawer')
  const drawer = page.getByRole('dialog', { name: `Shop test database ${c.b}` })
  const tool = (name: string) =>
    drawer.locator('.ev-tool').filter({ has: page.getByText(name, { exact: true }) })
  await expect(tool('query')).toContainText('Given to the AI')
  await expect(tool('execute')).toContainText('Test: writes, so not given to the AI')
  await expect(drawer).toContainText('ai_ro')

  await drawer.getByRole('button', { name: 'What the AI sees' }).click()
  const map = drawer.locator('pre.code').first()
  await expect(map).toContainText(`# ${c.env} Shop test ${c.b}`)
  await expect(map).not.toContainText('${secret:')
  await expect(drawer).toContainText(`mcp__${BRAND.mcpEntry}__${c.channel}__query`)
  await expect(drawer).not.toContainText(`${c.channel}__execute`)

  // The definitions come from GET /catalog/{code}: the database's and its channel's.
  await drawer.getByRole('button', { name: 'Repository file' }).click()
  await expect(drawer).toContainText('Registered on the web')
  const files = drawer.locator('pre.code')
  await expect(files.first()).toContainText(`env: ${c.env}`)
  await expect(files.first()).toContainText(`password: "\${secret:${c.secret}}"`)
  await expect(drawer).toContainText(`mcp/${c.channel}.yaml`)
  await expect(files.nth(1)).toContainText('statement: sql')
  await expect(files.nth(1)).toContainText(`database: ${c.db}`)
  await shot(page, info, `${browserName}-envs-drawer-file`)

  // Staging: there, but no way in (no account, port or channel in the map).
  await page.goto(`/envs/database/${c.stagingDb}?lang=en`)
  await check('staging drawer')
  const staging = page.getByRole('dialog', { name: `Shop staging database ${c.b}` })
  await expect(staging).toContainText(`mysql.${c.staging}.example.com`)
  await expect(staging).not.toContainText('ai_ro')
  await expect(staging).not.toContainText('3306')
  await staging.getByRole('button', { name: 'Repository file' }).click()
  await expect(staging.locator('pre.code').first()).toContainText(`env: ${c.staging}`)
})

test('the delivery preview lists the map and the channel tools', async ({ browserName }) => {
  const c = codes(browserName)
  await page.goto('/envs?lang=en')
  await check('environments')
  await page.getByRole('button', { name: 'Delivery preview' }).click()
  const dialog = page.getByRole('dialog', { name: 'Delivery preview: environments' })
  const plan = dialog.locator('.ev-plan pre')
  await expect(plan).toContainText('+ rgd-environments/')
  await expect(plan).toContainText(new RegExp(`\\+ ${c.channel}__query +Test: given to the AI`))
  await expect(plan).toContainText(new RegExp(`- ${c.channel}__execute +Test: writes`))
  await dialog.getByRole('button', { name: 'Got it' }).click()
  await expect(dialog).toBeHidden()
})

test('the page and a drawer at 390 px, dark, in Chinese and the pseudo-language', async ({
  browserName,
}, info) => {
  const c = codes(browserName)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'reduce' })
  for (const lang of ['zh-CN', 'en-XA']) {
    for (const path of ['/envs', `/envs/env/${c.env}`, `/envs/database/${c.db}`]) {
      await test.step(`${path} ${lang}`, async () => {
        await page.goto(`${path}?lang=${lang}`)
        await check(`${path} ${lang}`)
        if (lang === 'en-XA') {
          const plain = await untranslated(page, [BRAND.name, BRAND.cli, BRAND.server, BRAND.mcpEntry, ADMIN])
          expect.soft(plain, `${path}: plain English under the pseudo-language`).toEqual([])
        }
        await shot(page, info, `${browserName}-390-dark-${lang}${path.replaceAll('/', '-')}`)
      })
    }
  }
})

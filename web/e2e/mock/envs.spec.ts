// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// A-06 环境 against the development stand-in: what pages.spec.ts cannot reach by opening an address. The
// tier strip filters and counts, each of the three tabs lists what the stand-in's map has, production is
// off limits, and every tab passes axe and keeps within 390 px, in Chinese and English, light and dark.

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
              await page.locator('.seg.lined button', { hasText: tab }).click()
              await noSidewaysScroll(page)
              // axe reads the page the same way in both engines; once is enough.
              if (browserName === 'chromium') expect.soft(await axe(page), `${tab} (${theme})`).toEqual([])
            })
          }
        })
      }
    }
  }
})

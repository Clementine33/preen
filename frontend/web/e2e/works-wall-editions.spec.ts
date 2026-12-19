import { mkdirSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { expect, test } from './helpers/test.ts'

test('the wall finds both held editions and opens the exact number on Enter', async ({ page, request }) => {
  test.skip(process.env.BROWSER_E2E !== '1', 'requires the real backend stack')
  const state = JSON.parse(readFileSync(process.env.PREEN_E2E_STATE_FILE ?? path.resolve('e2e/.stack-state.json'), 'utf8'))
  const api = `http://127.0.0.1:${state.httpPort}/api/v1`
  const root = mkdtempSync(path.join(os.tmpdir(), 'preen-editions-'))
  const original = 'RJ01018238'
  const edition = 'RJ01018467'
  let libraryId: string | undefined
  try {
    for (const rj of [original, edition, 'RJ00305407']) mkdirSync(path.join(root, rj))
    const created = await request.post(`${api}/libraries`, {
      data: { name: 'Editions', root_path: root },
    })
    expect(created.ok()).toBe(true)
    libraryId = (await created.json()).id
    const scan = await request.post(`${api}/libraries/${libraryId}/scans`, { data: {} })
    expect(await scan.text()).toContain('event: completed')

    // Only the standalone page has metadata. Its first entry identifies the held original.
    const source = { source: 'dlsite', fetched_at: '2026-12-18T00:00:00.000000000Z' }
    const imported = await request.put(`${api}/works/${edition}/metadata`, {
      data: {
        relations: { ...source, role: 'original' },
        editions: {
          ...source,
          items: [
            { version_root_rj: original, language: 'JPN', display_order: 1 },
            { version_root_rj: edition, language: 'CHI_HANS', display_order: 2 },
          ],
        },
      },
    })
    expect(imported.ok()).toBe(true)
    await page.goto(`/works?library=${libraryId}`)
    const wall = page.getByTestId('work-wall')
    const cards = wall.locator('[data-rj]')
    await expect(cards).toHaveCount(3)
    await page.getByRole('button', { name: 'LANG' }).click()
    await page.getByRole('option', { name: '多版在库' }).click()
    await expect(cards).toHaveCount(2)
    await page.locator('.rail-clear').click()
    await expect(cards).toHaveCount(3)
    const find = page.getByPlaceholder('RJ / TITLE')
    await find.fill(original)
    await expect(cards).toHaveCount(2)
    await expect(wall.locator(`[data-rj="${edition}"]`)).toBeVisible()
    await find.press('Enter')
    await expect(page).toHaveURL(`/works/${original}`)
  }
  finally {
    await page.goto('/worksets').catch(() => {})
    if (libraryId)
      await request.delete(`${api}/libraries/${libraryId}`)
    rmSync(root, { recursive: true, force: true })
  }
})

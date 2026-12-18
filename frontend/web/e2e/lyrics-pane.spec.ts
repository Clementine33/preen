import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'

/** The detail page on a track whose first lyric is still 45s away. */
async function open(page: Page, width: number, height: number, dock: 'bottom' | 'right') {
  await page.setViewportSize({ width, height })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.route('**/__lyrics-pane', route => route.fulfill({
    contentType: 'text/html',
    body: '<html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="app"></div><script type="module" src="/e2e/lyrics-pane-harness.js"></script></body></html>',
  }))
  await page.goto('/__lyrics-pane')
  await page.waitForFunction(() => (window as any).detail?.tracks.length)
  await page.evaluate((dock) => {
    const { detail } = window as any
    detail.setDock(dock)
    detail.bayOpen = true
    detail.startTrack(1)
    detail.setLeaf('lrc')
  }, dock)
  await expect(page.locator('.lrc-line')).toHaveCount(80)
}

for (const [width, height] of [
  [1280, 720],
  [1920, 1080],
]) {
  for (const dock of ['right', 'bottom'] as const) {
    test(`lyrics show before the first line starts, and follow it, at ${width}x${height} docked ${dock}`, async ({ page }) => {
      await open(page, width, height, dock)
      const pane = (await page.locator('.leaf-body').boundingBox())!
      const first = (await page.locator('.lrc-line').first().boundingBox())!
      expect(first.y - pane.y).toBeLessThan(24)
      const fourth = (await page.locator('.lrc-line').nth(3).boundingBox())!
      expect(fourth.y + fourth.height).toBeLessThanOrEqual(pane.y + pane.height)
      if (dock === 'right')
        expect(pane.height).toBeGreaterThan((await page.locator('.deck').boundingBox())!.height)

      // The last line needs the bottom padding to reach its place.
      for (const line of [40, 79]) {
        await page.evaluate((elapsed) => { (window as any).player.$patch({ elapsed }) }, 45 + line * 6 + 1)
        await expect(page.locator('.lrc-line.now')).toContainText(`台詞 ${line}`)
        await expect.poll(async () => ((await page.locator('.lrc-line.now').boundingBox())!.y - pane.y) / pane.height).toBeCloseTo(0.38, 1)
      }
    })
  }
}

test.describe('phone layout', () => {
  test.use({ hasTouch: true, isMobile: true })

  for (const height of [844, 664]) {
    test(`keeps a single scroll pane, 180px+ artwork, and Escape-closable dialog sheet at 390x${height}`, async ({ page }) => {
      await page.setViewportSize({ width: 390, height })
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.route('**/__lyrics-pane', route => route.fulfill({
        contentType: 'text/html',
        body: '<html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="app"></div><script type="module" src="/e2e/lyrics-pane-harness.js"></script></body></html>',
      }))
      await page.goto('/__lyrics-pane')
      await page.waitForFunction(() => (window as any).detail?.tracks.length)

      // Idle bottom bar hides the work title and uses unified 48px page-head.
      const head = (await page.locator('header.page-head').boundingBox())!
      expect(head.height).toBeCloseTo(48, 0)
      await expect(page.locator('.baseline .bl-title')).toHaveText('')

      // Verify deck step buttons are not clipped by .pane overflow on 画册 stage (M-6).
      await page.evaluate(() => {
        const { detail } = window as any
        detail.showImg(0, 1)
      })
      const deckPane = (await page.locator('.deck-pane').boundingBox())!
      const prevBtn = (await page.locator('.deck .step.prev').boundingBox())!
      const nextBtn = (await page.locator('.deck .step.next').boundingBox())!
      expect(prevBtn.x).toBeGreaterThanOrEqual(deckPane.x - 1)
      expect(prevBtn.x).toBeGreaterThanOrEqual(0)
      expect(nextBtn.x + nextBtn.width).toBeLessThanOrEqual(deckPane.x + deckPane.width + 1)
      expect(nextBtn.x + nextBtn.width).toBeLessThanOrEqual(390)

      await page.evaluate(() => {
        const { detail } = window as any
        detail.startTrack(1)
        detail.setLeaf('lrc')
      })
      await expect(page.locator('.lrc-line')).toHaveCount(80)

      const frame = (await page.locator('.art-frame').boundingBox())!
      const artBar = (await page.locator('.art-bar').boundingBox())!
      const lrcBox = (await page.locator('.lrc-scroll').boundingBox())!
      const foot = (await page.locator('.baseline').boundingBox())!
      expect(frame.height).toBeGreaterThanOrEqual(180)
      expect(frame.y + frame.height).toBeLessThanOrEqual(artBar.y + 1)
      expect(artBar.y + artBar.height).toBeLessThanOrEqual(lrcBox.y + 1)
      expect(lrcBox.y + lrcBox.height).toBeLessThanOrEqual(foot.y + 1)
      expect(foot.y + foot.height).toBeLessThanOrEqual(height + 1)

      const scrollCount = await page.evaluate(() => {
        let count = 0
        for (const el of document.querySelectorAll('.m-detail *')) {
          if (el.closest('[inert], [aria-hidden="true"]'))
            continue
          const st = getComputedStyle(el)
          if (st.display !== 'none' && st.visibility !== 'hidden' && (st.overflowY === 'auto' || st.overflowY === 'scroll') && el.scrollHeight > el.clientHeight + 2)
            count++
        }
        return count
      })
      expect(scrollCount).toBe(1)

      for (const line of [40, 79]) {
        await page.evaluate((elapsed) => { (window as any).player.$patch({ elapsed }) }, 45 + line * 6 + 1)
        await expect(page.locator('.lrc-line.now')).toContainText(`台詞 ${line}`)
        await expect.poll(async () => ((await page.locator('.lrc-line.now').boundingBox())!.y - lrcBox.y) / lrcBox.height).toBeCloseTo(0.38, 1)
      }

      // LRC selector opens native modal <dialog> sheet in thumb zone, closes on Escape, and restores focus.
      const warnings: string[] = []
      page.on('console', (msg) => {
        if (msg.type() === 'warning' || msg.type() === 'error')
          warnings.push(msg.text())
      })
      const switchLrcBtn = page.getByRole('button', { name: '切换 LRC' })
      await switchLrcBtn.click()
      const dialog = page.locator('dialog.m-sheet')
      await expect(dialog).toHaveAttribute('open', '')
      const sheet = (await dialog.boundingBox())!
      const bar = (await page.locator('.sheet-bar').boundingBox())!
      expect(sheet.height).toBeLessThanOrEqual(height * 0.62 + 1)
      expect(sheet.y).toBeGreaterThanOrEqual(height * 0.35 - 1)
      expect(bar.y + bar.height).toBeGreaterThanOrEqual(sheet.y + sheet.height - 2)
      await expect(page.locator('dialog.m-sheet .lrc-hint')).toBeVisible()
      expect(await page.evaluate(() => Boolean(document.activeElement?.closest('dialog.m-sheet')))).toBe(true)

      await page.keyboard.press('Escape')
      await expect(dialog).not.toHaveAttribute('open', '')
      expect(await page.evaluate(() => (window as any).detail.lrcMode)).toBe(false)
      await expect(switchLrcBtn).toBeFocused()

      // Opening from bottom bar 信息 also closes on Escape and restores focus.
      const infoBtn = page.locator('.bl-m-actions').getByRole('button', { name: '信息' })
      await infoBtn.click()
      await expect(dialog).toHaveAttribute('open', '')

      // A toast raised under the modal sheet (e.g. a collection add in 信息) renders on top of it.
      await page.evaluate(() => (window as any).toast.show({ text: '已添加到 收藏' }))
      const toast = page.locator('dialog.m-sheet [data-testid="toast"]')
      await expect(toast).toBeVisible()
      const box = (await toast.boundingBox())!
      expect(await page.evaluate(([x, y]) => Boolean(document.elementFromPoint(x, y)?.closest('[data-testid="toast"]')), [box.x + box.width / 2, box.y + box.height / 2])).toBe(true)

      await page.keyboard.press('Escape')
      await expect(dialog).not.toHaveAttribute('open', '')
      await expect(infoBtn).toBeFocused()

      expect(warnings).toEqual([])
    })
  }

  test('fits 320x568 without horizontal overflow across header, deck, bar, and sheet', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 568 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.route('**/__lyrics-pane', route => route.fulfill({
      contentType: 'text/html',
      body: '<html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="app"></div><script type="module" src="/e2e/lyrics-pane-harness.js"></script></body></html>',
    }))
    await page.goto('/__lyrics-pane')
    await page.waitForFunction(() => (window as any).detail?.tracks.length)

    await page.evaluate(() => {
      const { detail } = window as any
      detail.showImg(0, 1)
      detail.startTrack(1)
      detail.setLeaf('colophon')
    })

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > 320)
    expect(overflow).toBe(false)

    const head = (await page.locator('header.page-head').boundingBox())!
    const rjBox = (await page.locator('.m-rj').boundingBox())!
    const stageSwitch = (await page.locator('.stage-switch').boundingBox())!
    expect(head.x + head.width).toBeLessThanOrEqual(320)
    expect(rjBox.x + rjBox.width).toBeLessThanOrEqual(stageSwitch.x + 1)
    expect(stageSwitch.x + stageSwitch.width).toBeLessThanOrEqual(320)

    const deckPane = (await page.locator('.deck-pane').boundingBox())!
    const prevBtn = (await page.locator('.deck .step.prev').boundingBox())!
    const nextBtn = (await page.locator('.deck .step.next').boundingBox())!
    expect(prevBtn.x).toBeGreaterThanOrEqual(deckPane.x - 1)
    expect(nextBtn.x + nextBtn.width).toBeLessThanOrEqual(deckPane.x + deckPane.width + 1)

    const blLeft = (await page.locator('.baseline .bl-left').boundingBox())!
    const blActions = (await page.locator('.baseline .bl-m-actions').boundingBox())!
    expect(blLeft.width).toBeGreaterThan(40)
    expect(blActions.x + blActions.width).toBeLessThanOrEqual(320)

    await page.locator('.bl-m-actions').getByRole('button', { name: '信息' }).click()
    const dialog = page.locator('dialog.m-sheet')
    await expect(dialog).toHaveAttribute('open', '')
    const bar = (await page.locator('.sheet-bar').boundingBox())!
    expect(bar.x + bar.width).toBeLessThanOrEqual(320)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= 320)).toBe(true)

    await page.keyboard.press('Escape')
    await expect(dialog).not.toHaveAttribute('open', '')
  })
})

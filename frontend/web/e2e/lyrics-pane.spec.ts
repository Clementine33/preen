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

test('on a phone the lyrics stay as tall as their lines', async ({ page }) => {
  await open(page, 390, 844, 'right')
  expect((await page.locator('.lrc-scroll').boundingBox())!.height).toBeGreaterThan(844)
})

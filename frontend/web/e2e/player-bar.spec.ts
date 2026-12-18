import { expect, test } from '@playwright/test'

const screens = [
  {
    name: 'desktop',
    width: 1280,
    height: 720,
    touch: false,
  },
  {
    name: 'narrow window',
    width: 700,
    height: 600,
    touch: false,
  },
  {
    name: 'tablet',
    width: 1024,
    height: 768,
    touch: true,
  },
  {
    name: 'phone',
    width: 390,
    height: 844,
    touch: true,
  },
]

for (const { name, width, height, touch } of screens) {
  test.describe(name, () => {
    test.use({
      viewport: { width, height },
      hasTouch: touch,
      isMobile: touch,
    })

    test('keeps its controls on screen, clear of toasts and visibly focused', async ({ page }) => {
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.route('**/__player-bar', route => route.fulfill({ contentType: 'text/html', body: `
        <html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head>
        <body><div id="app"></div><script type="module" src="/e2e/player-bar-harness.js"></script></body></html>` }))
      await page.goto('/__player-bar')

      const toast = (await page.getByTestId('toast').boundingBox())!
      const bar = (await page.locator('.baseline').boundingBox())!
      expect(toast.y + toast.height).toBeLessThanOrEqual(bar.y)
      expect(bar.y + bar.height).toBeLessThanOrEqual(height)
      for (const cell of await page.locator('.bl-cell').all()) {
        const box = (await cell.boundingBox())!
        expect(box.y).toBeGreaterThanOrEqual(bar.y)
        expect(box.y + box.height).toBeLessThanOrEqual(bar.y + bar.height)
        if (touch)
          expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(44)
      }

      // The focus line differs from the button it is drawn on.
      const main = page.getByRole('button', { name: 'Resume' })
      await page.getByRole('button', { name: 'Rewind 10 seconds' }).focus()
      await page.keyboard.press('Tab')
      await expect(main).toBeFocused()
      const focus = await main.evaluate((el) => {
        const style = getComputedStyle(el)
        return { line: style.outlineColor, style: style.outlineStyle, fill: style.backgroundColor }
      })
      expect(focus.style).toBe('solid')
      expect(focus.line).not.toBe(focus.fill)

      if (!touch) {
        const scrub = (await page.locator('.bl-scrub').boundingBox())!
        await page.mouse.move(scrub.x + 1, scrub.y + scrub.height / 2)
        const tip = (await page.locator('.bl-tip').boundingBox())!
        expect(tip.x).toBeGreaterThanOrEqual(0)
      }
      else if (width <= 768) {
        const scrub = (await page.locator('.bl-scrub').boundingBox())!
        expect(scrub.y).toBeGreaterThanOrEqual(bar.y + 20)
      }
    })
  })
}

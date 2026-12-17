import type { LyricsFrame } from '@/lib/desktop/desktop-adapter'
import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import { compileStyle, parse } from 'vue/compiler-sfc'
import LyricsWindowView from './LyricsWindowView.vue'
import source from './LyricsWindowView.vue?raw'

function frame(over: Partial<LyricsFrame> = {}): LyricsFrame {
  return {
    rj: 'RJ1',
    title: 'Track',
    paused: false,
    hasPrev: true,
    hasNext: true,
    line: null,
    noLyrics: false,
    ...over,
  }
}
function show(over?: Partial<LyricsFrame>, slots = {}) {
  return mount(LyricsWindowView, {
    props: {
      frame: frame(over),
    },
    slots,
    global: {
      stubs: { Transition: false },
    },
  })
}

it('shows the current line, and a two-line cue as a main and a smaller sub line', () => {
  const wrapper = show({
    line: { key: 'k', text: 'こんにちは\n你好\nignored' },
  })
  expect(wrapper.findAll('.main').map(n => n.text())).toEqual(['こんにちは'])
  expect(wrapper.findAll('.sub').map(n => n.text())).toEqual(['你好'])
})

it('dims a held cue', () => {
  expect(show({
    line: { key: 'k', text: 'a', dim: true },
  }).find('.line').classes()).toContain('dim')
})

it('shows the title before the first line, with 无歌词 when the track has none', () => {
  expect(show().find('.line').text()).toBe('Track')
  expect(show().find('.none').exists()).toBe(false)
  expect(show({ noLyrics: true }).find('.none').text()).toBe('无歌词')
})

it('disables prev and next by the frame and labels play/pause by state', () => {
  const wrapper = show({ hasPrev: false, hasNext: false, paused: true })
  const [prev, toggle, next] = wrapper.findAll('button')
  expect(prev.attributes('disabled')).toBeDefined()
  expect(next.attributes('disabled')).toBeDefined()
  expect(toggle.attributes('aria-label')).toBe('Resume')
})

it('emits the three commands', async () => {
  const wrapper = show()
  for (const button of wrapper.findAll('button')) await button.trigger('click')
  expect(wrapper.emitted('command')).toEqual([
    ['prev'],
    ['toggle'],
    ['next'],
  ])
})

it('renders host-supplied buttons in the bar and leaves it with the three commands otherwise', () => {
  expect(show().findAll('.bar button')).toHaveLength(3)
  const wrapper = show({}, { host: '<button type="button" class="host">x</button>' })
  expect(wrapper.findAll('.bar button')).toHaveLength(4)
  expect(wrapper.find('.bar .host').exists()).toBe(true)
})

it('lets a transparent window clear the lyrics background, not only the page', () => {
  const { descriptor } = parse(source)
  const { code, errors } = compileStyle({
    source: descriptor.styles[0].content,
    filename: 'LyricsWindowView.vue',
    id: 'data-v-test',
    scoped: true,
  })
  expect(errors).toEqual([])
  // Scoped compilation once dropped the trailing `.lw`, leaving the dark background on.
  expect(code).toMatch(/html\.lw-clear \.lw[^{]*\{[^}]*background:\s*transparent/)
})

it('hides the control bar while locked, whatever the pointer or focus state', () => {
  expect(show({}, {}).find('.lw').classes()).not.toContain('locked')
  const wrapper = mount(LyricsWindowView, {
    props: {
      frame: frame(),
      locked: true,
    },
  })
  expect(wrapper.find('.lw').classes()).toContain('locked')
  const { descriptor } = parse(source)
  const { code } = compileStyle({
    source: descriptor.styles[0].content,
    filename: 'LyricsWindowView.vue',
    id: 'data-v-test',
    scoped: true,
  })
  expect(code).toMatch(/\.lw:not\(\.locked\):hover[^{]*\.bar/)
  expect(code).not.toMatch(/\.bar:focus-within/)
})

it('scrolls both lines of a step by the same distance, whatever their row counts', async () => {
  const height = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get')
    .mockImplementation(function (this: HTMLElement) { return this.children.length * 40 })
  const wrapper = show({
    line: { key: 'a', text: 'a\nb', dim: false },
  })
  await wrapper.setProps({
    frame: frame({
      line: {
        key: 'b',
        text: 'c',
        dim: false,
        advance: true,
      },
    }),
  })
  const [old, next] = wrapper.findAll<HTMLElement>('.line').map(n => n.element)
  // Each adds half its own height (50%) to half the other's.
  expect(old.style.getPropertyValue('--other-h')).toBe('40px')
  expect(next.style.getPropertyValue('--other-h')).toBe('80px')
  height.mockRestore()
})

it('fades a dimmed line out as it leaves', () => {
  // Same specificity as `.line.dim` and later in the sheet, so opacity 0 wins.
  expect(source.indexOf('.line.lw-line-leave-to {')).toBeGreaterThan(source.indexOf('.line.dim {'))
})

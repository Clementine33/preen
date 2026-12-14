import type { VueWrapper } from '@vue/test-utils'
import type { ApiClientContract, RenameSettings } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { apiClientKey } from '@/lib/api/client'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import RenameSettingsFields from './RenameSettingsFields.vue'

enableAutoUnmount(afterEach)

afterEach(() => {
  vi.restoreAllMocks()
})

async function mountFields(stored: RenameSettings = { template: '[{rj}] {title}' }): Promise<{
  wrapper: VueWrapper
  api: ApiClientContract
}> {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: RenameSettingsFields },
    ],
  })
  await router.push('/')
  await router.isReady()

  const api = apiStub({
    getTaskSettings: vi.fn(async () => ({ settings: stored, etag: '"e1"' })) as never,
    saveTaskSettings: vi.fn(async (_type: string, settings: unknown) => ({ settings, etag: '"e2"' })) as never,
  } as never)

  const wrapper = mount({
    render: () => h(RouterView),
  }, {
    global: {
      plugins: [
        createPinia(),
        router,
        installTestQueryPlugin(),
      ],
      provide: {
        [apiClientKey]: api,
      },
    },
  })
  await flushPromises()
  return { wrapper, api }
}

describe('renameSettingsFields', () => {
  it('renders pure Chinese placeholder chips with English titles and inserts English tokens at the caret', async () => {
    const { wrapper } = await mountFields()
    const cases = [
      ['rj', 'RJ号', '{rj}'],
      ['title', '标题', '{title}'],
      ['circle', '社团', '{circle}'],
      ['voice_actors', '声优', '{voice_actors}'],
      ['language', '语言', '{language}'],
      ['release_date', '发售日', '{release_date}'],
    ] as const

    for (const [key, label, token] of cases) {
      const chip = wrapper.get(`[data-testid="rename-placeholder-${key}"]`)
      expect(chip.text()).toBe(label)
      expect(chip.attributes('title')).toBe(token)
    }

    const input = wrapper.get('[data-testid="rename-template"]').element as HTMLInputElement
    input.setSelectionRange(6, 6)
    await wrapper.get('[data-testid="rename-placeholder-circle"]').trigger('click')
    expect((wrapper.get('[data-testid="rename-template"]').element as HTMLInputElement).value).toBe('[{rj}]{circle} {title}')
  })

  it('keeps preset ordering canonical and idempotent when toggling presets off and back on', async () => {
    const { wrapper } = await mountFields({
      template: '[{rj}] {title}',
      title_filters: [
        { start: '【', end: '】' },
        { start: '♥️', end: '♥️' },
      ],
    })

    expect(wrapper.get('[data-testid="rename-filter-preset-check"]').text()).toBe('☑\uFE0E…☑\uFE0E')
    expect(wrapper.get('[data-testid="rename-filter-preset-heart"]').text()).toBe('♥\uFE0E…♥\uFE0E')
    expect(wrapper.get('[data-testid="rename-filter-preset-check"]').text()).not.toContain('\uFE0F')
    expect(wrapper.get('[data-testid="rename-filter-preset-heart"]').text()).not.toContain('\uFE0F')

    expect(wrapper.get('[data-testid="rename-filter-preset-bracketed"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-testid="rename-filter-preset-heart"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(false)

    // Toggle first preset off, then back on: canonical preset ordering restores clean state.
    await wrapper.get('[data-testid="rename-filter-preset-bracketed"]').trigger('click')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="rename-filters-modified"]').exists()).toBe(true)

    await wrapper.get('[data-testid="rename-filter-preset-bracketed"]').trigger('click')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="rename-filters-modified"]').exists()).toBe(false)

    // Toggling a server-saved ♥️ preset off and back on preserves its literal and restores clean state.
    await wrapper.get('[data-testid="rename-filter-preset-heart"]').trigger('click')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(true)
    await wrapper.get('[data-testid="rename-filter-preset-heart"]').trigger('click')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="rename-filters-modified"]').exists()).toBe(false)
  })

  it('adds symmetric and asymmetric custom rules, activates matching presets across VS variants, and deletes custom chips', async () => {
    const { wrapper, api } = await mountFields()

    // Symmetric rule by leaving end blank and pressing Enter; preserves surrounding spaces.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue(' - ')
    await wrapper.get('[data-testid="rename-filter-start"]').trigger('keydown.enter')
    expect(wrapper.findAll('[data-testid="rename-filter-custom-chip"] span').map(s => s.element.textContent)).toEqual([
      ' - … - ',
    ])

    // Explicit start + end via Add button.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue('<')
    await wrapper.get('[data-testid="rename-filter-end"]').setValue('>')
    await wrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    expect(wrapper.findAll('[data-testid="rename-filter-custom-chip"] span').map(s => s.element.textContent)).toEqual([
      ' - … - ',
      '<…>',
    ])

    // Custom input matching a preset with color VS activates and normalizes to the monochrome preset.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue('♥️')
    await wrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    expect(wrapper.get('[data-testid="rename-filter-preset-heart"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('[data-testid="rename-filter-custom-chip"]')).toHaveLength(2)

    // Delete first custom chip.
    await wrapper.get('[aria-label="删除规则  - … - "]').trigger('click')
    expect(wrapper.findAll('[data-testid="rename-filter-custom-chip"]')).toHaveLength(1)

    // Uncommitted input draft is not applied when clicking 应用.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue('(')
    await wrapper.get('[data-testid="settings-apply"]').trigger('click')
    await flushPromises()
    expect(api.saveTaskSettings).toHaveBeenCalledWith('rename', {
      template: '[{rj}] {title}',
      title_filters: [
        { start: '♥', end: '♥' },
        { start: '<', end: '>' },
      ],
    }, '"e1"')
  })

  it('validates custom filter inputs, enforces the 32-rule limit, and clears draft inputs on undo/restore/discard', async () => {
    const maxRules = Array.from({ length: 32 }, (_, i) => ({ start: `[${i}`, end: ']' }))
    const { wrapper } = await mountFields({
      template: '[{rj}] {title}',
      title_filters: [
        { start: '【', end: '】' },
      ],
    })

    // Whitespace + variation selector is rejected.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue(' \uFE0F ')
    await wrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    expect(wrapper.get('[data-testid="rename-filter-error"]').text()).toContain('不能为空或纯空白')

    // Over 16 runes (using 4-byte emoji) is rejected.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue('💖'.repeat(17))
    await wrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    expect(wrapper.get('[data-testid="rename-filter-error"]').text()).toContain('最多 16 个字符')

    // Duplicate rule (including VS-equivalent preset) is rejected.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue('【')
    await wrapper.get('[data-testid="rename-filter-end"]').setValue('】')
    await wrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    expect(wrapper.get('[data-testid="rename-filter-error"]').text()).toBe('该过滤规则已存在')

    // Undo clears both filter edits and input draft/error.
    await wrapper.get('[data-testid="rename-filter-preset-book"]').trigger('click')
    await wrapper.get('[data-testid="rename-filters-undo"]').trigger('click')
    expect((wrapper.get('[data-testid="rename-filter-start"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.find('[data-testid="rename-filter-error"]').exists()).toBe(false)

    // Discard clears draft input/error.
    await wrapper.get('[data-testid="rename-filter-preset-book"]').trigger('click')
    await wrapper.get('[data-testid="rename-filter-start"]').setValue(' \uFE0F ')
    await wrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    await wrapper.get('[data-testid="settings-discard"]').trigger('click')
    expect((wrapper.get('[data-testid="rename-filter-start"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.find('[data-testid="rename-filter-error"]').exists()).toBe(false)

    // Restore defaults clears filters and draft input/error.
    await wrapper.get('[data-testid="rename-filter-start"]').setValue('draft')
    await wrapper.get('[data-testid="settings-restore-defaults"]').trigger('click')
    expect(wrapper.get('[data-testid="rename-filter-preset-bracketed"]').attributes('aria-pressed')).toBe('false')
    expect((wrapper.get('[data-testid="rename-filter-start"]').element as HTMLInputElement).value).toBe('')

    // 32-rule limit enforcement.
    const { wrapper: fullWrapper } = await mountFields({
      template: '[{rj}] {title}',
      title_filters: maxRules,
    })
    await fullWrapper.get('[data-testid="rename-filter-start"]').setValue('(')
    await fullWrapper.get('[data-testid="rename-filter-add"]').trigger('click')
    expect(fullWrapper.get('[data-testid="rename-filter-error"]').text()).toContain('最多支持 32 条')
  })
})

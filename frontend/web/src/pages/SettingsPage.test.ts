import type { OutboundProxy, UserPreferencesUpdate } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { KEYS } from '@/composables/use-keymap'
import { useMotion } from '@/composables/use-motion'
import { UPDATE_NOTICE_KEY } from '@/composables/use-update-notice'
import { apiClientKey, ApiError } from '@/lib/api/client'
import { desktopAdapterKey } from '@/lib/desktop/desktop-adapter'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import SettingsPage from './SettingsPage.vue'

enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

async function mountPage(api: ReturnType<typeof apiStub>, path = '/settings', platform: 'browser' | 'desktop' = 'browser', setZoom?: (factor: number) => Promise<void>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/settings/:section(appearance|network|tags|maintenance|keys|about)?', name: 'settings', component: SettingsPage },
    ],
  })
  await router.push(path)
  const wrapper = mount(SettingsPage, {
    attachTo: document.body.appendChild(document.createElement('div')),
    global: {
      plugins: [
        createPinia(),
        router,
        installTestQueryPlugin(),
      ],
      provide: {
        [apiClientKey as symbol]: api,
        [desktopAdapterKey as symbol]: {
          platform,
          lyricsWindow: false,
          openLyricsWindow: async () => null,
          resolveApi: async () => ({ baseUrl: '', token: null }),
          setZoom,
        },
      },
    },
  })
  await flushPromises()
  return wrapper
}

describe('settings: logout', () => {
  it('clears the session before replacing the document', async () => {
    let resolveLogout!: () => void
    const deleteSession = vi.fn(() => new Promise<void>((resolve) => { resolveLogout = resolve }))
    const replace = vi.fn()
    vi.stubGlobal('location', { replace })
    const wrapper = await mountPage(apiStub({ deleteSession }), '/settings/about')
    await wrapper.get('[data-testid="logout"]').trigger('click')
    expect(replace).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="logout"]').attributes('disabled')).toBeDefined()
    resolveLogout()
    await flushPromises()
    expect(replace).toHaveBeenCalledExactlyOnceWith('/login')
  })

  it('keeps the page open and allows retry when logout fails', async () => {
    const replace = vi.fn()
    vi.stubGlobal('location', { replace })
    const wrapper = await mountPage(apiStub({
      deleteSession: vi.fn().mockRejectedValue(new Error('offline')),
    }), '/settings/about')
    await wrapper.get('[data-testid="logout"]').trigger('click')
    await flushPromises()
    expect(replace).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('退出失败')
    expect(wrapper.get('[data-testid="logout"]').attributes('disabled')).toBeUndefined()
  })
})

describe('settings: logout host', () => {
  it('offers Exit only for the cookie session of the browser host', async () => {
    expect((await mountPage(apiStub(), '/settings/about', 'browser')).find('[data-testid="logout"]').exists()).toBe(true)
    expect((await mountPage(apiStub(), '/settings/about', 'desktop')).find('[data-testid="logout"]').exists()).toBe(false)
  })
})

describe('settings: user tags', () => {
  const tags = [
    { id: 't1', name: '睡眠用' },
    { id: 't2', name: '雨音' },
  ]

  it('lists the whole vocabulary and keeps the typed name on a rename conflict', async () => {
    const renameUserTag = vi.fn().mockRejectedValue(new ApiError(409, 'USER_TAG_EXISTS', 'exists'))
    const wrapper = await mountPage(apiStub({
      listUserTags: vi.fn().mockResolvedValue(tags),
      renameUserTag,
    }), '/settings/tags')
    expect(wrapper.find('[data-testid="user-tag-t1"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="user-tag-t2"]').exists()).toBe(true)

    await wrapper.get('[data-testid="user-tag-rename-t2"]').trigger('click')
    await wrapper.get('[data-testid="user-tag-rename-input"]').setValue('睡眠用')
    await wrapper.get('[data-testid="user-tag-rename-submit"]').trigger('submit')
    await flushPromises()

    expect(renameUserTag).toHaveBeenCalledWith('t2', '睡眠用')
    expect(wrapper.get('[data-testid="user-tag-rename-error"]').text()).toContain('不会自动合并')
    expect((wrapper.get('[data-testid="user-tag-rename-input"]').element as HTMLInputElement).value).toBe('睡眠用')
  })

  it('deletes a tag only after confirmation and drops it from the list', async () => {
    const deleteUserTag = vi.fn().mockResolvedValue(undefined)
    const wrapper = await mountPage(apiStub({
      listUserTags: vi.fn().mockResolvedValue(tags),
      listTagFacets: vi.fn().mockResolvedValue({
        source_tags: [],
        user_tags: [
          { id: 't2', name: '雨音', work_count: 4 },
        ],
      }),
      deleteUserTag,
    }), '/settings/tags')

    await wrapper.get('[data-testid="user-tag-delete-t2"]').trigger('click')
    await flushPromises()
    expect(deleteUserTag).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('4 部作品上移除')

    document.querySelector<HTMLButtonElement>('[data-testid="user-tag-delete-confirm"]')!.click()
    await flushPromises()
    expect(deleteUserTag).toHaveBeenCalledWith('t2')
    expect(wrapper.find('[data-testid="user-tag-t2"]').exists()).toBe(false)
  })
})

describe('settings: format preference', () => {
  it('saves each edit at once, keeps the order, and rolls back with a toast on failure', async () => {
    const putPreferences = vi.fn(async (input: UserPreferencesUpdate) => ({ track_formats: input.track_formats ?? [] }))
    const wrapper = await mountPage(apiStub({
      getPreferences: vi.fn().mockResolvedValue({
        track_formats: ['WAV', 'FLAC'],
      }),
      putPreferences,
    }))
    const rows = () => wrapper.findAll('li[data-testid^="format-"]')
    expect(rows().map(row => row.get('span.font-mono').text())).toEqual(['WAV', 'FLAC'])

    await wrapper.get('[aria-label="FLAC 上移"]').trigger('click')
    await flushPromises()
    expect(putPreferences).toHaveBeenLastCalledWith({
      track_formats: ['FLAC', 'WAV'],
    })

    await wrapper.get('[data-testid="format-add-MP3"]').trigger('click')
    await flushPromises()
    expect(putPreferences).toHaveBeenLastCalledWith({
      track_formats: ['FLAC', 'WAV', 'MP3'],
    })
    expect(wrapper.find('[data-testid="format-add-MP3"]').exists()).toBe(false)

    putPreferences.mockRejectedValueOnce(new ApiError(500, 'INTERNAL', 'boom'))
    await wrapper.get('[aria-label="移除 WAV"]').trigger('click')
    await flushPromises()
    expect(rows().map(row => row.get('span.font-mono').text())).toEqual(['FLAC', 'WAV', 'MP3'])
  })
})

describe('settings: outbound proxy', () => {
  it('saves a picked mode at once, a typed URL on demand, and keeps a refused value beside the field', async () => {
    const putOutboundProxy = vi.fn(async (input: OutboundProxy) => ({
      ...input,
      url: input.url.trim(),
    }))
    const wrapper = await mountPage(apiStub({
      getOutboundProxy: vi.fn().mockResolvedValue({ mode: 'manual', url: 'socks5://127.0.0.1:7890' }),
      putOutboundProxy,
    }), '/settings/network')
    const input = () => wrapper.get<HTMLInputElement>('[data-testid="outbound-proxy-url"]')
    const pick = (mode: string) => wrapper.get(`[data-testid="outbound-proxy-settings"] [data-value="${mode}"]`).trigger('click')
    expect(input().element.value).toBe('socks5://127.0.0.1:7890')

    await input().setValue(' http://proxy:8080 ')
    await wrapper.get('[data-testid="outbound-proxy"]').trigger('submit')
    await flushPromises()
    expect(putOutboundProxy).toHaveBeenLastCalledWith({ mode: 'manual', url: ' http://proxy:8080 ' })
    expect(input().element.value).toBe('http://proxy:8080')

    putOutboundProxy.mockRejectedValueOnce(new ApiError(400, 'INVALID_OUTBOUND_PROXY', 'scheme must be http'))
    await input().setValue('ftp://x')
    await wrapper.get('[data-testid="outbound-proxy"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="outbound-proxy-error"]').text()).toContain('scheme must be http')
    expect(input().element.value).toBe('ftp://x')

    // Following the system saves on the click, keeping the stored URL, and hides the field.
    await pick('system')
    await flushPromises()
    expect(putOutboundProxy).toHaveBeenLastCalledWith({ mode: 'system', url: 'http://proxy:8080' })
    expect(wrapper.find('[data-testid="outbound-proxy-url"]').exists()).toBe(false)

    // Manual only reveals the field; nothing is saved until it is submitted.
    const calls = putOutboundProxy.mock.calls.length
    await pick('manual')
    expect(input().element.value).toBe('http://proxy:8080')
    expect(putOutboundProxy.mock.calls.length).toBe(calls)
  })
})

describe('settings: categories', () => {
  it('opens on appearance and switches category from the sidebar', async () => {
    const wrapper = await mountPage(apiStub({
      listUserTags: vi.fn().mockResolvedValue([]),
    }))
    expect(wrapper.get('[data-testid="settings-nav-appearance"]').attributes('aria-current')).toBe('page')
    expect(wrapper.find('[data-testid="user-tag-settings"]').exists()).toBe(false)

    await wrapper.get('[data-testid="settings-nav-tags"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="settings-nav-tags"]').attributes('aria-current')).toBe('page')
    expect(wrapper.find('[data-testid="user-tag-settings"]').exists()).toBe(true)
  })
})

describe('settings: appearance', () => {
  it('applies and stores the theme', async () => {
    const wrapper = await mountPage(apiStub())
    await wrapper.get('[data-testid="theme-preference"] [data-value="light"]').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('preen-theme')).toBe('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('stores the motion choice and marks the document', async () => {
    const wrapper = await mountPage(apiStub())
    await wrapper.get('[data-testid="motion-preference"] [data-value="reduce"]').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('preen-motion')).toBe('reduce')
    expect(document.documentElement.classList.contains('reduce-motion')).toBe(true)
    useMotion().preference.value = 'system'
    await flushPromises()
    expect(document.documentElement.classList.contains('reduce-motion')).toBe(false)
  })
})

describe('settings: zoom', () => {
  it('is offered only when the host can zoom', async () => {
    expect((await mountPage(apiStub())).find('[data-testid="zoom-preference"]').exists()).toBe(false)
    expect((await mountPage(apiStub(), '/settings', 'desktop', async () => {})).find('[data-testid="zoom-preference"]').exists()).toBe(true)
  })

  it('stores the chosen step and zooms the window', async () => {
    localStorage.clear()
    const setZoom = vi.fn(async () => {})
    const wrapper = await mountPage(apiStub(), '/settings', 'desktop', setZoom)
    expect(wrapper.get('[data-testid="zoom-preference"] [data-value="1"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('[data-testid="zoom-preference"] [data-value="1.25"]').trigger('click')
    await flushPromises()
    expect(setZoom).toHaveBeenCalledExactlyOnceWith(1.25)
    expect(localStorage.getItem('preen-zoom')).toBe('1.25')
    expect(wrapper.get('[data-testid="zoom-preference"] [data-value="1.25"]').attributes('aria-pressed')).toBe('true')
  })
})

describe('settings: keyboard shortcuts', () => {
  it('lists every shortcut of the registry, grouped, as read-only text', async () => {
    expect((await mountPage(apiStub())).find('[data-testid="settings-keys"]').exists()).toBe(false)
    const wrapper = await mountPage(apiStub(), '/settings/keys')
    expect(wrapper.get('[data-testid="settings-section"]').attributes('aria-label')).toBe('键盘快捷键')
    expect(wrapper.get('.strip-name').text()).toBe('KEYBOARD')
    const list = wrapper.get('[data-testid="settings-keys"]')
    expect(list.findAll('dt').map(group => group.text())).toEqual(['播放器', '作品墙', '作品详情', '收藏夹'])
    const texts = list.findAll('dd').map(row => row.text())
    for (const descriptor of Object.values(KEYS)) expect(texts.some(row => row.includes(descriptor.text))).toBe(true)
    expect(list.findAll('kbd').map(key => key.text())).toContain('Shift+→')
    expect(list.find('input, button').exists()).toBe(false)
  })
})

describe('settings: about', () => {
  it('shows the server version and the licence', async () => {
    const wrapper = await mountPage(apiStub({
      getHealth: vi.fn(async () => ({ ok: true, version: '1.2.3' })),
    }), '/settings/about')
    expect(wrapper.get('[data-testid="settings-section"]').attributes('aria-label')).toBe('关于')
    expect(wrapper.find('h2').exists()).toBe(false)
    expect(wrapper.get('[data-testid="about-version"]').text()).toBe('1.2.3')
    expect(wrapper.get('[data-testid="settings-about"]').text()).toContain('GPL')
    expect(wrapper.get('[data-testid="about-repo"]').attributes('href')).toBe('https://github.com/Clementine33/preen')
  })

  it('shows a dash when the version cannot be read', async () => {
    const wrapper = await mountPage(apiStub({
      getHealth: vi.fn(async () => { throw new Error('down') }),
    }), '/settings/about')
    expect(wrapper.get('[data-testid="about-version"]').text()).toBe('—')
  })

  it('links to the new release beside the version only when one is available', async () => {
    const wrapper = await mountPage(apiStub({
      getUpdateCheck: vi.fn(async () => ({ state: 'available', latest_version: 'v0.3.0', release_url: 'https://example.test/releases/v0.3.0' } as const)),
    }), '/settings/about')
    const link = wrapper.get('[data-testid="about-update"]')
    expect(link.attributes('href')).toBe('https://example.test/releases/v0.3.0')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toBe('noopener noreferrer')
    expect(link.attributes('aria-label')).toBe('有新版本 v0.3.0')
    expect(link.attributes('title')).toBe('有新版本 v0.3.0')
  })

  it('turns the launch notice off for this browser and keeps the choice, leaving the update link', async () => {
    localStorage.removeItem(UPDATE_NOTICE_KEY)
    const api = apiStub({
      getUpdateCheck: vi.fn(async () => ({ state: 'available', latest_version: 'v0.3.0', release_url: 'https://example.test/releases/v0.3.0' } as const)),
    })
    const toggle = '[data-testid="about-update-notice-switch"]'
    const wrapper = await mountPage(api, '/settings/about')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('true')

    await wrapper.get(toggle).trigger('change')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    expect(wrapper.find('[data-testid="about-update"]').exists()).toBe(true)

    const reopened = await mountPage(api, '/settings/about')
    expect(reopened.get(toggle).attributes('aria-checked')).toBe('false')
    localStorage.removeItem(UPDATE_NOTICE_KEY)
  })

  it.each([
    { state: 'none' },
    { state: 'checking' },
  ] as const)('hides the update link while the state is $state', async (state) => {
    const wrapper = await mountPage(apiStub({
      getUpdateCheck: vi.fn(async () => state),
    }), '/settings/about')
    expect(wrapper.find('[data-testid="about-update"]').exists()).toBe(false)
  })
})

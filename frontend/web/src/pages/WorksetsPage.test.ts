import type { Library, UpdateLibraryInput } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { useToast } from '@/composables/use-toast'
import { apiClientKey, ApiError } from '@/lib/api/client'
import { desktopAdapterKey } from '@/lib/desktop/desktop-adapter'
import { queryKeys } from '@/queries/query-keys'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import WorksetsPage from './WorksetsPage.vue'

afterEach(() => document.body.replaceChildren())
enableAutoUnmount(afterEach)

function library(id: string, name: string, over: Partial<Library> = {}): Library {
  return {
    id,
    name,
    root_path: `/${id}`,
    storage_class: 'hdd',
    remote: false,
    auto_scan: true,
    catch_up_pending: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    last_scan_at: null,
    last_scan_status: 'completed',
    last_scan_error: '',
    intake_metadata_refresh: false,
    intake_rename: false,
    intake_enabled_at: null,
    ...over,
  }
}

async function mountPage(api: ReturnType<typeof apiStub>, queryPlugin = installTestQueryPlugin()) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/worksets', name: 'worksets', component: WorksetsPage },
      {
        path: '/worksets/:libraryId',
        name: 'workbench-overview',
        component: { template: '<div />' },
      },
      {
        path: '/works',
        name: 'works',
        component: { template: '<div />' },
      },
    ],
  })
  await router.push('/worksets')
  const wrapper = mount(WorksetsPage, {
    attachTo: document.body,
    global: {
      plugins: [
        createPinia(),
        router,
        queryPlugin,
      ],
      provide: {
        [apiClientKey as symbol]: api,
        [desktopAdapterKey as symbol]: {
          platform: 'browser',
          lyricsWindow: false,
          openLyricsWindow: async () => null,
          resolveApi: async () => ({ baseUrl: '', token: null }),
        },
      },
    },
  })
  await flushPromises()
  return wrapper
}

describe('worksets page: Default Library and entry cards', () => {
  const libraries = [
    library('lib-a', 'Archive', { last_scan_at: '2026-12-11T05:09:00Z' }),
    library('lib-b', 'Brazil', { last_scan_status: '' }),
  ]
  const defaultInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-default"]')!

  async function edit(wrapper: Awaited<ReturnType<typeof mountPage>>, id: string, toggle: boolean) {
    await wrapper.get(`[data-testid="edit-${id}"]`).trigger('click')
    await flushPromises()
    if (toggle)
      defaultInput().click()
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
  }

  it('tags the Default Library, shows scan status and intake counts, and marks pending catch-up per card', async () => {
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue([
        { ...libraries[0], catch_up_pending: true, watch_error: 'watch_overflow' },
        { ...libraries[1], remote: true, watch_error: 'watch_limit' },
      ]),
      getPreferences: vi.fn().mockResolvedValue({ track_formats: [], default_library_id: 'lib-a' }),
      getIntakeLedger: vi.fn().mockImplementation(async (id: string) => ({
        pending: id === 'lib-a'
          ? 1
          : 0,
        attention: id === 'lib-a'
          ? 3
          : 0,
        items: [],
        run: null,
      })),
    }))

    expect(wrapper.find('[data-testid="default-lib-a"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="default-lib-b"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="remote-lib-a"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="remote-lib-b"]').text()).toBe('远程盘')
    expect(wrapper.find('[data-testid="scan-status-lib-a"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="scan-status-lib-b"]').text()).toBe('未扫描')
    expect(wrapper.get('[data-testid="card-intake-counts-lib-a"]').text()).toContain('需注意 3')
    expect(wrapper.get('[data-testid="card-intake-counts-lib-a"]').text()).toContain('待处理 1')
    expect(wrapper.get('[data-testid="library-card-lib-a"]').text()).toContain('待补扫')
    expect(wrapper.get('[data-testid="library-card-lib-b"]').text()).not.toContain('待补扫')
    expect(wrapper.get('[data-testid="library-card-lib-a"]').text()).toContain('监听事件队列溢出')
    expect(wrapper.get('[data-testid="library-card-lib-b"]').text()).toContain('监听数量已达上限')
  })

  it('moves the Default Library from the edit dialog', async () => {
    const putPreferences = vi.fn(async input => ({ track_formats: [], ...input }))
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue(libraries),
      getPreferences: vi.fn().mockResolvedValue({ track_formats: [], default_library_id: 'lib-a' }),
      putPreferences,
      updateLibrary: vi.fn(async (id: string) => libraries.find(item => item.id === id)!),
    }))
    await wrapper.get('[data-testid="edit-lib-b"]').trigger('click')
    await flushPromises()
    expect(defaultInput().checked).toBe(false)
    defaultInput().click()
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()

    expect(putPreferences).toHaveBeenCalledExactlyOnceWith({ default_library_id: 'lib-b' })
    expect(wrapper.find('[data-testid="default-lib-b"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="default-lib-a"]').exists()).toBe(false)
  })

  it('clears the Default Library by unticking it, and writes nothing when the choice is unchanged', async () => {
    const putPreferences = vi.fn(async input => ({ track_formats: [], ...input }))
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue(libraries),
      getPreferences: vi.fn().mockResolvedValue({ track_formats: [], default_library_id: 'lib-a' }),
      putPreferences,
      updateLibrary: vi.fn(async (id: string) => libraries.find(item => item.id === id)!),
    }))
    await edit(wrapper, 'lib-a', false)
    expect(putPreferences).not.toHaveBeenCalled()

    await edit(wrapper, 'lib-a', true)
    expect(putPreferences).toHaveBeenCalledExactlyOnceWith({ default_library_id: null })
    expect(wrapper.find('[data-testid="default-lib-a"]').exists()).toBe(false)
  })

  it('adds a library from the header NEW, with no default choice for a library not yet created', async () => {
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue(libraries),
    }))
    await wrapper.get('[data-testid="worksets-new"]').trigger('click')
    await flushPromises()

    expect(document.body.textContent).toContain('添加媒体库')
    expect(document.querySelector('[data-testid="library-default"]')).toBeNull()
  })
})

describe('worksets page: card intake switches and scan', () => {
  it('toggles intake switches inline and blocks enabling before a successful scan', async () => {
    const libScanned = library('lib-a', 'Archive')
    const libUnscanned = library('lib-b', 'Unscanned', { last_scan_status: '' })
    const updateLibrary = vi.fn().mockResolvedValue({ ...libScanned, intake_metadata_refresh: true })
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue([libScanned, libUnscanned]),
      updateLibrary,
    }))

    expect(wrapper.get('[data-testid="card-auto-metadata-lib-b"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="card-auto-rename-lib-b"]').attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="card-auto-metadata-lib-a"]').trigger('click')
    await flushPromises()
    expect(updateLibrary).toHaveBeenCalledWith('lib-a', { intake_metadata_refresh: true })
  })

  it('toggles automatic scans inline, also before the first scan', async () => {
    const unscanned = library('lib-a', 'Archive', { last_scan_status: '' })
    const updateLibrary = vi.fn().mockResolvedValue({ ...unscanned, auto_scan: false })
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue([unscanned]),
      updateLibrary,
    }))

    const button = wrapper.get('[data-testid="card-auto-scan-lib-a"]')
    expect(button.attributes('aria-pressed')).toBe('true')
    await button.trigger('click')
    await flushPromises()
    expect(updateLibrary).toHaveBeenCalledExactlyOnceWith('lib-a', { auto_scan: false })
  })

  it('surfaces INTAKE_REQUIRES_SUCCESSFUL_SCAN via toast when a card toggle is refused', async () => {
    const updateLibrary = vi.fn().mockRejectedValue(
      new ApiError(409, 'INTAKE_REQUIRES_SUCCESSFUL_SCAN', 'intake requires the last scan to have succeeded'),
    )
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue([
        library('lib-a', 'Archive'),
      ]),
      updateLibrary,
    }))

    await wrapper.get('[data-testid="card-auto-rename-lib-a"]').trigger('click')
    await flushPromises()

    expect(updateLibrary).toHaveBeenCalledWith('lib-a', { intake_rename: true })
    expect(useToast().current.value?.text).toContain('最近一次扫描未成功')
  })

  it('starts a scan directly from the card', async () => {
    const scanLibrary = vi.fn(async function* () {
      yield {
        type: 'started',
        data: { stage: 'scan' },
      } as const
      yield {
        type: 'completed',
        data: { stage: 'scan', scan_id: 'scan-1' },
      } as const
    })
    const wrapper = await mountPage(apiStub({
      listLibraries: vi.fn().mockResolvedValue([
        library('lib-a', 'Archive'),
      ]),
      scanLibrary,
    }))

    await wrapper.get('[data-testid="scan-lib-a"]').trigger('click')
    await flushPromises()
    expect(scanLibrary).toHaveBeenCalledWith('lib-a', expect.any(AbortSignal), undefined, undefined)
  })
})

describe('worksets page: library settings save', () => {
  const nameInput = () => document.querySelector<HTMLInputElement>('#library-name')!
  const submit = async () => {
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
  }

  async function openSettings() {
    const listLibraries = vi.fn(async () => [
      library('lib-a', 'Archive'),
    ])
    const updateLibrary = vi.fn(async (id: string) => library(id, 'x'))
    const queryPlugin = installTestQueryPlugin()
    const wrapper = await mountPage(apiStub({ listLibraries, updateLibrary }), queryPlugin)
    await wrapper.get('[data-testid="edit-lib-a"]').trigger('click')
    await flushPromises()
    return { queryClient: queryPlugin[1].queryClient, listLibraries, updateLibrary }
  }

  it('sends only the renamed field, leaving a setting another client changed meanwhile', async () => {
    const { queryClient, listLibraries, updateLibrary } = await openSettings()
    // Another client turned automatic scans off; the list refetches.
    listLibraries.mockResolvedValueOnce([
      {
        ...library('lib-a', 'Archive'),
        auto_scan: false,
      },
    ])
    await queryClient.invalidateQueries({
      queryKey: queryKeys.libraries.list(),
    })
    await flushPromises()
    expect(listLibraries).toHaveBeenCalledTimes(2)

    nameInput().value = 'Renamed'
    nameInput().dispatchEvent(new Event('input'))
    await submit()

    expect(updateLibrary).toHaveBeenCalledExactlyOnceWith('lib-a', { name: 'Renamed' })
  })

  it('sends only the toggled remote flag', async () => {
    const { updateLibrary } = await openSettings()
    document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!.click()
    await submit()

    expect(updateLibrary).toHaveBeenCalledExactlyOnceWith('lib-a', { remote: true })
  })

  it('writes nothing when nothing changed', async () => {
    const { updateLibrary } = await openSettings()
    await submit()

    expect(updateLibrary).not.toHaveBeenCalled()
  })

  it('after a committed PATCH and a failed default write, a retry sends only the flipped-back setting', async () => {
    const listLibraries = vi.fn(async () => [
      library('lib-a', 'Archive', { remote: false }),
    ])
    const updateLibrary = vi.fn(async (id: string, input: UpdateLibraryInput) => library(id, 'Archive', { remote: input.remote ?? false }))
    const putPreferences = vi.fn()
      .mockRejectedValueOnce(new Error('preferences write failed'))
      .mockImplementation(async input => input)
    await mountPage(apiStub({ listLibraries, updateLibrary, putPreferences }))
    document.querySelector<HTMLButtonElement>('[data-testid="edit-lib-a"]')!.click()
    await flushPromises()
    const remote = () => document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!

    remote().click()
    document.querySelector<HTMLInputElement>('[data-testid="library-default"]')!.click()
    await submit()
    expect(updateLibrary).toHaveBeenCalledExactlyOnceWith('lib-a', { remote: true })
    expect(document.querySelector('form')).not.toBeNull()

    remote().click()
    await submit()
    expect(updateLibrary).toHaveBeenCalledTimes(2)
    expect(updateLibrary).toHaveBeenLastCalledWith('lib-a', { remote: false })
    expect(putPreferences).toHaveBeenLastCalledWith({ default_library_id: 'lib-a' })
    expect(document.querySelector('form')).toBeNull()
  })

  it('keeps the chosen settings of a new library when its follow-up PATCH fails, and retries them', async () => {
    const createLibrary = vi.fn(async () => library('lib-new', 'New'))
    const updateLibrary = vi.fn()
      .mockRejectedValueOnce(new Error('patch failed'))
      .mockImplementation(async (id: string) => library(id, 'New'))
    await mountPage(apiStub({
      listLibraries: vi.fn(async () => []),
      createLibrary,
      updateLibrary,
    }))
    document.querySelector<HTMLButtonElement>('[data-testid="empty-add-library"]')!.click()
    await flushPromises()
    nameInput().value = 'New'
    nameInput().dispatchEvent(new Event('input'))
    const root = document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!
    root.value = '/lib-new'
    root.dispatchEvent(new Event('input'))
    document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!.click()
    await submit()
    expect(updateLibrary).toHaveBeenCalledExactlyOnceWith('lib-new', { remote: true })
    expect(document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!.checked).toBe(true)

    await submit()
    expect(createLibrary).toHaveBeenCalledOnce()
    expect(updateLibrary).toHaveBeenLastCalledWith('lib-new', { remote: true })
    expect(document.querySelector('form')).toBeNull()
  })

  async function createWith(createLibrary: () => Promise<Library>, updateLibrary: (id: string, input: UpdateLibraryInput) => Promise<Library>) {
    await mountPage(apiStub({
      listLibraries: vi.fn(async () => []),
      createLibrary,
      updateLibrary,
    }))
    document.querySelector<HTMLButtonElement>('[data-testid="empty-add-library"]')!.click()
    await flushPromises()
    nameInput().value = 'New'
    nameInput().dispatchEvent(new Event('input'))
    root().value = '/lib-new'
    root().dispatchEvent(new Event('input'))
    document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!.click()
  }
  const root = () => document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!

  it('sends a new library only the settings that differ from what the server created', async () => {
    // Untouched settings stay out, so a change another client makes after the POST survives.
    const updateLibrary = vi.fn(async (id: string) => library(id, 'New', { remote: true }))
    await createWith(async () => library('lib-new', 'New'), updateLibrary)
    await submit()
    expect(updateLibrary).toHaveBeenCalledExactlyOnceWith('lib-new', { remote: true })
  })

  it('skips the follow-up PATCH when the created library already holds the chosen settings', async () => {
    const updateLibrary = vi.fn()
    await createWith(async () => library('lib-new', 'New', { remote: true }), updateLibrary)
    await submit()
    expect(updateLibrary).not.toHaveBeenCalled()
    expect(document.querySelector('form')).toBeNull()
  })

  it('shows the created root, not a later edit, when the follow-up PATCH fails', async () => {
    let resolveCreate!: (created: Library) => void
    const updateLibrary = vi.fn().mockRejectedValueOnce(new Error('patch failed'))
    await createWith(() => new Promise<Library>((resolve) => { resolveCreate = resolve }), updateLibrary)
    document.querySelector('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    root().value = '/elsewhere'
    root().dispatchEvent(new Event('input'))
    resolveCreate(library('lib-new', 'New'))
    await flushPromises()
    expect(updateLibrary).toHaveBeenCalledOnce()
    expect(root().readOnly).toBe(true)
    expect(root().value).toBe('/lib-new')
  })
})

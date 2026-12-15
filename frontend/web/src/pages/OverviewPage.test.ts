import type { VueWrapper } from '@vue/test-utils'
import type { Router } from 'vue-router'
import type { Library, LibraryDir, MediaFactsStatus, Workset } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { installAddressHygiene } from '@/app/route-params'
import { useToast } from '@/composables/use-toast'
import { apiClientKey, ApiError } from '@/lib/api/client'
import { desktopAdapterKey } from '@/lib/desktop/desktop-adapter'
import { useLibraryUiStore } from '@/stores/library-ui'
import { useMediaFactsStore } from '@/stores/media-facts'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import OverviewPage from './OverviewPage.vue'

/** The page's selection store, as a row click would drive it. */
function ui() {
  return useLibraryUiStore()
}

/**
 * The overview is where a library's conversion scope is chosen (ADR 0001).
 * These tests drive the real page against a stubbed API: what they pin is the
 * behavior the record contract names — the create carries the selected library-relative
 * paths and the record it saw, a creation reports the folders it skipped, and
 * replacing an existing record is confirmed first.
 *
 * The directory rows themselves are virtualized and covered by the DirList
 * test; here the selection is driven through the same store action a row click
 * calls, so these tests are about the page contract, not about scrolling.
 */

const library: Library = {
  id: 'lib-1',
  name: 'Archive',
  root_path: '/music',
  created_at: '',
  updated_at: '',
  last_scan_at: null,
  last_scan_status: 'completed',
  last_scan_error: '',
  intake_metadata_refresh: false,
  intake_rename: false,
  intake_enabled_at: null,
  storage_class: 'hdd',
  remote: false,
  auto_scan: true,
  catch_up_pending: false,
}

const dirs: LibraryDir[] = [
  {
    name: 'albumA',
    path: '/music/albumA',
    rel_path: 'albumA',
    dir_id: 'dir-albumA',
    audio_file_count: 3,
    file_count: 4,
    added_at: '2026-05-01T00:00:00Z',
    work_code: null,
  },
  {
    name: 'docs',
    path: '/music/docs',
    rel_path: 'docs',
    dir_id: 'dir-docs',
    audio_file_count: 0,
    file_count: 1,
    added_at: '2026-05-02T00:00:00Z',
    work_code: null,
  },
]

const record: Workset = {
  workset_id: 'ws-1',
  title: 'Archive',
  version: 1,
  library: { library_id: 'lib-1', name: 'Archive', root_path: '/music' },
  members: [
    {
      member_id: 'm-1',
      folder_path: '/music/albumA',
      folder_name: 'albumA',
      rel_path: 'albumA',
      dir_id: 'dir-albumA',
    },
  ],
  updated_at: '',
  created_at: '',
}

function routerFor(guarded = false): Router {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/worksets/:libraryId', name: 'workbench-overview', component: OverviewPage },
      {
        path: '/worksets/:libraryId/f/:dirId',
        name: 'overview-files',
        component: {
          name: 'OverviewFilesStub',
          emits: ['openSidebar'],
          template: '<div data-testid="overview-files-stub" />',
        },
      },
      {
        path: '/worksets/:libraryId/conversion',
        name: 'conversion',
        component: { template: '<div />' },
      },
      {
        path: '/worksets/:libraryId/conversion/settings',
        name: 'conversion-settings',
        component: { template: '<div />' },
      },
      {
        path: '/worksets/:libraryId/rename',
        name: 'rename',
        component: { template: '<div />' },
      },
      {
        path: '/worksets/:libraryId/metadata',
        name: 'metadata-refresh',
        component: { template: '<div />' },
      },
      {
        path: '/worksets',
        name: 'worksets',
        component: { template: '<div />' },
      },
    ],
  })
  if (guarded)
    installAddressHygiene(router)
  return router
}

async function mountOverview(
  overrides: Partial<Record<string, unknown>> = {},
  start = '/worksets/lib-1',
  guarded = false,
): Promise<{
  wrapper: VueWrapper
  api: ReturnType<typeof apiStub>
  router: Router
}> {
  const api = apiStub({
    listLibraries: vi.fn().mockResolvedValue([library]),
    listDirs: vi.fn().mockResolvedValue(dirs),
    getCurrentRecord: vi.fn().mockResolvedValue({ workset: null }),
    ...overrides,
  } as never)
  const router = routerFor(guarded)
  await router.push(start)
  await router.isReady()
  const wrapper = mount(OverviewPage, {
    attachTo: document.body,
    global: {
      plugins: [
        createPinia(),
        router,
        installTestQueryPlugin(),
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
  return { wrapper, api, router }
}

async function selectLens(wrapper: VueWrapper, target: 'all' | 'attention' | 'batch') {
  await wrapper.get('[data-testid="workbench-nav-toggle"]').trigger('click')
  await flushPromises()
  await wrapper.get(`[data-testid="lens-${target}"]`).trigger('click')
  await flushPromises()
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  document.body.replaceChildren()
})
enableAutoUnmount(afterEach)

beforeEach(() => {
  localStorage.clear()
})

it.each([
  ['scan-button', undefined],
  ['full-rescan-button', 'full'],
] as const)('starts a scan through %s', async (entry, mode) => {
  const scanLibrary = vi.fn(async function* () {
    yield {
      type: 'started',
      data: { stage: 'scan' },
    } as const
    await new Promise<void>((resolve) => { finish = resolve })
    yield {
      type: 'completed',
      data: { stage: 'scan', scan_id: 'scan-1' },
    } as const
  })
  let finish = () => {}
  const { wrapper } = await mountOverview({ scanLibrary })
  // The full rescan lives in the control cabin, not in the top header.
  expect(wrapper.find('[data-testid="full-rescan-button"]').exists()).toBe(false)
  await wrapper.get('[data-testid="open-cabin"]').trigger('click')
  await flushPromises()
  const find = (id: string) => document.body.querySelector(`[data-testid="${id}"]`) as HTMLButtonElement
  if (entry === 'scan-button')
    await wrapper.get('[data-testid="scan-button"]').trigger('click')
  else
    find(entry).click()
  await flushPromises()
  expect(scanLibrary).toHaveBeenCalledWith('lib-1', expect.any(AbortSignal), undefined, mode)
  expect(wrapper.get('[data-testid="scan-button"]').attributes('disabled')).toBeDefined()
  expect(wrapper.find('[data-testid="cancel-scan"]').exists()).toBe(true)
  finish()
  await flushPromises()
})

it('disables full-rescan inside the mid-tier cabin sheet while scanning', async () => {
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(800)
  let finish = () => {}
  const scanLibrary = vi.fn(async function* () {
    yield {
      type: 'started',
      data: { stage: 'scan' },
    } as const
    await new Promise<void>((resolve) => { finish = resolve })
    yield {
      type: 'completed',
      data: { stage: 'scan', scan_id: 'scan-1' },
    } as const
  })
  const { wrapper } = await mountOverview({ scanLibrary })
  await wrapper.get('[data-testid="open-cabin"]').trigger('click')
  await flushPromises()
  await wrapper.get('[data-testid="scan-button"]').trigger('click')
  await flushPromises()
  expect(wrapper.get('[data-testid="scan-button"]').attributes('disabled')).toBeDefined()
  expect((document.body.querySelector('[data-testid="full-rescan-button"]') as HTMLButtonElement).disabled).toBe(true)
  finish()
  await flushPromises()
})

describe('workbench overview', () => {
  it('reads the intake ledger and surfaces counts inside the control cabin', async () => {
    const { wrapper, api } = await mountOverview({
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 1,
        attention: 2,
        items: [
          {
            copy_id: 'c-1',
            work_code: 'RJ00000001',
            rel_path: 'albumA',
            step: 'rename',
            reason_code: 'TARGET_EXISTS',
            updated_at: '2026-01-01T00:00:00Z',
          },
        ],
        run: null,
      }),
    })
    expect(api.getIntakeLedger).toHaveBeenCalledWith('lib-1', { limit: 20, page: 1 }, expect.anything())
    await wrapper.get('[data-testid="workbench-nav-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="lens-attention"]').text()).toContain('2')
    await wrapper.get('[data-testid="workbench-nav-close"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(document.body.querySelector('[data-testid="intake-counts"]')?.textContent).toBe('待处理 1 · 需注意 2')
  })

  it('lists what the scan saw, and offers no action until something is selected', async () => {
    const { wrapper, api } = await mountOverview()

    expect(api.listDirs).toHaveBeenCalled()
    // The overview shares the workbench navigation with the conversion page
    // instead of hand-rolling its own entry list. jsdom's zero-width
    // container is the narrow tier, so the same list lives in the drawer.
    await wrapper.get('[data-testid="workbench-nav-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="nav-overview"]').attributes('aria-current')).toBe('page')
    expect(wrapper.find('[data-testid="nav-conversion"]').exists()).toBe(true)
    await wrapper.get('[data-testid="workbench-nav-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="dir-list"]').text()).toContain('共 2 个文件夹')
    // The overview has no detail to show, so it does not reserve the wide
    // tier's detail column: the list is what the page is.
    expect(wrapper.find('[data-testid="workbench-detail-inline"]').exists()).toBe(false)
    // Browsing alone creates nothing, and there is no empty action strip.
    expect(wrapper.find('[data-testid="enter-conversion"]').exists()).toBe(false)

    ui().toggleDir('albumA', dirs)
    await flushPromises()
    expect(wrapper.get('[data-testid="enter-rename"]').text()).toContain('重命名')
    expect(wrapper.find('[data-testid="enter-metadata-refresh"]').exists()).toBe(true)
  })

  it('creates the record from the selected directory ids', async () => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 1,
      skipped: [],
    })
    const { wrapper, router } = await mountOverview({ createCurrentRecord })
    ui().toggleDir('albumA', dirs)
    await flushPromises()
    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()

    const request = createCurrentRecord.mock.calls[0] as unknown as [string, string, { selection: unknown }]
    expect(request[0]).toBe('lib-1')
    expect(request[1]).toBe('conversion')
    expect(request[2].selection).toEqual({
      dir_ids: ['dir-albumA'],
    })
    expect(router.currentRoute.value.name).toBe('conversion')
  })

  it('shows the selected count below and exactly at the server member limit', async () => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 2,
      skipped: [],
    })
    const { wrapper, router } = await mountOverview({
      getHealth: vi.fn().mockResolvedValue({ ok: true, version: 'test', workset_max_members: 2 }),
      createCurrentRecord,
    })
    ui().toggleDir('albumA', dirs)
    await flushPromises()
    expect(wrapper.text()).toContain('已选择 1 个文件夹')
    expect(wrapper.get('[data-testid="enter-conversion"]').attributes('disabled')).toBeUndefined()

    ui().toggleDir('docs', dirs)
    await flushPromises()
    expect(wrapper.text()).toContain('已选择 2 个文件夹')
    expect(useToast().current.value?.text ?? '').not.toContain('超过单个批次上限')
    for (const target of ['conversion', 'rename', 'metadata-refresh']) {
      expect(wrapper.get(`[data-testid="enter-${target}"]`).attributes('disabled')).toBeUndefined()
    }
    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()
    expect(createCurrentRecord).toHaveBeenCalled()
    expect(router.currentRoute.value.name).toBe('conversion')
  })

  it('disables every task entry and explains an over-limit selection', async () => {
    const { wrapper, api } = await mountOverview({
      getHealth: vi.fn().mockResolvedValue({ ok: true, version: 'test', workset_max_members: 1 }),
    })
    for (const dir of dirs) ui().toggleDir(dir.rel_path, dirs)
    await flushPromises()

    expect(wrapper.text()).toContain('已选择 2 个文件夹')
    expect(wrapper.text()).toContain('超过上限 1 个文件夹，请减少选择后再进入')
    expect(useToast().current.value?.text).toContain('超过单个批次上限 1 个')
    for (const target of ['conversion', 'rename', 'metadata-refresh']) {
      const entry = wrapper.get(`[data-testid="enter-${target}"]`)
      expect(entry.attributes('disabled')).toBeDefined()
      await entry.trigger('click')
    }
    expect(api.createCurrentRecord).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="clear-selection"]').attributes('disabled')).toBeUndefined()
  })

  it.each([
    [
      'loading',
      () => new Promise(() => {}),
    ],
    [
      'failed',
      () => Promise.reject(new Error('offline')),
    ],
    [
      'missing',
      () => Promise.resolve({ ok: true, version: 'older' }),
    ],
  ] as const)('allows creation when the member limit is %s', async (_state, getHealth) => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 2,
      skipped: [],
    })
    const { wrapper, router } = await mountOverview({
      getHealth: vi.fn(getHealth),
      createCurrentRecord,
    })
    for (const dir of dirs) ui().toggleDir(dir.rel_path, dirs)
    await flushPromises()

    expect(wrapper.text()).toContain('已选择 2 个文件夹')
    for (const target of ['conversion', 'rename', 'metadata-refresh']) {
      expect(wrapper.get(`[data-testid="enter-${target}"]`).attributes('disabled')).toBeUndefined()
    }
    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()
    expect(createCurrentRecord).toHaveBeenCalled()
    expect(router.currentRoute.value.name).toBe('conversion')
  })

  describe('search and order', () => {
    const coded: LibraryDir[] = [
      {
        name: 'RJ01000001 a',
        path: '/music/a',
        rel_path: 'a',
        dir_id: 'd-a',
        audio_file_count: 1,
        file_count: 1,
        added_at: '2026-05-03T00:00:00Z',
        work_code: 'RJ01000001',
      },
      {
        name: 'RJ01000003 c',
        path: '/music/c',
        rel_path: 'c',
        dir_id: 'd-c',
        audio_file_count: 1,
        file_count: 1,
        added_at: '2026-05-01T00:00:00Z',
        work_code: 'RJ01000003',
      },
      {
        name: 'plain',
        path: '/music/plain',
        rel_path: 'plain',
        dir_id: 'd-p',
        audio_file_count: 1,
        file_count: 1,
        added_at: '2026-05-02T00:00:00Z',
        work_code: null,
      },
    ]

    async function createWith(...selectedRels: string[]) {
      const createCurrentRecord = vi.fn().mockResolvedValue({
        workset: record,
        created: true,
        recorded: selectedRels.length,
        skipped: [],
      })
      const { wrapper } = await mountOverview({
        listDirs: vi.fn().mockResolvedValue(coded),
        createCurrentRecord,
      })
      for (const rel of selectedRels) ui().toggleDir(rel, coded)
      await flushPromises()
      await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
      await flushPromises()
      return (createCurrentRecord.mock.calls[0] as unknown as [string, string, { selection: unknown }])[2].selection
    }

    it('lists the selected ids when at most half of the folders are selected', async () => {
      expect(await createWith('a')).toEqual({
        dir_ids: ['d-a'],
      })
    })

    it('sends all with the unselected as exceptions when most are selected, however it was clicked', async () => {
      expect(await createWith('plain', 'a')).toEqual({
        all: true,
        except_dir_ids: ['d-c'],
      })
    })

    it('sends all with no exceptions for the whole library', async () => {
      expect(await createWith('c', 'a', 'plain')).toEqual({ all: true, except_dir_ids: [] })
    })

    it('narrows the list by search and counts what is shown', async () => {
      const { wrapper } = await mountOverview({
        listDirs: vi.fn().mockResolvedValue(coded),
      })
      await wrapper.get('[data-testid="overview-search-toggle"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="dir-search"]').setValue('rj01000003')
      expect(wrapper.get('[data-testid="dir-list"]').text()).toContain('共 1 个文件夹')
      expect(wrapper.get('[data-testid="dir-list-spacer"]').attributes('style')).toContain('height: 56px')
    })
  })

  it('keeps audio-less folders in the shared batch', async () => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 1,
      skipped: [],
    })
    const { wrapper, router } = await mountOverview({ createCurrentRecord })
    ui().toggleDir('docs', dirs)
    await flushPromises()
    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()

    const request = createCurrentRecord.mock.calls[0] as unknown as [string, string, { selection: unknown }]
    expect(request[1]).toBe('conversion')
    expect(request[2].selection).toEqual({
      dir_ids: ['dir-docs'],
    })
    expect(router.currentRoute.value.name).toBe('conversion')
  })

  it('reports the folders a creation skipped instead of hiding them', async () => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 1,
      skipped: [
        { dir_id: 'dir-docs', reason: 'unknown_dir' },
      ],
    })
    const { wrapper } = await mountOverview({ createCurrentRecord })
    ui().toggleDir('albumA', dirs)
    await flushPromises()
    await wrapper.get('[data-testid="enter-rename"]').trigger('click')
    await flushPromises()

    // Staying on the overview is what lets the skipped folders be read.
    expect(wrapper.get('[data-testid="skipped-report"]').text()).toContain('docs')
    expect(wrapper.get('[data-testid="skipped-report"]').text()).toContain('目录不存在')
  })

  it('tells the user once when the record holds another count than they selected', async () => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 3,
      skipped: [],
    })
    const { wrapper } = await mountOverview({ createCurrentRecord })
    ui().toggleDir('albumA', dirs)
    await flushPromises()
    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()

    expect(useToast().current.value?.text).toContain('实际记录了 3 个文件夹，与选择的 1 个不同')
  })

  it('asks before replacing an existing record', async () => {
    const createCurrentRecord = vi.fn().mockResolvedValue({
      workset: record,
      created: true,
      recorded: 1,
      skipped: [],
    })
    const { wrapper } = await mountOverview({
      getCurrentRecord: vi.fn().mockResolvedValue({ workset: record }),
      createCurrentRecord,
    })

    expect(wrapper.find('[data-testid="current-record"]').exists()).toBe(false)
    ui().toggleDir('albumA', dirs)
    await flushPromises()

    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()

    // Nothing was sent until the confirmation is accepted, and the dialog
    // says what replacing costs (ADR 0001). The modal is portalled, so it is
    // the document that holds it.
    expect(createCurrentRecord).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('删除所有 Task 的成员设置、当前计划与执行结果')
    expect(document.body.textContent).toContain('全局设置会保留')
    const confirm = document.body.querySelector('[data-testid="confirm-replace"]') as HTMLElement
    confirm.click()
    await flushPromises()

    const request = createCurrentRecord.mock.calls[0] as unknown as [string, string, { expected_current_id?: string }]
    expect(request[2].expected_current_id).toBe('ws-1')
  })

  it('surfaces a refused creation with the folders it could not use', async () => {
    const { ApiError } = await import('@/lib/api/client')
    const createCurrentRecord = vi
      .fn()
      .mockRejectedValue(
        new ApiError(400, 'NO_MEMBERS', 'none of the selected folders can join', ['dir-docs: unknown_dir']),
      )
    const { wrapper } = await mountOverview({ createCurrentRecord })
    ui().toggleDir('albumA', dirs)
    await flushPromises()
    await wrapper.get('[data-testid="enter-conversion"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-testid="create-error"]').text()).toContain('none of the selected folders')
    expect(wrapper.get('[data-testid="skipped-report"]').text()).toContain('docs')
  })
})

describe('media facts status line', () => {
  async function lineFor(status: MediaFactsStatus | null): Promise<string | null> {
    const { wrapper } = await mountOverview()
    useMediaFactsStore().status = status
    await flushPromises()
    const line = wrapper.find('[data-testid="media-facts-status"]')
    return line.exists()
      ? line.text()
      : null
  }
  const counts = (pending: number, unmeasurable: number) => [
    { library_id: 'lib-1', pending, unmeasurable },
  ]

  it('shows what is left while measuring, and that it will resume when paused', async () => {
    expect(await lineFor({
      state: 'running',
      libraries: counts(12345, 2),
    })).toBe('媒体事实 · 测量中 · 剩 12,345')
    expect(await lineFor({
      state: 'paused',
      libraries: counts(7, 0),
    })).toBe('媒体事实 · 已暂停，将自动继续 · 剩 7')
  })

  it('reports files that cannot be measured once nothing is pending', async () => {
    expect(await lineFor({
      state: 'idle',
      libraries: counts(0, 1500),
    })).toBe('媒体事实 · 1,500 个文件无法测量')
    expect(await lineFor({
      state: 'running',
      libraries: counts(0, 3),
    })).toBe('媒体事实 · 3 个文件无法测量')
  })

  it('stays hidden without a status, or when this library has nothing unknown', async () => {
    expect(await lineFor(null)).toBeNull()
    expect(await lineFor({ state: 'running', libraries: [] })).toBeNull()
    expect(await lineFor({
      state: 'running',
      libraries: [
        { library_id: 'other', pending: 5, unmeasurable: 5 },
      ],
    })).toBeNull()
  })
})

describe('intake lenses, attention table and control cabin', () => {
  const attentionItems = [
    {
      copy_id: 'c-1',
      work_code: 'RJ00000001',
      rel_path: 'albumA',
      step: 'rename',
      reason_code: 'TARGET_EXISTS',
      updated_at: '2026-01-01T00:00:00Z',
    },
    {
      copy_id: 'c-2',
      work_code: 'RJ00000002',
      rel_path: 'docs',
      step: 'metadata_refresh',
      reason_code: 'METADATA_MISSING',
      updated_at: '2026-01-01T00:00:00Z',
    },
  ]

  it('switches to the attention lens, ignores one copy without confirm and bulk-ignores with confirm', async () => {
    const ignoreIntakeCopy = vi.fn().mockResolvedValue(undefined)
    const ignoreIntakeState = vi.fn().mockResolvedValue({ ignored: 1 })
    const { wrapper } = await mountOverview({
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 2,
        attention: 2,
        items: attentionItems,
        run: null,
      }),
      ignoreIntakeCopy,
      ignoreIntakeState,
    })

    await selectLens(wrapper, 'attention')
    const rows = wrapper.findAll('[data-testid="intake-attention-row"]')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('albumA')
    expect(rows[0].text()).toContain('TARGET_EXISTS')

    await rows[0].get('[data-testid="intake-ignore-one"]').trigger('click')
    await flushPromises()
    expect(ignoreIntakeCopy).toHaveBeenCalledWith('lib-1', 'c-1')

    await wrapper.get('[data-testid="intake-ignore-attention"]').trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('忽略全部需注意？')
    ;(document.body.querySelector('[data-testid="intake-confirm-ignore"]') as HTMLElement).click()
    await flushPromises()
    expect(ignoreIntakeState).toHaveBeenCalledWith('lib-1', 'attention')
  })

  it('opens the workset directly when it matches the last run, or loads with RECORD_REPLACED recovery', async () => {
    const { wrapper, router } = await mountOverview({
      getCurrentRecord: vi.fn().mockResolvedValue({ workset: record }),
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 1,
        items: [attentionItems[0]],
        run: {
          result: 'succeeded',
          step: 'rename',
          phase: null,
          done: 1,
          total: 1,
          passed: 0,
          attention: 1,
          deferred: 0,
          reason_code: null,
          started_at: '2026-01-01T00:00:00Z',
          finished_at: '2026-01-01T00:01:00Z',
          workset_id: 'ws-1',
        },
      }),
    })

    await selectLens(wrapper, 'attention')
    await wrapper.get('[data-testid="intake-open-workset"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('rename')
    wrapper.unmount()

    const loadIntakeWorkset = vi.fn()
      .mockRejectedValueOnce(new ApiError(409, 'RECORD_REPLACED', 'replaced'))
      .mockResolvedValueOnce({
        workset: { ...record, workset_id: 'ws-3' },
        created: true,
        recorded: 1,
        skipped: [],
      })
    let renameReads = 0
    const getCurrentRecord = vi.fn().mockImplementation(async (_id: string, op: string) => {
      if (op === 'rename') {
        renameReads += 1
        return {
          workset: renameReads === 1
            ? record
            : { ...record, workset_id: 'ws-2' },
        }
      }
      return { workset: record }
    })

    const second = await mountOverview({
      getCurrentRecord,
      loadIntakeWorkset,
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 1,
        items: [attentionItems[1]],
        run: {
          result: 'succeeded',
          step: 'metadata_refresh',
          phase: null,
          done: 1,
          total: 1,
          passed: 0,
          attention: 1,
          deferred: 0,
          reason_code: null,
          started_at: '2026-01-01T00:00:00Z',
          finished_at: '2026-01-01T00:01:00Z',
          workset_id: 'ws-old',
        },
      }),
    })

    await selectLens(second.wrapper, 'attention')
    await second.wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
    await flushPromises()
    ;(document.body.querySelector('[data-testid="intake-confirm-load"]') as HTMLElement).click()
    await flushPromises()

    expect(document.body.querySelector('[data-testid="intake-load-error"]')?.textContent).toContain('已被替换')
    ;(document.body.querySelector('[data-testid="intake-confirm-load"]') as HTMLElement).click()
    await flushPromises()
    expect(loadIntakeWorkset).toHaveBeenLastCalledWith('lib-1', 'ws-2', expect.any(String))
    expect(second.router.currentRoute.value.name).toBe('metadata-refresh')
  })

  it('keeps intake_page in the URL when navigating attention pages and clamps out-of-range pages', async () => {
    const getIntakeLedger = vi.fn()
      .mockResolvedValueOnce({
        pending: 0,
        attention: 25,
        items: attentionItems,
        run: null,
      })
      .mockResolvedValue({
        pending: 0,
        attention: 5,
        items: [attentionItems[0]],
        run: null,
      })

    const { wrapper, router } = await mountOverview(
      { getIntakeLedger },
      '/worksets/lib-1?intake_page=2',
      true,
    )
    expect(wrapper.find('[data-testid="intake-attention-panel"]').exists()).toBe(true)
    expect(getIntakeLedger).toHaveBeenCalledWith('lib-1', { limit: 20, page: 2 }, expect.anything())

    await wrapper.get('[data-testid="intake-prev"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.intake_page).toBeUndefined()
  })

  it('toggles intake switches in the control cabin drawer and leaves library properties to the edit dialog', async () => {
    const updateLibrary = vi.fn().mockImplementation(async (_id: string, input: Record<string, unknown>) => ({
      ...library,
      ...input,
    }))
    const { wrapper } = await mountOverview({
      updateLibrary,
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 3,
        attention: 0,
        items: [],
        run: null,
      }),
    })

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()

    ;(document.body.querySelector('[data-testid="cabin-intake-metadata"]') as HTMLInputElement).click()
    await flushPromises()
    expect(updateLibrary).toHaveBeenCalledWith('lib-1', { intake_metadata_refresh: true })
    ;(document.body.querySelector('[data-testid="cabin-auto-scan"]') as HTMLInputElement).click()
    await flushPromises()
    expect(updateLibrary).toHaveBeenLastCalledWith('lib-1', { auto_scan: false })

    expect(document.body.querySelector('[data-testid="cabin-library-ssd"]')).toBeNull()
    ;(document.body.querySelector('[data-testid="cabin-edit-library"]') as HTMLButtonElement).click()
    await flushPromises()
    expect(document.body.querySelector('[data-testid="library-ssd"]')).not.toBeNull()
  })

  it('locks intake switches in the cabin before the first successful scan', async () => {
    const { wrapper } = await mountOverview({
      listLibraries: vi.fn().mockResolvedValue([
        { ...library, last_scan_status: '' },
      ]),
    })

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()

    expect(document.body.querySelector('[data-testid="intake-locked-note"]')?.textContent).toContain('从未扫描')
    expect((document.body.querySelector('[data-testid="cabin-intake-metadata"]') as HTMLInputElement).disabled).toBe(true)
    expect((document.body.querySelector('[data-testid="cabin-intake-rename"]') as HTMLInputElement).disabled).toBe(true)
    expect((document.body.querySelector('[data-testid="cabin-auto-scan"]') as HTMLInputElement).disabled).toBe(false)
  })
  it.each([
    [
      'needs a scan first',
      { last_scan_status: '' },
      null,
      '需先扫描',
    ],
    [
      'every switch off',
      { auto_scan: false },
      null,
      '未开启',
    ],
    [
      'only automatic scans on',
      {},
      null,
      '已开启',
    ],
    [
      'a switch on',
      { intake_rename: true },
      null,
      '已开启',
    ],
    [
      'a run in progress',
      { intake_rename: true },
      'running',
      '运行中',
    ],
  ] as const)('shows the real pipeline state: %s', async (_name, patch, result, text) => {
    const run = result && {
      result,
      reason_code: null,
      workset_id: 'ws-1',
      step: 'rename',
      phase: 'planning',
      done: 0,
      total: 1,
      passed: 0,
      attention: 0,
      deferred: 0,
      started_at: '2026-02-01T00:00:00Z',
      finished_at: null,
    }
    const { wrapper } = await mountOverview({
      listLibraries: vi.fn().mockResolvedValue([
        {
          ...library,
          ...patch,
        },
      ]),
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: run || null,
      }),
    })
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(document.body.querySelector('[data-testid="pipeline-status"]')?.textContent).toBe(text)
  })

  it('names the pipeline 识别, 重命名, 转换 and spells each switch out as 开/关', async () => {
    const { wrapper } = await mountOverview({
      listLibraries: vi.fn().mockResolvedValue([
        { ...library, intake_rename: true, last_scan_at: '2026-12-11T05:09:00Z' },
      ]),
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: {
          result: 'succeeded',
          reason_code: null,
          workset_id: 'ws-1',
          step: 'rename',
          phase: null,
          done: 1,
          total: 1,
          passed: 2,
          attention: 0,
          deferred: 0,
          started_at: '2026-12-11T05:09:00Z',
          finished_at: '2026-12-11T05:09:30Z',
        },
      }),
    })
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    const cabin = document.body.querySelector('[data-testid="library-control-cabin"]') as HTMLElement
    expect(cabin.classList.contains('p-4')).toBe(true)
    expect(cabin.textContent).toContain('上次扫描')
    expect(cabin.textContent).toMatch(/\d{4}-\d{2}-\d{2} \d{2}:\d{2}/)
    expect(cabin.textContent).toContain('目录')
    expect(cabin.textContent).toContain('上次通过')
    expect(cabin.textContent).toContain('AUTOMATION')
    expect(cabin.querySelector('[data-testid="intake-last-run"]')).toBeNull()
    const labels = [
      ...cabin.querySelectorAll('label.switch'),
    ].map(row => row.textContent?.replace(/\s+/g, ''))
    expect(labels.slice(0, 3)).toEqual(['扫描开', '识别关', '重命名开'])
    expect(cabin.textContent).toMatch(/识别[\s\S]*重命名[\s\S]*转换\s*后续/)
    for (const old of [
      'ON SCAN',
      'ARMED',
      'ATTN',
      'PEND',
      '刮削',
      '目录重命名',
      '音频转换',
    ])
      expect(cabin.textContent).not.toContain(old)
    const input = cabin.querySelector('[data-testid="cabin-intake-rename"]') as HTMLInputElement
    expect(input.getAttribute('role')).toBe('switch')
    expect(input.closest('label')?.classList.contains('min-h-11')).toBe(true)
  })

  it('hides the ignore-all buttons when there is nothing to ignore', async () => {
    const { wrapper } = await mountOverview({
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: null,
      }),
    })
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(document.body.querySelector('[data-testid="intake-ignore-pending"]')).toBeNull()
    await selectLens(wrapper, 'attention')
    expect(wrapper.find('[data-testid="intake-ignore-attention"]').exists()).toBe(false)
  })

  it('shows one sentence and one action for an empty 入库需注意 lens, without search or table header', async () => {
    const { wrapper } = await mountOverview({
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: null,
      }),
    })
    await selectLens(wrapper, 'attention')
    expect(wrapper.get('[data-testid="intake-no-attention"]').text()).toContain('没有需要注意的文件夹')
    expect(wrapper.find('[data-testid="dir-search"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('停下步骤与原因')
    expect(wrapper.text()).not.toContain('台账')
    await wrapper.get('[data-testid="intake-show-all"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="dir-list"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="overview-search-toggle"]').exists()).toBe(true)
    await wrapper.get('[data-testid="overview-search-toggle"]').trigger('click')
    expect(wrapper.find('[data-testid="dir-search"]').exists()).toBe(true)
  })

  it('sends an empty 当前工作集 lens back to the folder list to pick folders', async () => {
    const { wrapper } = await mountOverview()
    await selectLens(wrapper, 'batch')
    expect(wrapper.get('[data-testid="empty-batch"]').text()).toContain('当前工作集还没有文件夹')
    expect(wrapper.find('[data-testid="batch-lens-bar"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="dir-search"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('批次')
    await wrapper.get('[data-testid="empty-batch-pick"]').trigger('click')
    expect(wrapper.find('[data-testid="dir-list"]').exists()).toBe(true)
  })

  it('names the workset tasks in pipeline order on the 当前工作集 lens', async () => {
    const { wrapper } = await mountOverview({
      getCurrentRecord: vi.fn().mockResolvedValue({ workset: record }),
    })
    await selectLens(wrapper, 'batch')
    expect(wrapper.get('[data-testid="batch-lens-bar"]').findAll('a').map(link => link.text()))
      .toEqual(['识别', '重命名', '转换'])
  })

  it('keeps the library path out of the breadcrumb, and the search input at the phone input size', async () => {
    const { wrapper } = await mountOverview()
    // The path is shown by the cabin only; no tier repeats it in its header.
    expect(wrapper.text()).not.toContain('/music')
    await wrapper.get('[data-testid="overview-search-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="dir-search"]').classes()).toContain('text-[length:var(--input-font)]!')
  })

  it('edits and deletes the library through the shared dialog, not an inline form', async () => {
    const updateLibrary = vi.fn().mockImplementation(async (_id: string, input: Record<string, unknown>) => ({
      ...library,
      ...input,
    }))
    const deleteLibrary = vi.fn().mockResolvedValue(undefined)
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const { wrapper, router } = await mountOverview({ updateLibrary, deleteLibrary })
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(document.body.querySelector('[data-testid="cabin-library-name"]')).toBeNull()
    expect(document.body.querySelector('[data-testid="cabin-delete-library"]')).toBeNull()

    ;(document.body.querySelector('[data-testid="cabin-edit-library"]') as HTMLElement).click()
    await flushPromises()
    const name = document.body.querySelector('#library-name') as HTMLInputElement
    expect(name.value).toBe('Archive')
    name.value = 'Renamed'
    name.dispatchEvent(new Event('input'))
    ;(name.closest('form') as HTMLFormElement).dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(updateLibrary).toHaveBeenCalledWith('lib-1', { name: 'Renamed' })

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    ;(document.body.querySelector('[data-testid="cabin-edit-library"]') as HTMLElement).click()
    await flushPromises()
    const remove = [
      ...document.body.querySelectorAll('button'),
    ].find(button => button.textContent?.includes('删除媒体库')) as HTMLElement
    remove.click()
    await flushPromises()
    expect(deleteLibrary).toHaveBeenCalledWith('lib-1')
    expect(router.currentRoute.value.name).toBe('worksets')
  })

  it('hosts MemberFileSidebar in the dossier sheet when overview-files opens and restores the control cabin on return', async () => {
    const getMemberTree = vi.fn().mockResolvedValue({
      dir_id: 'dir-albumA',
      member_path: 'albumA',
      rj: null,
      tree: {
        name: 'albumA',
        path: '/music/albumA',
        rel_path: '',
        type: 'dir',
        format: '',
        bitrate: null,
        children: [
          {
            name: '01.flac',
            path: '/music/albumA/01.flac',
            rel_path: '01.flac',
            type: 'file',
            format: 'flac',
            bitrate: 900000,
            size: 1024,
          },
        ],
      },
    })
    const { wrapper, router } = await mountOverview({ getMemberTree })

    // On overview, open-cabin opens the control cabin drawer.
    expect(wrapper.find('[data-testid="open-cabin"]').exists()).toBe(true)

    // Navigate to overview-files (child route stub emits openSidebar).
    await router.push({
      name: 'overview-files',
      params: { libraryId: 'lib-1', dirId: 'dir-albumA' },
    })
    await flushPromises()

    expect(wrapper.find('[data-testid="overview-files-stub"]').exists()).toBe(true)
    // Trigger the openSidebar event emitted by the child view into OverviewPage's drawer.
    const child = wrapper.findComponent({ name: 'OverviewFilesStub' })
    child.vm.$emit('openSidebar')
    await flushPromises()

    expect(document.body.querySelector('[data-testid="member-file-sidebar"]')).not.toBeNull()
    expect(document.body.querySelector('[data-testid="inventory-files"]')?.textContent?.trim()).toBe('1')
    expect(document.body.querySelector('[data-testid="library-control-cabin"]')).toBeNull()

    // Returning to overview closes the dossier sheet and restores the control cabin.
    await router.push({
      name: 'workbench-overview',
      params: { libraryId: 'lib-1' },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="overview-files-stub"]').exists()).toBe(false)
    expect(document.body.querySelector('[data-testid="member-file-sidebar"]')).toBeNull()
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(document.body.querySelector('[data-testid="library-control-cabin"]')).not.toBeNull()
  })

  it('restores BatchPlanBar when resizing from narrow with inline cabin open to wide tier', async () => {
    let width = 420
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => width)
    const observers: Array<() => void> = []
    vi.stubGlobal('ResizeObserver', class {
      constructor(cb: ResizeObserverCallback) {
        observers.push(() => cb([], this as unknown as ResizeObserver))
      }

      observe() {}
      unobserve() {}
      disconnect() {}
    })

    const { wrapper } = await mountOverview()
    ui().toggleDir('albumA', dirs)
    await flushPromises()
    expect(wrapper.find('[data-testid="enter-conversion"]').exists()).toBe(true)

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="enter-conversion"]').exists()).toBe(false)

    width = 1400
    for (const notify of observers)
      notify()
    await nextTick()
    await flushPromises()
    expect(wrapper.find('[data-testid="enter-conversion"]').exists()).toBe(true)
  })

  it('navigates back from overview-files when selecting a lens inside the fullscreen Index', async () => {
    const { wrapper, router } = await mountOverview({
      getIntakeLedger: vi.fn().mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: null,
      }),
    })
    await router.push({
      name: 'overview-files',
      params: { libraryId: 'lib-1', dirId: 'dir-albumA' },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="overview-files-stub"]').exists()).toBe(true)

    await selectLens(wrapper, 'attention')
    expect(router.currentRoute.value.name).toBe('workbench-overview')
    expect(wrapper.find('[data-testid="overview-files-stub"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="intake-no-attention"]').exists()).toBe(true)
  })

  it('clears query and closes narrow search bar when tapping header search toggle again', async () => {
    const { wrapper } = await mountOverview()
    await wrapper.get('[data-testid="overview-search-toggle"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="dir-search"]').setValue('albumA')
    expect(wrapper.get('[data-testid="dir-list"]').text()).toContain('共 1 个文件夹')

    await wrapper.get('[data-testid="overview-search-toggle"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="dir-search"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="dir-list"]').text()).toContain('共 2 个文件夹')
  })

  it('mounts media-facts-status only once when narrow inline cabin is active', async () => {
    const { wrapper } = await mountOverview()
    useMediaFactsStore().status = {
      state: 'running',
      libraries: [
        { library_id: 'lib-1', pending: 5, unmeasurable: 0 },
      ],
    }
    await flushPromises()
    expect(wrapper.findAll('[data-testid="media-facts-status"]')).toHaveLength(1)

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="media-facts-status"]')).toHaveLength(1)
    expect(wrapper.get('[data-testid="library-control-cabin"]').text()).toContain('媒体事实 · 测量中 · 剩 5')
  })
})

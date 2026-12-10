import type { IntakeLedger, IntakeRun, Library } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { installAddressHygiene } from '@/app/route-params'
import { apiClientKey, ApiError } from '@/lib/api/client'
import { queryKeys } from '@/queries/query-keys'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import IntakeCard from './IntakeCard.vue'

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
}

function item(n: number, over: Partial<IntakeLedger['items'][number]> = {}): IntakeLedger['items'][number] {
  return {
    copy_id: `c-${n}`,
    work_code: `RJ0000000${n}`,
    rel_path: `RJ0000000${n} album`,
    step: 'rename',
    reason_code: 'TARGET_EXISTS',
    updated_at: '2026-01-01T00:00:00Z',
    ...over,
  }
}

async function mountCard(ledger: IntakeLedger, lib: Library = library, overrides: object = {}, start = '/', guarded = false) {
  const api = apiStub({
    getIntakeLedger: vi.fn().mockResolvedValue(ledger),
    ...overrides,
  } as never)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      '/',
      '/worksets/:libraryId/rename',
      '/worksets/:libraryId/metadata',
      '/worksets/:libraryId',
    ].map((path, i) => ({
      path,
      name: [
        'home',
        'rename',
        'metadata-refresh',
        'workbench-overview',
      ][i],
      component: { template: '<div />' },
    })),
  })
  // The production address guard strips every query key a route does not declare.
  if (guarded)
    installAddressHygiene(router)
  await router.push(start)
  const queryPlugin = installTestQueryPlugin()
  const wrapper = mount(IntakeCard, {
    props: { library: lib },
    attachTo: document.body,
    global: {
      plugins: [
        router,
        createPinia(),
        queryPlugin,
      ],
      provide: { [apiClientKey as symbol]: api },
    },
  })
  await flushPromises()
  return {
    wrapper,
    api,
    router,
    queryClient: queryPlugin[1].queryClient,
  }
}

async function expand(wrapper: Awaited<ReturnType<typeof mountCard>>['wrapper']) {
  await wrapper.get('[data-testid="intake-toggle"]').trigger('click')
}

afterEach(() => document.body.replaceChildren())
enableAutoUnmount(afterEach)

describe('intake card', () => {
  it('is hidden with no ledger rows and both switches off', async () => {
    const { wrapper, api } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: null,
    })
    expect(api.getIntakeLedger).toHaveBeenCalledWith('lib-1', { limit: 20, page: 1 }, expect.anything())
    expect(wrapper.find('[data-testid="intake-card"]').exists()).toBe(false)
  })

  it('shows with a switch on even when the ledger is empty', async () => {
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: null,
    }, { ...library, intake_rename: true })
    expect(wrapper.get('[data-testid="intake-counts"]').text()).toBe('待处理 0 · 需注意 0')
    expect(wrapper.find('[data-testid="intake-attention-row"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="intake-ignore-attention"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="intake-ignore-pending"]').attributes('disabled')).toBeDefined()
  })

  it('shows with ledger rows while the switches are off, listing attention copies', async () => {
    const { wrapper } = await mountCard({
      pending: 2,
      attention: 2,
      items: [
        item(1),
        item(2, { step: null, reason_code: null }),
      ],
      run: null,
    })
    expect(wrapper.get('[data-testid="intake-counts"]').text()).toBe('待处理 2 · 需注意 2')
    expect(wrapper.find('[data-testid="intake-attention-row"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="intake-ignore-attention"]').exists()).toBe(true)
    await expand(wrapper)
    const rows = wrapper.findAll('[data-testid="intake-attention-row"]')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('RJ00000001 album')
    expect(rows[0].text()).toContain('重命名')
    expect(rows[0].text()).toContain('TARGET_EXISTS')
    expect(rows[1].text()).not.toContain('TARGET_EXISTS')
  })

  it('ignores one copy without asking', async () => {
    const { wrapper, api } = await mountCard({
      pending: 0,
      attention: 1,
      items: [
        item(1),
      ],
      run: null,
    })
    await expand(wrapper)
    await wrapper.get('[data-testid="intake-ignore-one"]').trigger('click')
    await flushPromises()
    expect(api.ignoreIntakeCopy).toHaveBeenCalledWith('lib-1', 'c-1')
    // The card refetches the ledger afterwards.
    expect(api.getIntakeLedger).toHaveBeenCalledTimes(2)
  })

  it.each([
    ['intake-ignore-attention', 'attention'],
    ['intake-ignore-pending', 'pending'],
  ] as const)('confirms before %s ignores a whole state', async (button, state) => {
    const { wrapper, api } = await mountCard({
      pending: 3,
      attention: 1,
      items: [
        item(1),
      ],
      run: null,
    })
    await wrapper.get(`[data-testid="${button}"]`).trigger('click')
    await flushPromises()
    expect(api.ignoreIntakeState).not.toHaveBeenCalled()

    ;(document.body.querySelector('[data-testid="intake-confirm-ignore"]') as HTMLElement).click()
    await flushPromises()
    expect(api.ignoreIntakeState).toHaveBeenCalledWith('lib-1', state)
  })

  it('pages the attention list', async () => {
    const getIntakeLedger = vi.fn(async (_id: string, page: { page: number }) => ({
      pending: 0,
      attention: 21,
      items: [
        item(page.page),
      ],
    }))
    const { wrapper, router } = await mountCard({
      pending: 0,
      attention: 21,
      items: [],
      run: null,
    }, library, { getIntakeLedger })
    await expand(wrapper)
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('1 / 2')
    expect(wrapper.get('[data-testid="intake-prev"]').attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="intake-next"]').trigger('click')
    await flushPromises()
    expect(getIntakeLedger).toHaveBeenLastCalledWith('lib-1', { limit: 20, page: 2 }, expect.anything())
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('2 / 2')
    expect(wrapper.get('[data-testid="intake-next"]').attributes('disabled')).toBeDefined()
    expect(router.currentRoute.value.query.intake_page).toBe('2')

    await wrapper.get('[data-testid="intake-prev"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.intake_page).toBeUndefined()
  })

  it('opens on the page named by the address, expanded, and corrects one past the end', async () => {
    const getIntakeLedger = vi.fn(async (_id: string, page: { page: number }) => ({
      pending: 0,
      attention: 21,
      items: [
        item(page.page),
      ],
    }))
    const { wrapper, router } = await mountCard({
      pending: 0,
      attention: 21,
      items: [],
      run: null,
    }, library, { getIntakeLedger }, '/?intake_page=2&keep=1')
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('2 / 2')
    expect(getIntakeLedger).toHaveBeenCalledWith('lib-1', { limit: 20, page: 2 }, expect.anything())

    await router.replace({
      query: { intake_page: '9', keep: '1' },
    })
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ intake_page: '2', keep: '1' })
  })

  it('keeps the intake page through the production address guard, deep link and paging', async () => {
    const getIntakeLedger = vi.fn(async (_id: string, page: { page: number }) => ({
      pending: 0,
      attention: 61,
      items: [
        item(page.page),
      ],
    }))
    const start = '/worksets/lib-1?intake_page=2&bogus=1'
    const { wrapper, router } = await mountCard({
      pending: 0,
      attention: 61,
      items: [],
      run: null,
    }, library, { getIntakeLedger }, start, true)
    // The guard drops the stray key but the deep link's page survives.
    expect(router.currentRoute.value.query).toEqual({ intake_page: '2' })
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('2 / 4')

    await wrapper.get('[data-testid="intake-next"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ intake_page: '3' })
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('3 / 4')

    await router.replace({
      query: { intake_page: 'abc' },
    })
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({})
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('1 / 4')
  })

  it('collapses the attention list by default and toggles it, keeping counts and actions', async () => {
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 1,
      items: [
        item(1),
      ],
      run: null,
    })
    expect(wrapper.find('[data-testid="intake-attention-list"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="intake-counts"]').text()).toContain('需注意 1')
    await expand(wrapper)
    expect(wrapper.find('[data-testid="intake-attention-list"]').exists()).toBe(true)
    await expand(wrapper)
    expect(wrapper.find('[data-testid="intake-attention-list"]').exists()).toBe(false)
  })

  it('stays hidden for a stored run summary alone', async () => {
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: run({ result: 'succeeded', phase: null, finished_at: '2026-01-01T00:00:01Z' }),
    })
    expect(wrapper.find('[data-testid="intake-card"]').exists()).toBe(false)
  })

  const run = (over: Partial<IntakeRun>): IntakeRun => ({
    result: 'running',
    reason_code: null,
    workset_id: 'ws-1234567890abc',
    step: 'metadata_refresh',
    phase: 'executing',
    done: 3,
    total: 10,
    passed: 0,
    attention: 0,
    deferred: 0,
    started_at: '2026-01-01T00:00:00Z',
    finished_at: null,
    ...over,
  })

  it('shows the running step and progress, and polls the ledger while it runs', async () => {
    vi.useFakeTimers()
    try {
      const getIntakeLedger = vi.fn().mockResolvedValue({
        pending: 3,
        attention: 0,
        items: [],
        run: run({}),
      })
      const { wrapper } = await mountCard({
        pending: 3,
        attention: 0,
        items: [],
        run: null,
      }, library, { getIntakeLedger })
      expect(wrapper.get('[data-testid="intake-running"]').text()).toBe('入库整理进行中 · 刮削 · 执行 3/10')
      expect(wrapper.find('[data-testid="intake-last-run"]').exists()).toBe(false)
      const before = getIntakeLedger.mock.calls.length
      await vi.advanceTimersByTimeAsync(3200)
      expect(getIntakeLedger.mock.calls.length).toBeGreaterThan(before)

      getIntakeLedger.mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: run({
          result: 'succeeded',
          phase: null,
          passed: 3,
          finished_at: '2026-01-01T00:05:00Z',
        }),
      })
      await vi.advanceTimersByTimeAsync(1600)
      expect(wrapper.find('[data-testid="intake-running"]').exists()).toBe(false)
      const settled = getIntakeLedger.mock.calls.length
      await vi.advanceTimersByTimeAsync(5000)
      expect(getIntakeLedger.mock.calls.length).toBe(settled)
    }
    finally {
      vi.useRealTimers()
    }
  })

  it('refreshes path and works caches when it sees the run finish', async () => {
    vi.useFakeTimers()
    try {
      const getIntakeLedger = vi.fn().mockResolvedValue({
        pending: 1,
        attention: 0,
        items: [],
        run: run({}),
      })
      const { queryClient } = await mountCard({
        pending: 1,
        attention: 0,
        items: [],
        run: null,
      }, library, { getIntakeLedger })
      const keys = [
        queryKeys.libraries.dirs('lib-1'),
        queryKeys.works.content('RJ01'),
      ]
      for (const key of keys) queryClient.setQueryData(key, { marker: 'stale' })
      await vi.advanceTimersByTimeAsync(1600)
      expect(queryClient.getQueryData(keys[0])).toBeDefined() // still running

      getIntakeLedger.mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: run({
          result: 'succeeded',
          phase: null,
          passed: 1,
          finished_at: '2026-01-01T00:05:00Z',
        }),
      })
      await vi.advanceTimersByTimeAsync(1600)
      for (const key of keys) expect(queryClient.getQueryData(key)).toBeUndefined()
    }
    finally {
      vi.useRealTimers()
    }
  })

  it('shows the latest run summary with its result, reason and workset', async () => {
    const { wrapper } = await mountCard({
      pending: 1,
      attention: 0,
      items: [],
      run: run({
        result: 'refused',
        reason_code: 'RECORD_COVERS_PENDING',
        phase: null,
        finished_at: '2026-01-01T00:00:01Z',
      }),
    })
    const text = wrapper.get('[data-testid="intake-last-run"]').text()
    expect(text).toContain('已拒绝')
    expect(text).toContain('当前工作集仍有封面在下载')
    expect(text).toContain('ws-123456789')
    expect(wrapper.find('[data-testid="intake-running"]').exists()).toBe(false)
  })

  it('shows the settled counts of a succeeded run', async () => {
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: run({
        result: 'succeeded',
        phase: null,
        passed: 2,
        attention: 1,
        deferred: 0,
        finished_at: '2026-01-01T00:00:01Z',
      }),
    }, { ...library, intake_rename: true })
    expect(wrapper.get('[data-testid="intake-last-run"]').text()).toContain('通过 2 · 需注意 1 · 待重试 0')
  })

  describe('workset hand-off', () => {
    const settled = (over: Partial<IntakeRun> = {}) => run({
      result: 'succeeded',
      phase: null,
      workset_id: 'ws-run',
      finished_at: '2026-01-01T00:00:01Z',
      ...over,
    })
    const ledgerOf = (attention: number, runValue: IntakeRun | null) => ({
      pending: 0,
      attention,
      items: attention > 0
        ? [
            item(1),
          ]
        : [],
      run: runValue,
    })
    const current = (id: string | null) => ({
      getCurrentRecord: vi.fn().mockResolvedValue({
        workset: id
          ? { workset_id: id }
          : null,
      }),
    })
    const shown = (wrapper: Awaited<ReturnType<typeof mountCard>>['wrapper']) => [
      wrapper.find('[data-testid="intake-open-workset"]').exists(),
      wrapper.find('[data-testid="intake-load-workset"]').exists(),
    ]

    it('offers to open the workset while it is the one the last run built', async () => {
      const { wrapper, router } = await mountCard(ledgerOf(1, settled()), library, current('ws-run'))
      expect(shown(wrapper)).toEqual([true, false])
      await wrapper.get('[data-testid="intake-open-workset"]').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.name).toBe('rename')
      expect(router.currentRoute.value.params.libraryId).toBe('lib-1')
    })

    it('opens the metadata page for a copy that stopped at the metadata step', async () => {
      const { wrapper, router } = await mountCard({
        ...ledgerOf(1, settled()),
        items: [
          item(1, { step: 'metadata_refresh' }),
        ],
      }, library, current('ws-run'))
      await wrapper.get('[data-testid="intake-open-workset"]').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.name).toBe('metadata-refresh')
    })

    it.each([
      ['another workset is current', 'ws-other'],
      ['no workset is current', null],
    ])('offers to load the attention copies when %s', async (_name, id) => {
      const { wrapper } = await mountCard(ledgerOf(2, settled()), library, current(id))
      expect(shown(wrapper)).toEqual([false, true])
    })

    it('offers neither without attention copies and another current workset', async () => {
      const { wrapper } = await mountCard(ledgerOf(0, settled()), library, current('ws-other'))
      expect(shown(wrapper)).toEqual([false, false])
    })

    it('offers to load when the library has no run yet', async () => {
      const { wrapper } = await mountCard(ledgerOf(1, null), library, current('ws-other'))
      expect(shown(wrapper)).toEqual([false, true])
    })

    it('does not allow loading while a run is in progress', async () => {
      const { wrapper } = await mountCard(ledgerOf(1, run({})), library, current(null))
      expect(wrapper.get('[data-testid="intake-load-workset"]').attributes('disabled')).toBeDefined()
    })

    it('confirms before replacing, then loads all attention copies and opens the workbench', async () => {
      const loadIntakeWorkset = vi.fn().mockResolvedValue({
        workset: { workset_id: 'ws-new' },
        created: true,
        recorded: 5,
        skipped: [],
      })
      const { wrapper, api, router } = await mountCard(
        ledgerOf(5, settled()),
        library,
        {
          ...current('ws-other'),
          loadIntakeWorkset,
        },
      )
      await wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
      await flushPromises()
      expect(loadIntakeWorkset).not.toHaveBeenCalled()
      const text = document.body.textContent ?? ''
      expect(text).toContain('替换当前工作集')
      expect(text).toContain('草稿')

      ;(document.body.querySelector('[data-testid="intake-confirm-load"]') as HTMLElement).click()
      await flushPromises()
      expect(api.loadIntakeWorkset).toHaveBeenCalledWith('lib-1', 'ws-other', expect.any(String))
      expect(router.currentRoute.value.name).toBe('rename')
    })

    it('sends the workset pinned when the dialog opened, and after RECORD_REPLACED only on a new confirmation', async () => {
      let id = 'ws-seen'
      const getCurrentRecord = vi.fn(async () => ({
        workset: { workset_id: id },
      }))
      const loadIntakeWorkset = vi.fn()
        .mockRejectedValueOnce(new ApiError(409, 'RECORD_REPLACED', 'replaced'))
        .mockResolvedValue({
          workset: { workset_id: 'ws-new' },
          created: true,
          recorded: 1,
          skipped: [],
        })
      const { wrapper, router, queryClient } = await mountCard(ledgerOf(1, null), library, { getCurrentRecord, loadIntakeWorkset })
      await wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
      await flushPromises()
      // A newer workset lands after the dialog opened.
      id = 'ws-newer'
      await queryClient.invalidateQueries({
        queryKey: queryKeys.worksets.currentPrefix('lib-1'),
      })
      await flushPromises()
      ;(document.body.querySelector('[data-testid="intake-confirm-load"]') as HTMLElement).click()
      await flushPromises()
      expect(loadIntakeWorkset).toHaveBeenCalledTimes(1)
      expect(loadIntakeWorkset).toHaveBeenLastCalledWith('lib-1', 'ws-seen', expect.any(String))
      expect(document.body.querySelector('[data-testid="intake-load-error"]')?.textContent).toContain('已被替换')
      expect(router.currentRoute.value.name).toBe('home')

      ;(document.body.querySelector('[data-testid="intake-confirm-load"]') as HTMLElement).click()
      await flushPromises()
      expect(loadIntakeWorkset).toHaveBeenCalledTimes(2)
      expect(loadIntakeWorkset).toHaveBeenLastCalledWith('lib-1', 'ws-newer', expect.any(String))
    })

    it('keeps a reopened dialog\'s pin and message when an earlier opening\'s RECORD_REPLACED refresh lands late', async () => {
      let release: (id: string) => void = () => {}
      let reads = 0
      const getCurrentRecord = vi.fn(() => {
        reads += 1
        if (reads < 2) {
          return Promise.resolve({
            workset: { workset_id: 'ws-seen' },
          })
        }
        return new Promise((resolve) => {
          release = id => resolve({
            workset: { workset_id: id },
          })
        })
      })
      const loadIntakeWorkset = vi.fn()
        .mockRejectedValueOnce(new ApiError(409, 'RECORD_REPLACED', 'replaced'))
        .mockResolvedValue({
          workset: { workset_id: 'ws-new' },
          created: true,
          recorded: 1,
          skipped: [],
        })
      const { wrapper } = await mountCard(ledgerOf(1, null), library, { getCurrentRecord, loadIntakeWorkset })
      const click = (selector: string) => (document.body.querySelector(selector) as HTMLElement).click()

      await wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
      await flushPromises()
      click('[data-testid="intake-confirm-load"]')
      await flushPromises() // rejected; the refresh of the current record is now pending
      expect(document.body.querySelector('[data-testid="intake-load-error"]')?.textContent).toContain('已被替换')

      // Close and reopen while the earlier opening's refresh is still running.
      ;(document.body.querySelector('[data-testid="intake-confirm-load"]')!.previousElementSibling as HTMLElement).click()
      await flushPromises()
      await wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
      await flushPromises()
      release('ws-newer')
      await flushPromises()

      expect(document.body.querySelector('[data-testid="intake-load-error"]')).toBeNull()
      click('[data-testid="intake-confirm-load"]')
      await flushPromises()
      expect(loadIntakeWorkset).toHaveBeenCalledTimes(2)
      // The reopened dialog confirmed the workset it showed, not the late result.
      expect(loadIntakeWorkset).toHaveBeenLastCalledWith('lib-1', 'ws-seen', expect.any(String))
    })

    it('stays on the card without a request when the confirmation is canceled', async () => {
      const { wrapper, api } = await mountCard(ledgerOf(1, null), library, current(null))
      await wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
      await flushPromises()
      ;(document.body.querySelector('[data-testid="intake-confirm-load"]')!.previousElementSibling as HTMLElement).click()
      await flushPromises()
      expect(api.loadIntakeWorkset).not.toHaveBeenCalled()
      expect(document.body.querySelector('[data-testid="intake-confirm-load"]')).toBeNull()
    })

    it.each([
      ['RECORD_BUSY', 409, '正在规划或执行'],
      ['RECORD_REPLACED', 409, '已被替换'],
      ['TOO_MANY_CANDIDATES', 400, '超过工作集成员上限'],
    ])('shows %s in the confirmation and does not navigate', async (code, status, wording) => {
      const loadIntakeWorkset = vi.fn().mockRejectedValue(new ApiError(status, code, 'server words'))
      const { wrapper, router } = await mountCard(
        ledgerOf(1, null),
        library,
        {
          ...current('ws-other'),
          loadIntakeWorkset,
        },
      )
      await wrapper.get('[data-testid="intake-load-workset"]').trigger('click')
      await flushPromises()
      ;(document.body.querySelector('[data-testid="intake-confirm-load"]') as HTMLElement).click()
      await flushPromises()
      expect(document.body.querySelector('[data-testid="intake-load-error"]')?.textContent).toContain(wording)
      expect(router.currentRoute.value.name).toBe('home')
    })
  })
})

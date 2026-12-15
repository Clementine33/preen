import type { IntakeRun, Library } from '@/lib/api/types'
import { QueryObserver, useQueryClient } from '@tanstack/vue-query'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiClientKey } from '@/lib/api/client'
import { intakeQueryOptions } from '@/queries/libraries'
import { queryKeys } from '@/queries/query-keys'
import { useTaskToastStore } from '@/stores/task-toast'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import { INTAKE_WATCH_POLL_MS, INTAKE_WATCH_START_GRACE_MS, intakeRunNotice, useIntakeRunWatch } from './use-intake-run-watch'
import { refreshScanListings } from './use-library-scan'

const library: Library = {
  id: 'lib-1',
  name: 'Archive',
  root_path: '/music',
  created_at: '',
  updated_at: '',
  last_scan_at: null,
  last_scan_status: 'completed',
  last_scan_error: '',
  intake_metadata_refresh: true,
  intake_rename: false,
  intake_enabled_at: '2026-01-01T00:00:00Z',
  storage_class: 'hdd',
  remote: false,
  auto_scan: true,
  catch_up_pending: false,
}

function run(over: Partial<IntakeRun>): IntakeRun {
  return {
    result: 'running',
    reason_code: null,
    workset_id: 'ws-1',
    step: 'metadata_refresh',
    phase: 'planning',
    done: 0,
    total: 1,
    passed: 0,
    attention: 0,
    deferred: 0,
    started_at: '2026-02-01T00:00:00Z',
    finished_at: null,
    ...over,
  }
}

function ledger(r: IntakeRun | null) {
  return {
    pending: 0,
    attention: 0,
    items: [],
    run: r,
  }
}

async function setup(getIntakeLedger: ReturnType<typeof vi.fn>) {
  const api = apiStub({ getIntakeLedger } as never)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/',
        component: {
          render: () => null,
        },
      },
    ],
  })
  await router.push('/')
  let watcher!: ReturnType<typeof useIntakeRunWatch>
  let queryClient!: ReturnType<typeof useQueryClient>
  mount(defineComponent({
    setup() {
      watcher = useIntakeRunWatch()
      queryClient = useQueryClient()
      return () => h('div')
    },
  }), {
    global: {
      plugins: [
        createPinia(),
        installTestQueryPlugin(),
        router,
      ],
      provide: { [apiClientKey as symbol]: api },
    },
  })
  return {
    watcher,
    queryClient,
    toast: useTaskToastStore(),
  }
}

describe('intake run watch', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('reports a sticky warning when the run was refused', async () => {
    const calls = [
      ledger(run({ result: 'succeeded', started_at: '2026-01-01T00:00:00Z' })),
    ]
    const getIntakeLedger = vi.fn(async () => calls.at(-1))
    const { watcher, toast } = await setup(getIntakeLedger)
    const since = await watcher.baseline(library)
    expect(since).toBe('2026-01-01T00:00:00Z')

    const watching = watcher.watch(library, since!)
    await flushPromises()
    expect(toast.current).toBeNull() // the old run is not reported
    calls.push(ledger(run({ result: 'running' })))
    await vi.advanceTimersByTimeAsync(INTAKE_WATCH_POLL_MS)
    expect(toast.current).toBeNull()
    calls.push(ledger(run({ result: 'refused', reason_code: 'RECORD_COVERS_PENDING', finished_at: '2026-02-01T00:00:01Z' })))
    await vi.advanceTimersByTimeAsync(INTAKE_WATCH_POLL_MS)
    await watching
    expect(toast.current).toMatchObject({
      title: 'Archive · 入库整理',
      tone: 'warning',
      text: expect.stringContaining('当前工作集仍有封面在下载'),
    })
  })

  it('reports a finished run, and nothing when no run ever starts', async () => {
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(run({ result: 'succeeded', passed: 2, finished_at: '2026-02-01T00:00:01Z' })))
    const { watcher, toast } = await setup(getIntakeLedger)
    await watcher.watch(library, null)
    expect(toast.current).toMatchObject({ tone: 'success', text: '入库整理完成 · 已通过 2' })

    toast.dismiss(toast.current!.id)
    getIntakeLedger.mockResolvedValue(ledger(null))
    const quiet = watcher.watch(library, null)
    await vi.advanceTimersByTimeAsync(INTAKE_WATCH_START_GRACE_MS + 2 * INTAKE_WATCH_POLL_MS)
    await quiet
    expect(toast.current).toBeNull()
  })

  it('refreshes the path, works and current-record caches when the run ends', async () => {
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(run({ result: 'succeeded', finished_at: '2026-02-01T00:00:01Z' })))
    const { watcher, queryClient } = await setup(getIntakeLedger)
    const keys = [
      queryKeys.libraries.dirs('lib-1'),
      queryKeys.libraries.memberTreesPrefix('lib-1'),
      queryKeys.works.content('RJ01'),
      queryKeys.worksets.current('lib-1', 'rename'),
    ]
    for (const key of keys) queryClient.setQueryData(key, { marker: 'stale' })
    await watcher.watch(library, null)
    await flushPromises()
    for (const key of keys) expect(queryClient.getQueryData(key)).toBeUndefined()
  })

  it.each([
    ['the same library', 'lib-1'],
    ['every library', undefined],
  ] as const)('reports once when a refresh of %s lands during its reads', async (_, refreshed) => {
    const replies: Array<(value: unknown) => void> = []
    const getIntakeLedger = vi.fn(() => new Promise((resolve) => { replies.push(resolve) }))
    const { watcher, queryClient, toast } = await setup(getIntakeLedger)
    // The overview shows the same ledger page the tracker reads.
    const display = new QueryObserver(queryClient, intakeQueryOptions(apiStub({ getIntakeLedger } as never), 'lib-1', 1))
    const stop = display.subscribe(() => {})
    await flushPromises()
    replies.shift()!(ledger(null))
    await flushPromises()

    const baseline = watcher.baseline(library)
    await flushPromises()
    void refreshScanListings(queryClient, refreshed)
    await flushPromises()
    while (replies.length > 0) replies.shift()!(ledger(run({ result: 'succeeded', started_at: '2026-01-01T00:00:00Z' })))
    expect(await baseline).toBe('2026-01-01T00:00:00Z')

    const watching = watcher.watch(library, '2026-01-01T00:00:00Z')
    await flushPromises()
    void refreshScanListings(queryClient, refreshed)
    await flushPromises()
    while (replies.length > 0) replies.shift()!(ledger(run({ result: 'refused', reason_code: 'TOO_MANY_CANDIDATES' })))
    await watching
    expect(toast.queue).toHaveLength(1)
    expect(toast.current).toMatchObject({ tone: 'warning' })
    stop()
  })

  it('follows no run for a library with every intake switch off', async () => {
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(null))
    const { watcher } = await setup(getIntakeLedger)
    expect(await watcher.baseline({ ...library, intake_metadata_refresh: false })).toBeUndefined()
    expect(getIntakeLedger).not.toHaveBeenCalled()
  })
})

describe('intake run notice wording', () => {
  it.each([
    [
      {
        result: 'succeeded',
        passed: 3,
        attention: 1,
        deferred: 2,
      },
      'partial',
      '入库整理完成 · 已通过 3 · 需注意 1 · 待重试 2',
    ],
    [
      { result: 'refused', reason_code: 'TOO_MANY_CANDIDATES' },
      'warning',
      '超过工作集成员上限',
    ],
    [
      { result: 'stopped', reason_code: 'WORKSET_NOT_FOUND' },
      'stopped',
      '运行中工作集被替换',
    ],
    [
      { result: 'failed', reason_code: 'GENERATION_FAILED' },
      'failed',
      '规划失败',
    ],
    [
      { result: 'interrupted' },
      'interrupted',
      '被中断',
    ],
  ] as const)('%j', (over, tone, text) => {
    const notice = intakeRunNotice(run(over as Partial<IntakeRun>))
    expect(notice.tone).toBe(tone)
    expect(notice.text).toContain(text)
  })
})

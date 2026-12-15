import type { ApiClientContract, CurrentRecordResponse, IntakeRun, Library, MediaFactsEvent } from '@/lib/api/types'
import { QueryObserver, VueQueryPlugin } from '@tanstack/vue-query'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiClientKey, ApiError } from '@/lib/api/client'
import { RENAME } from '@/lib/api/types'
import { queryKeys } from '@/queries/query-keys'
import { useMediaFactsStore } from '@/stores/media-facts'
import { useTaskToastStore } from '@/stores/task-toast'
import { apiStub } from '@/test/api-stub'
import { createTestQueryClient, installTestQueryPlugin } from '@/test/query-client'
import { wireWorkset } from '@/test/wire-fixtures'
import { useIntakeRunWatch } from './use-intake-run-watch'
import { syncMediaFacts, useMediaFactsSync, WORKS_DEBOUNCE_MS } from './use-media-facts-sync'

function untilAbort(signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted)
      resolve()
    else signal.addEventListener('abort', () => resolve(), { once: true })
  })
}

beforeEach(() => setActivePinia(createPinia()))
afterEach(() => vi.useRealTimers())

describe('media facts synchronization', () => {
  it('reloads active content and trees, removes inactive caches, and preserves unrelated work data', async () => {
    const client = createTestQueryClient()
    const active = queryKeys.works.content('RJ01000001')
    const inactive = queryKeys.works.content('RJ01000002')
    const tree = queryKeys.libraries.memberTree('lib', 'dir')
    const oldTree = queryKeys.libraries.memberTree('lib', 'inactive')
    const detail = queryKeys.works.detail('RJ01000001')
    for (const key of [
      active,
      inactive,
      tree,
      oldTree,
      detail,
    ]) client.setQueryData(key, 'old')
    const contentObserver = new QueryObserver(client, {
      queryKey: active,
      queryFn: async () => 'measured',
    })
    const treeObserver = new QueryObserver(client, {
      queryKey: tree,
      queryFn: async () => 'measured tree',
    })
    const stopContent = contentObserver.subscribe(() => {})
    const stopTree = treeObserver.subscribe(() => {})
    const controller = new AbortController()
    const api = apiStub({
      async* streamMediaFactsEvents(signal) {
        yield { type: 'changed', data: {} }
        await untilAbort(signal)
      },
    })
    const run = syncMediaFacts(api, client, controller.signal)
    await flushPromises()
    expect(client.getQueryData(active)).toBe('measured')
    expect(client.getQueryData(tree)).toBe('measured tree')
    expect(client.getQueryData(inactive)).toBeUndefined()
    expect(client.getQueryData(oldTree)).toBeUndefined()
    expect(client.getQueryData(detail)).toBe('old')
    controller.abort()
    await run
    stopContent()
    stopTree()
    client.clear()
  })

  it('cancels an initial request that read before the notification', async () => {
    const client = createTestQueryClient()
    const key = queryKeys.works.content('RJ01000001')
    let staleReply!: (value: string) => void
    const queryFn = vi.fn()
      .mockImplementationOnce(() => new Promise<string>((resolve) => { staleReply = resolve }))
      .mockResolvedValue('new facts')
    const observer = new QueryObserver(client, { queryKey: key, queryFn })
    const stop = observer.subscribe(() => {})
    const controller = new AbortController()
    const api = apiStub({
      async* streamMediaFactsEvents(signal) {
        yield { type: 'changed', data: {} }
        await untilAbort(signal)
      },
    })
    const run = syncMediaFacts(api, client, controller.signal)
    await flushPromises()
    staleReply('stale facts')
    await flushPromises()
    expect(client.getQueryData(key)).toBe('new facts')
    controller.abort()
    await run
    stop()
    client.clear()
  })

  it('backs off through 1, 2, 4 seconds up to 30 and cancels the pending wait', async () => {
    vi.useFakeTimers()
    const api = apiStub({
      streamMediaFactsEvents: vi.fn(async function* () { throw new Error('offline') }),
    })
    const client = createTestQueryClient()
    const controller = new AbortController()
    const run = syncMediaFacts(api, client, controller.signal)
    await vi.advanceTimersByTimeAsync(0)
    let attempts = 1
    for (const delay of [1, 2, 4, 8, 16, 30, 30]) {
      expect(api.streamMediaFactsEvents).toHaveBeenCalledTimes(attempts)
      await vi.advanceTimersByTimeAsync(delay * 1000 - 1)
      expect(api.streamMediaFactsEvents).toHaveBeenCalledTimes(attempts)
      await vi.advanceTimersByTimeAsync(1)
      attempts++
    }
    expect(api.streamMediaFactsEvents).toHaveBeenCalledTimes(attempts)
    controller.abort()
    await run
    expect(vi.getTimerCount()).toBe(0)
    client.clear()
  })

  it('returns to the one-second delay after reconnecting successfully', async () => {
    vi.useFakeTimers()
    const stream = vi.fn<ApiClientContract['streamMediaFactsEvents']>(async function* () { throw new Error('offline') })
    stream.mockImplementationOnce(async function* () { throw new Error('offline') })
    stream.mockImplementationOnce(async function* () { throw new Error('offline') })
    stream.mockImplementationOnce(async function* () { yield { type: 'changed' as const, data: {} } })
    const client = createTestQueryClient()
    const controller = new AbortController()
    const run = syncMediaFacts(apiStub({ streamMediaFactsEvents: stream }), client, controller.signal)
    await vi.advanceTimersByTimeAsync(3000)
    expect(stream).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(1000)
    expect(stream).toHaveBeenCalledTimes(4)
    controller.abort()
    await run
    client.clear()
  })

  it('stops on 401 instead of reconnecting', async () => {
    vi.useFakeTimers()
    const api = apiStub({
      streamMediaFactsEvents: vi.fn(async function* () { throw new ApiError(401, 'UNAUTHORIZED', 'unauthorized') }),
    })
    const client = createTestQueryClient()
    await syncMediaFacts(api, client, new AbortController().signal)
    expect(api.streamMediaFactsEvents).toHaveBeenCalledTimes(1)
    expect(vi.getTimerCount()).toBe(0)
    client.clear()
  })

  it('uses one root connection and closes it on unmount', async () => {
    let signal!: AbortSignal
    let closed = false
    const api = apiStub({
      streamMediaFactsEvents: vi.fn(async function* (value) {
        signal = value
        try { await untilAbort(value) }
        finally { closed = true }
      }),
    })
    const wrapper = mount({
      setup() { useMediaFactsSync(); return () => null },
    }, {
      global: {
        plugins: [
          installTestQueryPlugin(),
          createRouter({
            history: createMemoryHistory(),
            routes: [
              {
                path: '/',
                component: {
                  render: () => null,
                },
              },
            ],
          }),
        ],
        provide: { [apiClientKey as symbol]: api },
      },
    })
    await flushPromises()
    expect(api.streamMediaFactsEvents).toHaveBeenCalledTimes(1)
    wrapper.unmount()
    await flushPromises()
    expect(signal.aborted).toBe(true)
    expect(closed).toBe(true)
  })
})

describe('works_changed', () => {
  it('reloads library status, work lists and details once per burst, within the ceiling', async () => {
    vi.useFakeTimers()
    const client = createTestQueryClient()
    const list = queryKeys.works.list({ page: 1 } as never)
    const detail = queryKeys.works.detail('RJ01000001')
    const queryFn = vi.fn(async () => 'fresh')
    const stops = [
      list,
      detail,
      queryKeys.libraries.list(),
    ].map((queryKey) => {
      const observer = new QueryObserver(client, { queryKey, queryFn })
      return observer.subscribe(() => {})
    })
    await vi.advanceTimersByTimeAsync(0)
    queryFn.mockClear()
    const controller = new AbortController()
    let emit!: () => void
    const api = apiStub({
      async* streamMediaFactsEvents(signal) {
        yield { type: 'works_changed', data: {} }
        for (;;) {
          await new Promise<void>((resolve) => { emit = resolve })
          if (signal.aborted)
            return
          yield { type: 'works_changed', data: {} }
        }
      },
    })
    const run = syncMediaFacts(api, client, controller.signal)
    await vi.advanceTimersByTimeAsync(500)
    expect(queryFn).not.toHaveBeenCalled()
    // Events keep arriving every 800 ms: the debounce never settles, the ceiling does.
    for (let i = 0; i < 6; i += 1) {
      emit()
      await vi.advanceTimersByTimeAsync(800)
    }
    expect(queryFn).toHaveBeenCalledTimes(3)
    controller.abort()
    emit()
    await vi.advanceTimersByTimeAsync(0)
    await run
    stops.forEach(stop => stop())
    client.clear()
  })
  it('refreshes every library\'s folders and Intake Ledger, but leaves member trees to `changed`', async () => {
    vi.useFakeTimers()
    const client = createTestQueryClient()
    const dirs = queryKeys.libraries.dirs('lib-a')
    const intake = queryKeys.libraries.intake('lib-b', 1)
    const tree = queryKeys.libraries.memberTree('lib-a', 'dir')
    const inactive = queryKeys.libraries.dirs('lib-c')
    client.setQueryData(inactive, 'old')
    const queryFn = vi.fn(async (_context: { queryKey: readonly unknown[] }) => 'fresh')
    const stops = [dirs, intake, tree].map((queryKey) => {
      const observer = new QueryObserver(client, { queryKey, queryFn })
      return observer.subscribe(() => {})
    })
    await vi.advanceTimersByTimeAsync(0)
    queryFn.mockClear()
    const controller = new AbortController()
    const api = apiStub({
      async* streamMediaFactsEvents(signal) {
        yield { type: 'works_changed', data: {} }
        await untilAbort(signal)
      },
    })
    const run = syncMediaFacts(api, client, controller.signal)
    await vi.advanceTimersByTimeAsync(WORKS_DEBOUNCE_MS)
    expect(queryFn.mock.calls.map(([context]) => context.queryKey)).toEqual([dirs, intake])
    expect(client.getQueryData(inactive)).toBeUndefined()
    controller.abort()
    await run
    stops.forEach(stop => stop())
    client.clear()
  })
})

describe('status', () => {
  it('keeps the latest pass status and forgets it when the connection drops', async () => {
    const client = createTestQueryClient()
    const store = useMediaFactsStore()
    const controller = new AbortController()
    let drop!: () => void
    const api = apiStub({
      async* streamMediaFactsEvents() {
        yield {
          type: 'status',
          data: {
            state: 'running',
            libraries: [
              { library_id: 'lib', pending: 3, unmeasurable: 0 },
            ],
          },
        }
        yield {
          type: 'status',
          data: {
            state: 'idle',
            libraries: [
              { library_id: 'lib', pending: 0, unmeasurable: 1 },
            ],
          },
        }
        await new Promise<void>((resolve) => { drop = resolve })
        throw new Error('connection lost')
      },
    })
    const run = syncMediaFacts(api, client, controller.signal)
    await flushPromises()
    expect(store.status).toEqual({
      state: 'idle',
      libraries: [
        { library_id: 'lib', pending: 0, unmeasurable: 1 },
      ],
    })
    drop()
    await flushPromises()
    expect(store.status).toBeNull()
    controller.abort()
    await run
    client.clear()
  })
})

describe('intake_run', () => {
  const library = {
    id: 'lib-1',
    name: 'Archive',
    intake_metadata_refresh: true,
    intake_rename: false,
  } as Library
  const run = (over: Partial<IntakeRun>): IntakeRun => ({
    result: 'succeeded',
    reason_code: null,
    workset_id: 'ws-1',
    step: null,
    phase: null,
    done: 0,
    total: 0,
    passed: 1,
    attention: 0,
    deferred: 0,
    started_at: '2026-02-01T00:00:00Z',
    finished_at: '2026-02-01T00:00:01Z',
    ...over,
  })
  const ledger = (r: IntakeRun) => ({
    pending: 0,
    attention: 0,
    items: [],
    run: r,
  })

  // No overview is mounted: only the root stream and, when asked, a manual tracker.
  async function mountRoot(api: ApiClientContract) {
    const events: MediaFactsEvent[] = []
    let wake = () => {}
    let lose = false
    api.streamMediaFactsEvents = async function* (signal) {
      while (!signal.aborted) {
        while (events.length > 0) yield events.shift()!
        if (lose) {
          lose = false
          throw new Error('connection lost')
        }
        await new Promise<void>((resolve) => {
          wake = resolve
          signal.addEventListener('abort', () => resolve(), { once: true })
        })
      }
    }
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.libraries.list(), [
      library,
      { ...library, id: 'lib-2', name: 'Second' },
    ])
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
    mount({
      setup() {
        useMediaFactsSync()
        watcher = useIntakeRunWatch()
        return () => null
      },
    }, {
      global: {
        plugins: [
          [
            VueQueryPlugin,
            { queryClient: client },
          ],
          router,
        ],
        provide: { [apiClientKey as symbol]: api },
      },
    })
    await flushPromises()
    const emit = async (event: MediaFactsEvent) => {
      events.push(event)
      wake()
      await flushPromises()
    }
    // Ends the connection and waits out the first back-off; the next frame reconnects.
    const reconnect = async () => {
      lose = true
      wake()
      await flushPromises()
      await vi.advanceTimersByTimeAsync(1000)
    }
    return {
      client,
      watcher,
      emit,
      reconnect,
      toast: useTaskToastStore(),
    }
  }
  const current = (worksetId: string): CurrentRecordResponse => ({
    workset: wireWorkset({ workset_id: worksetId }),
  })
  const observe = (client: ReturnType<typeof createTestQueryClient>, queryKey: readonly unknown[], queryFn: () => Promise<unknown>) =>
    new QueryObserver(client, { queryKey, queryFn }).subscribe(() => {})
  const currentId = (client: ReturnType<typeof createTestQueryClient>) =>
    client.getQueryData<CurrentRecordResponse>(queryKeys.worksets.current('lib-1', RENAME))?.workset?.workset_id
  const signal = {
    type: 'intake_run',
    data: { library_id: 'lib-1' },
  } as const

  it('replays no run on connect, and reports a fast refusal once as a lasting warning', async () => {
    const api = apiStub({
      getIntakeLedger: vi.fn().mockResolvedValue(ledger(run({ result: 'refused', reason_code: 'TOO_MANY_CANDIDATES', workset_id: null }))),
    })
    const { emit, toast } = await mountRoot(api)
    await emit({ type: 'changed', data: {} })
    expect(api.getIntakeLedger).not.toHaveBeenCalled()
    expect(toast.current).toBeNull()

    await emit(signal)
    await emit(signal)
    expect(toast.queue).toHaveLength(1)
    expect(toast.current).toMatchObject({ title: 'Archive · 入库整理', tone: 'warning' })
    expect(toast.current!.text).toContain('超过工作集成员上限')
    expect(toast.current!.text).toContain('手动扫描会重试')
    expect(toast.current!.text).not.toContain('下次扫描会重试')
  })

  it('reports a run whose first read is already finished', async () => {
    const api = apiStub({
      getIntakeLedger: vi.fn().mockResolvedValue(ledger(run({ passed: 2 }))),
    })
    const { emit, toast } = await mountRoot(api)
    await emit(signal)
    expect(toast.queue).toHaveLength(1)
    expect(toast.current).toMatchObject({ tone: 'success', text: '入库整理完成 · 已通过 2' })
  })

  it('moves an open task page to the workset a running run saved after its first read, and drops the old one', async () => {
    const getCurrentRecord = vi.fn().mockResolvedValue(current('ws-old'))
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(run({ result: 'running', workset_id: null, finished_at: null })))
    const api = apiStub({ getCurrentRecord, getIntakeLedger })
    const { client, emit, toast } = await mountRoot(api)
    const stop = observe(client, queryKeys.worksets.current('lib-1', RENAME), () => api.getCurrentRecord('lib-1', RENAME))
    client.setQueryData(queryKeys.worksets.operation('ws-old', RENAME), 'old')
    client.setQueryData(queryKeys.worksets.generation('ws-old', RENAME, 'g-1'), 'old')
    await flushPromises()

    await emit(signal) // the run's start: no workset yet
    expect(getCurrentRecord).toHaveBeenCalledTimes(1)
    expect(currentId(client)).toBe('ws-old')

    // The replacement is saved: the second signal names the new workset, the run still running.
    getCurrentRecord.mockResolvedValue(current('ws-2'))
    getIntakeLedger.mockResolvedValue(ledger(run({ result: 'running', workset_id: 'ws-2', finished_at: null })))
    await emit(signal)
    expect(currentId(client)).toBe('ws-2')
    expect(client.getQueryData(queryKeys.worksets.operation('ws-old', RENAME))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.generation('ws-old', RENAME, 'g-1'))).toBeUndefined()
    expect(toast.current).toBeNull()
    stop()
  })

  it('keeps the old current ID through a connection, so the later replacement still drops its caches', async () => {
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(run({ result: 'running', workset_id: null, finished_at: null })))
    const api = apiStub({ getIntakeLedger })
    const { client, emit } = await mountRoot(api)
    client.setQueryData(queryKeys.worksets.current('lib-1', RENAME), current('ws-old'))
    client.setQueryData(queryKeys.worksets.operation('ws-old', RENAME), 'old')
    client.setQueryData(queryKeys.worksets.generation('ws-old', RENAME, 'g-1'), 'old')
    await emit({ type: 'changed', data: {} }) // the connection's first frame
    expect(currentId(client)).toBe('ws-old')

    getIntakeLedger.mockResolvedValue(ledger(run({ result: 'running', workset_id: 'ws-2', finished_at: null })))
    await emit(signal)
    expect(client.getQueryData(queryKeys.worksets.operation('ws-old', RENAME))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.generation('ws-old', RENAME, 'g-1'))).toBeUndefined()
  })

  it('drops a late read of a run older than one already handled', async () => {
    let lateA!: (value: ReturnType<typeof ledger>) => void
    const refusedA = run({ result: 'refused', reason_code: 'TOO_MANY_CANDIDATES', workset_id: null })
    const getIntakeLedger = vi.fn()
      .mockImplementationOnce(() => new Promise((resolve) => { lateA = resolve }))
      .mockResolvedValueOnce(ledger(refusedA))
      .mockResolvedValueOnce(ledger(run({ started_at: '2026-02-02T00:00:00Z', workset_id: 'ws-b' })))
    const api = apiStub({ getIntakeLedger })
    const { watcher, emit, toast } = await mountRoot(api)
    const watching = watcher.watch(library, null) // the manual tracker's read of A is slow
    await emit(signal)
    await emit(signal)
    expect(toast.queue.map(notice => notice.tone)).toEqual(['warning', 'success'])

    lateA(ledger(refusedA))
    await watching
    await flushPromises()
    expect(toast.queue.map(notice => notice.tone)).toEqual(['warning', 'success'])
  })

  it('reports runs of two libraries that started at the same time', async () => {
    const api = apiStub({
      getIntakeLedger: vi.fn().mockResolvedValue(ledger(run({ result: 'refused', reason_code: 'TOO_MANY_CANDIDATES', workset_id: null }))),
    })
    const { emit, toast } = await mountRoot(api)
    await emit(signal)
    await emit({
      type: 'intake_run',
      data: { library_id: 'lib-2' },
    })
    expect(toast.queue.map(notice => notice.title)).toEqual(['Archive · 入库整理', 'Second · 入库整理'])
  })

  it('on reconnect, quietly syncs a run that ended on the same workset while disconnected', async () => {
    vi.useFakeTimers()
    const getCurrentRecord = vi.fn().mockResolvedValue(current('ws-1'))
    const getOperationDraft = vi.fn().mockResolvedValue('draft')
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(run({ result: 'running', finished_at: null })))
    const api = apiStub({ getCurrentRecord, getIntakeLedger, getOperationDraft })
    const { client, emit, reconnect, toast } = await mountRoot(api)
    const stopCurrent = observe(client, queryKeys.worksets.current('lib-1', RENAME), () => api.getCurrentRecord('lib-1', RENAME))
    const stopDraft = observe(client, queryKeys.worksets.draft('ws-1', RENAME), () => api.getOperationDraft('ws-1', RENAME))
    await emit(signal)
    expect(getOperationDraft).toHaveBeenCalledTimes(1)

    getIntakeLedger.mockResolvedValue(ledger(run({})))
    await reconnect()
    await emit({ type: 'changed', data: {} })
    expect(getOperationDraft).toHaveBeenCalledTimes(2)
    expect(currentId(client)).toBe('ws-1')
    await emit(signal) // a late signal for the same end replays nothing
    expect(toast.current).toBeNull()
    stopCurrent()
    stopDraft()
  })

  it('on reconnect, quietly moves to the workset a run built and ended while disconnected', async () => {
    vi.useFakeTimers()
    const getCurrentRecord = vi.fn().mockResolvedValue(current('ws-old'))
    const getIntakeLedger = vi.fn().mockResolvedValue(ledger(run({ workset_id: 'ws-old', started_at: '2026-01-01T00:00:00Z' })))
    const api = apiStub({ getCurrentRecord, getIntakeLedger })
    const { client, emit, reconnect, toast } = await mountRoot(api)
    const stop = observe(client, queryKeys.worksets.current('lib-1', RENAME), () => api.getCurrentRecord('lib-1', RENAME))
    client.setQueryData(queryKeys.worksets.operation('ws-old', RENAME), 'old')
    await emit({ type: 'changed', data: {} })
    expect(getIntakeLedger).toHaveBeenCalledTimes(1) // the first connection's calibration
    expect(currentId(client)).toBe('ws-old')

    getCurrentRecord.mockResolvedValue(current('ws-2'))
    getIntakeLedger.mockResolvedValue(ledger(run({ workset_id: 'ws-2' })))
    await reconnect()
    await emit({ type: 'changed', data: {} })
    expect(currentId(client)).toBe('ws-2')
    expect(client.getQueryData(queryKeys.worksets.operation('ws-old', RENAME))).toBeUndefined()
    expect(toast.current).toBeNull()
    stop()
  })

  it('reports a manual scan\'s run once when its tracker also follows it', async () => {
    const api = apiStub({
      getIntakeLedger: vi.fn().mockResolvedValue(ledger(run({}))),
    })
    const { watcher, emit, toast } = await mountRoot(api)
    const watching = watcher.watch(library, null)
    await emit(signal)
    await watching
    await emit(signal)
    expect(toast.queue).toHaveLength(1)
  })
})

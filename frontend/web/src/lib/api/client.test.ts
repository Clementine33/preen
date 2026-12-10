import type { ApiConfig } from './types'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { wireJson as okJson, wireDraft, wireExecution, wireGeneration, wireJson, wireOperation, wireRevision, wireSSE, wireWorkset } from '@/test/wire-fixtures'
import { ApiClient, ApiError } from './client'

function createClient(config: Partial<ApiConfig> = {}): ApiClient {
  return new ApiClient({ baseUrl: config.baseUrl ?? 'http://example.test/api/v1', token: config.token ?? null })
}

it.each([
  [undefined, undefined, {}],
  [
    '/music',
    'full',
    { root_path: '/music', mode: 'full' },
  ],
  [
    undefined,
    'full',
    { mode: 'full' },
  ],
] as const)('encodes scan root %s and mode %s', async (root, mode, body) => {
  const fetch = mockFetch(() => wireSSE('scan', [
    {
      type: 'completed',
      data: { stage: 'scan' },
    },
  ]))
  const signal = new AbortController().signal
  const events = []
  for await (const event of createClient().scanLibrary('lib-1', signal, root, mode)) events.push(event)
  expect(events).toHaveLength(1)
  expect(fetch).toHaveBeenCalledWith('http://example.test/api/v1/libraries/lib-1/scans', expect.objectContaining({
    method: 'POST',
    signal,
    body: JSON.stringify(body),
  }))
})

it('logs out through the public session endpoint', async () => {
  const fetch = mockFetch(() => new Response(null, { status: 204 }))
  await createClient().deleteSession()
  expect(fetch).toHaveBeenCalledWith('http://example.test/api/v1/session', expect.objectContaining({ method: 'DELETE', body: undefined }))
})

// Typed fetch mock factory so mock.calls elements keep their RequestInit type.
function mockFetch(
  handler: (input: RequestInfo | URL, init?: RequestInit) => Response | Promise<Response>,
) {
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    return await handler(input, init)
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('apiClient', () => {
  it('keeps desktop unauthorized responses on the desktop path', async () => {
    mockFetch(async () => wireJson('errorResponse', { code: 'UNAUTHORIZED', message: 'unauthorized' }, {}, 401))
    const onUnauthorized = vi.fn()
    const client = new ApiClient({ baseUrl: '/api/v1', token: 'desktop-key', onUnauthorized })
    await expect(client.listLibraries()).rejects.toMatchObject({ status: 401 })
    expect(onUnauthorized).not.toHaveBeenCalled()
  })

  it('posts a login key only in JSON, and preserves desktop bearer headers', async () => {
    const fetchMock = mockFetch(async () => new Response(null, { status: 204 }))
    await createClient({ token: 'desktop-key' }).createSession('shared;"\\secret')
    const [, init] = fetchMock.mock.calls[0]!
    expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer desktop-key')
    expect(new Headers(init?.headers).get('Content-Type')).toBe('application/json')
    expect(JSON.parse(String(init?.body))).toEqual({ token: 'shared;"\\secret' })
  })

  it.each([1, 2, 3, undefined] as const)('sends the selected age category %s in the works request', async (age) => {
    const fetchMock = mockFetch(async () => okJson('workListResponse', { works: [], total: 0 }))

    await createClient().listWorks({ age_category: age })

    const query = new URL(String(fetchMock.mock.calls[0]![0])).searchParams
    expect(query.get('age_category')).toBe(age === undefined
      ? null
      : String(age))
  })

  it('sends the collection window, and only the detail route takes a direction', async () => {
    const fetchMock = mockFetch(async input => String(input).split('?')[0]!.endsWith('/collections')
      ? okJson('collectionListResponse', { collections: [], total: 0 })
      : okJson('collectionDetailResponse', {
          id: 'favorites',
          name: '',
          work_count: 0,
          created_at: '',
          updated_at: '',
          works: [],
          total: 0,
        }))

    await createClient().listCollections({ limit: 200 })
    await createClient().getCollection('favorites', { limit: 20, direction: 'desc' })
    await createClient().getCollection('a/b')

    const urls = fetchMock.mock.calls.map(call => new URL(String(call[0])))
    expect(urls[0]!.pathname.endsWith('/collections')).toBe(true)
    expect(urls[0]!.search).toBe('?limit=200')
    expect(urls[1]!.pathname.endsWith('/collections/favorites')).toBe(true)
    expect(urls[1]!.searchParams.get('direction')).toBe('desc')
    expect(urls[2]!.pathname.endsWith('/collections/a%2Fb')).toBe(true)
    expect(urls[2]!.search).toBe('')
  })

  it('sends the combined tag filter and its mode in the works request', async () => {
    const fetchMock = mockFetch(async () => okJson('workListResponse', { works: [], total: 0 }))

    await createClient().listWorks({ tag: 's:a|u:b,s:c', tag_match: 'any' })

    const query = new URL(String(fetchMock.mock.calls[0]![0])).searchParams
    expect(query.get('tag')).toBe('s:a|u:b,s:c')
    expect(query.get('tag_match')).toBe('any')
  })

  it('asks for a random work under the listing\'s filters, the work to move off included', async () => {
    const fetchMock = mockFetch(async () => okJson('randomWorkResponse', { rj: 'RJ00000002', index: 4 }))

    await createClient().randomWork({
      library: 'l1',
      sort: 'rating',
      direction: 'desc',
      exclude: 'RJ00000001',
    })

    const url = new URL(String(fetchMock.mock.calls[0]![0]))
    expect(url.pathname.endsWith('/works/random')).toBe(true)
    expect(Object.fromEntries(url.searchParams)).toEqual({
      library: 'l1',
      sort: 'rating',
      direction: 'desc',
      exclude: 'RJ00000001',
    })
  })

  it('puts a Listening Position (kept alive on request), deletes it, and filters and sorts the listing by it', async () => {
    const fetchMock = mockFetch(async (input, init) => (init?.method === 'DELETE'
      ? new Response(null, { status: 204 })
      : String(input).includes('/listening')
        ? okJson('listeningResponse', {
            rendition: '',
            track_key: 'a',
            position_sec: 1.5,
            track_index: 0,
            track_count: 2,
            finished_at: null,
            updated_at: '',
          })
        : okJson('workListResponse', { works: [], total: 0 })))
    const body = {
      rendition: '',
      track_key: 'a',
      position_sec: 1.5,
      track_index: 0,
      track_count: 2,
      client: 'c',
      seq: 1,
    }

    await createClient().putWorkListening('RJ01000001', body)
    await createClient().putWorkListening('RJ01000001', body, true)
    await createClient().deleteWorkListening('RJ01000001')
    await createClient().listWorks({ listening: 'listening,none', sort: 'listened_at' })

    const [plain, kept, removed, listed] = fetchMock.mock.calls
    expect(String(plain![0])).toBe('http://example.test/api/v1/works/RJ01000001/listening')
    expect(plain![1]).toMatchObject({ method: 'PUT', keepalive: false })
    expect(JSON.parse(String(plain![1]?.body))).toEqual(body)
    expect(kept![1]).toMatchObject({ method: 'PUT', keepalive: true })
    expect(removed![1]).toMatchObject({ method: 'DELETE' })
    const query = new URL(String(listed![0])).searchParams
    expect([
      query.get('listening'),
      query.get('sort'),
    ]).toEqual(['listening,none', 'listened_at'])
  })

  it('reads and writes a Task kind\'s settings with their ETag', async () => {
    const fetchMock = mockFetch(async (input, init) => {
      expect(String(input)).toContain('/tasks/rename/settings')
      if (init?.method === 'PUT') {
        expect(new Headers(init.headers).get('If-Match')).toBe('"abc"')
        expect(JSON.parse(String(init.body))).toEqual({
          settings: { template: '{rj}' },
        })
        return okJson('rename_v1_taskSettingsResponse', {
          operation_type: 'rename',
          settings: { template: '{rj}' },
        }, { ETag: '"def"' })
      }
      return okJson('rename_v1_taskSettingsResponse', {
        operation_type: 'rename',
        settings: { template: '[{rj}] {title}' },
      }, { ETag: '"abc"' })
    })

    const client = createClient()
    const read = await client.getTaskSettings('rename')
    expect(read).toEqual({
      settings: { template: '[{rj}] {title}' },
      etag: '"abc"',
    })
    const saved = await client.saveTaskSettings('rename', { template: '{rj}' }, read.etag)
    expect(saved).toEqual({
      settings: { template: '{rj}' },
      etag: '"def"',
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('passes a non-conversion draft through without conversion defaults', async () => {
    // Rename and metadata drafts reject unknown fields, so a save of what was
    // read must not carry conversion's no_effect_tags back.
    const payload = {
      schema_version: 1,
      common: { template: '{rj}' },
      members: [],
    }
    mockFetch(async () => okJson('rename_v1_draftResponse', {
      workset_id: 'ws-1',
      operation_type: 'rename',
      version: 2,
      task: { kind: 'rename', schema_version: 1, payload },
      updated_at: '',
    }))

    const draft = await createClient().getOperationDraft('ws-1', 'rename')
    expect(draft.document).toEqual(payload)
  })

  it('wires the query-owned AbortSignal through to fetch', async () => {
    const captured: AbortSignal[] = []
    const fetchMock = mockFetch((_input, init) => {
      captured.push(init?.signal as AbortSignal)
      // Stay pending until the internal signal aborts, so the caller-side
      // abort reaches the fetch signal while the request is in flight.
      return new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () =>
          reject(new DOMException('Aborted', 'AbortError')), { once: true })
      })
    })

    const client = createClient()
    const controller = new AbortController()

    const promise = client.listLibraries(controller.signal)
    controller.abort()

    await expect(promise).rejects.toMatchObject({ name: 'AbortError' })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(captured[0]).toBeInstanceOf(AbortSignal)
    // The abort propagated to the fetch signal that was actually handed out:
    expect(captured[0].aborted).toBe(true)
  })

  it('passes the signal through the directory listing and a member tree', async () => {
    const captured: (AbortSignal | undefined)[] = []
    const fetchMock = mockFetch((_input, init) => {
      captured.push(init?.signal ?? undefined)
      return new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () =>
          reject(new DOMException('Aborted', 'AbortError')), { once: true })
      })
    })

    const client = createClient()
    const controller = new AbortController()

    const calls = [
      client.listDirs('lib-1', controller.signal),
      client.getMemberTree('lib-1', 'albumA', controller.signal),
    ]
    controller.abort()

    for (const call of calls) {
      await expect(call).rejects.toMatchObject({ name: 'AbortError' })
    }
    expect(fetchMock).toHaveBeenCalledTimes(2)
    for (const signal of captured) {
      expect(signal).toBeInstanceOf(AbortSignal)
      expect((signal as AbortSignal).aborted).toBe(true)
    }
  })

  it('sends If-Match and Idempotency-Key headers on workset writes', async () => {
    const fetchMock = mockFetch(async (input, init) => {
      const path = String(input)
      const headers = new Headers(init?.headers)
      if (path.endsWith('/draft')) {
        expect(headers.get('If-Match')).toBe('3')
        expect(JSON.parse(String(init?.body)).apply_common_settings).toBeUndefined()
        return okJson('conversion_v1_operationResponse', wireOperation({ workset_id: 'ws-1', version: 4, planning_state: 'planned' }))
      }
      if (path.endsWith('/revisions')) {
        expect(path).toContain('/operations/conversion/')
        expect(headers.get('Idempotency-Key')).toBe('key-1')
        expect(headers.get('If-Match')).toBe('3')
        return okJson('generationStartResponse', {
          created: true,
          generation: wireGeneration({ generation_id: 'gen-1', status: 'queued' }),
        }, {}, 202)
      }
      if (path.endsWith('/operations/conversion/current') && init?.method === 'PUT') {
        expect(headers.get('Idempotency-Key')).toBe('create-key')
        return okJson('recordCreateResponse', {
          workset: wireWorkset({ workset_id: 'ws-1' }),
          created: true,
          recorded: 1,
          skipped: [],
        })
      }
      throw new Error('Unexpected test request')
    })

    const client = createClient()
    await client.saveOperationDraft(
      'ws-1',
      'conversion',
      {
        schema_version: 1,
        no_effect_tags: [],
        matched: {},
        unmatched: {},
        members: [],
      },
      3,
    )
    await client.startGeneration('ws-1', 'conversion', 3, 'key-1')
    await client.createCurrentRecord('lib-1', 'conversion', {
      selection: {
        dir_ids: ['dir-a'],
      },
    }, 'create-key')
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })

  it('sends the execution scope as given, and an empty body for the whole revision', async () => {
    const fetchMock = mockFetch(async () => okJson('conversion_v1_executionStartResponse', {
      created: true,
      execution: wireExecution(),
    }, {}, 202))
    const client = createClient()
    const input = { ifMatchVersion: 1, idempotencyKey: 'k' }

    await client.startExecution('ws-1', 'conversion', 'plan-1', {
      ...input,
      scope: {
        all_except_member_ids: ['m-1'],
      },
    })
    await client.startExecution('ws-1', 'conversion', 'plan-1', input)

    expect(JSON.parse(fetchMock.mock.calls[0][1]?.body as string)).toEqual({
      all_except_member_ids: ['m-1'],
    })
    expect(JSON.parse(fetchMock.mock.calls[1][1]?.body as string)).toEqual({})
  })

  it('always applies a management signal even when none is provided', async () => {
    const fetchMock = mockFetch(async () => okJson('libraryListResponse', { libraries: [] }))

    await createClient().listLibraries()

    expect(fetchMock).toHaveBeenCalledTimes(1)
    // The request gets an internal timeout signal even without a caller one.
    expect(fetchMock.mock.calls[0][1]?.signal).toBeInstanceOf(AbortSignal)
  })

  it('times out a request that never settles', async () => {
    vi.useFakeTimers()
    try {
      const fetchMock = mockFetch(async (_input, init) => {
        await new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () =>
            reject(new DOMException('请求超时', 'TimeoutError')))
        })
        return okJson('libraryListResponse', { libraries: [] })
      })

      const promise = createClient().listLibraries()
      // Attach the rejection handler before the timer fires so the timed-out
      // request is never flagged as an unhandled rejection.
      const expectation = expect(promise).rejects.toMatchObject({ name: 'TimeoutError' })
      await vi.advanceTimersByTimeAsync(15_000)

      await expectation
      expect(fetchMock).toHaveBeenCalledTimes(1)
    }
    finally {
      vi.useRealTimers()
    }
  })

  it('surfaces fetch aborts without wrapping them as ApiError', async () => {
    const abortError = new DOMException('The user aborted a request.', 'AbortError')
    const fetchMock = mockFetch(async () => {
      throw abortError
    })

    const client = createClient()
    const controller = new AbortController()
    const promise = client.listLibraries(controller.signal)
    controller.abort()

    await expect(promise).rejects.toBe(abortError)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('parses the JSON envelope and wraps failures as ApiError', async () => {
    const fetchMock = mockFetch(async () => {
      return okJson('errorResponse', { code: 'LIBRARY_NOT_FOUND', message: 'no such library' }, {}, 404)
    })

    const error = await createClient().getLibrary('missing').catch((e: unknown) => e)

    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ code: 'LIBRARY_NOT_FOUND', status: 404 })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('treats a 204 response as undefined', async () => {
    const fetchMock = mockFetch(async () => new Response(null, { status: 204 }))

    await expect(createClient().deleteLibrary('lib-1')).resolves.toBeUndefined()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

describe('intake ledger routes', () => {
  it('reads one page and ignores one copy or a whole state', async () => {
    const fetchMock = mockFetch(async (input, init) => {
      const url = String(input)
      if (init?.method === 'DELETE' && url.includes('/copies/'))
        return new Response(null, { status: 204 })
      return init?.method === 'DELETE'
        ? okJson('intakeIgnoreResponse', { ignored: 3 })
        : okJson('intakeLedgerResponse', {
            pending: 1,
            attention: 1,
            items: [
              {
                copy_id: 'c-1',
                work_code: 'RJ00000001',
                rel_path: 'a b',
                step: null,
                reason_code: null,
                updated_at: '2026-01-01T00:00:00Z',
              },
            ],
            run: {
              result: 'running',
              reason_code: null,
              workset_id: 'ws-1',
              step: 'metadata_refresh',
              phase: 'executing',
              done: 1,
              total: 2,
              passed: 0,
              attention: 0,
              deferred: 0,
              started_at: '2026-01-01T00:00:00Z',
              finished_at: null,
            },
          })
    })
    const client = createClient()

    await expect(client.getIntakeLedger('lib-1', { limit: 20, page: 2 })).resolves.toMatchObject({
      pending: 1,
      attention: 1,
      run: { result: 'running', done: 1 },
    })
    await expect(client.ignoreIntakeCopy('lib-1', 'c/1')).resolves.toBeUndefined()
    await expect(client.ignoreIntakeState('lib-1', 'pending')).resolves.toEqual({ ignored: 3 })

    expect(fetchMock.mock.calls.map(([url, init]) => `${init?.method} ${url}`)).toEqual([
      'GET http://example.test/api/v1/libraries/lib-1/intake?limit=20&page=2',
      'DELETE http://example.test/api/v1/libraries/lib-1/intake/copies/c%2F1',
      'DELETE http://example.test/api/v1/libraries/lib-1/intake/copies?state=pending',
    ])
  })
})

describe('intake workset route', () => {
  it('posts the expected current id with an idempotency key', async () => {
    const fetchMock = mockFetch(async () => okJson('recordCreateResponse', {
      workset: wireWorkset({ workset_id: 'ws-new' }),
      created: true,
      recorded: 1,
      skipped: [],
    }))
    await createClient().loadIntakeWorkset('lib-1', 'ws-old', 'key-1')
    const [url, init] = fetchMock.mock.calls[0]
    expect(`${init?.method} ${url}`).toBe('POST http://example.test/api/v1/libraries/lib-1/intake/workset')
    expect(JSON.parse(String(init?.body))).toEqual({ expected_current_id: 'ws-old' })
    expect(new Headers(init?.headers).get('Idempotency-Key')).toBe('key-1')
  })
})

describe('work content routes', () => {
  const ref = { rj: 'RJ01000001', copyId: 'c-1', relPath: '表紙/cover main.jpg' }

  it('puts the token in an element-loaded file address, each segment escaped', () => {
    expect(createClient({ token: 't&1' }).workFileUrl(ref)).toBe(
      'http://example.test/api/v1/works/RJ01000001/content/c-1/%E8%A1%A8%E7%B4%99/cover%20main.jpg?access_token=t%261',
    )
    expect(createClient().workFileUrl(ref)).not.toContain('access_token')
  })

  it('addresses a thumbnail by height and version, the token in the address', () => {
    const url = new URL(createClient({ token: 'secret' }).workThumbUrl(ref, 120, 'v&2'))
    expect(url.pathname).toBe('/api/v1/works/RJ01000001/thumbs/c-1/%E8%A1%A8%E7%B4%99/cover%20main.jpg')
    expect([...url.searchParams]).toEqual([
      ['h', '120'],
      ['v', 'v&2'],
      ['access_token', 'secret'],
    ])
    expect(createClient().workThumbUrl(ref, 120, 'v')).not.toContain('access_token')
  })

  it('versions original images without changing the file route or token', () => {
    const url = new URL(createClient({ token: 'secret' }).workFileUrl(ref, 'v&2'))
    expect(url.searchParams.get('v')).toBe('v&2')
    expect(url.searchParams.get('access_token')).toBe('secret')
    expect(url.pathname).toContain('/content/c-1/')
  })

  it('parses media notifications through the authenticated SSE client', async () => {
    const fetchMock = mockFetch(() => wireSSE('media', [
      { type: 'changed', data: {} },
    ]))
    const signal = new AbortController().signal
    const events = []
    for await (const event of createClient({ token: 'secret' }).streamMediaFactsEvents(signal)) events.push(event)
    expect(events).toEqual([
      { type: 'changed', data: {} },
    ])
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toContain('/inventory/media-facts/events')
    expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer secret')
    expect(init?.signal).toBe(signal)
  })

  it('decodes text by the charset the server declared', async () => {
    // 「こんにちは」 in Shift_JIS.
    const sjis = new Uint8Array([
      0x82,
      0xB1,
      0x82,
      0xF1,
      0x82,
      0xC9,
      0x82,
      0xBF,
      0x82,
      0xCD,
    ])
    mockFetch(() => new Response(sjis, {
      headers: { 'Content-Type': 'text/plain; charset=shift_jis' },
    }))
    await expect(createClient().getWorkText(ref)).resolves.toBe('こんにちは')
  })

  it('backs off a full thumbnail queue by Retry-After, header-authenticated', async () => {
    vi.useFakeTimers()
    let calls = 0
    const fetchMock = mockFetch(() =>
      ++calls === 1
        ? new Response(null, {
            status: 503,
            headers: { 'Retry-After': '2' },
          })
        : new Response('png', {
            headers: { 'Content-Type': 'image/png' },
          }),
    )
    const pending = createClient({ token: 'secret' }).getWorkThumb(ref, 120, 'v1')
    await vi.advanceTimersByTimeAsync(2000)
    const blob = await pending
    vi.useRealTimers()
    expect(await blob.text()).toBe('png')
    const [url, init] = fetchMock.mock.calls[1]
    expect(String(url)).toContain('/thumbs/c-1/')
    expect(String(url)).toContain('?h=120&v=v1')
    expect(String(url)).not.toContain('secret')
    expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer secret')
  })
})

it('materializes null conversion tag lists at every stored JSON read without losing empty overrides', async () => {
  const stored = {
    schema_version: 1,
    no_effect_tags: null,
    other_tags: null,
    matched: {},
    unmatched: {},
  }
  mockFetch((input) => {
    const url = String(input)
    if (url.endsWith('/draft')) {
      return okJson('conversion_v1_draftResponse', wireDraft({
        operation_type: 'conversion',
        task: {
          kind: 'conversion',
          schema_version: 1,
          payload: {
            ...stored,
            members: [
              {
                member_id: 'one',
                overrides: { no_effect_tags: [], other_tags: null },
              },
              { member_id: 'two' },
            ],
          },
        },
      }))
    }
    return okJson('conversion_v1_revisionResponse', wireRevision({
      task: {
        kind: 'conversion',
        schema_version: 1,
        payload: {
          ...wireRevision().task.payload,
          policy: {
            schema_version: 1,
            other_tags: null,
            matched: {},
            unmatched: {},
          },
        },
      },
    }))
  })
  const client = createClient()
  const draft = await client.getOperationDraft('ws', 'conversion')
  expect(draft.document.no_effect_tags).toEqual([])
  expect(draft.document.other_tags).toEqual([])
  expect(draft.document.members[0]?.overrides).toEqual({ no_effect_tags: [] })
  expect(draft.document.members[1]?.overrides).toBeUndefined()
  expect((await client.getRevision('ws', 'conversion', 'p')).task.payload.policy).toMatchObject({
    no_effect_tags: [],
    other_tags: [],
  })
})

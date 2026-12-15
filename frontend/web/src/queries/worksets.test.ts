import type { ExecutionView, Operation, Workset } from '@/lib/api/types'
import { QueryObserver } from '@tanstack/vue-query'
import { flushPromises } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { METADATA_REFRESH, RENAME } from '@/lib/api/types'
import { apiStub } from '@/test/api-stub'
import { createTestQueryClient } from '@/test/query-client'
import { queryKeys } from './query-keys'
import {
  createCurrentRecordMutationOptions,
  operationMemberReviewQueryOptions,
  saveOperationDraftMutationOptions,
  startExecutionMutationOptions,
  startGenerationMutationOptions,
  syncAfterDraftConflict,
  syncAfterExecutionRefusal,
  syncAfterExecutionTerminal,
  syncAfterGenerationTerminal,
  syncAfterIntakeRun,
} from './worksets'

const RUN = { workset_id: 'ws-1', started_at: '2026-01-01T00:00:00Z', result: 'succeeded' } as const

const operation: Operation = {
  workset_id: 'ws-1',
  operation_type: 'conversion',
  version: 2,
  planning_state: 'planned',
  current_revision: {
    plan_id: 'plan-1',
    revision_index: 1,
    created_at: '2026-08-30T00:00:00Z',
    status: 'ready',
    summary_reason: 'ACTIONABLE',
    counts: {
      members: 2,
      changed: 1,
      unmet_targets: 0,
      blocked: 0,
      unchanged: 1,
    },
    validation_state: 'valid',
    stale: false,
  },
  active_generation: null,
  latest_generation: null,
  active_execution: null,
  latest_execution: null,
}

const workset: Workset = {
  workset_id: 'ws-1',
  title: '夏季整理',
  version: 2,
  library: { library_id: 'lib-a', name: 'Lib', root_path: 'D:\\Music' },
  members: [],
  updated_at: '2026-08-30T00:00:00Z',
  created_at: '2026-08-30T00:00:00Z',
}

/** One turn of the microtask queue for fire-and-forget refreshes. */
function flush(): Promise<void> {
  return new Promise(resolve => setTimeout(resolve, 0))
}

const draftDocument = {
  schema_version: 1,
  no_effect_tags: ['A'],
  matched: {},
  unmatched: {},
  members: [],
}

describe('workset mutation cache synchronization', () => {
  it('rename refreshes every task of the shared batch without touching another library', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.current('lib-a', 'rename'), { workset })
    client.setQueryData(queryKeys.worksets.operation('ws-1', 'metadata_refresh'), { marker: 'old path' })
    client.setQueryData(queryKeys.worksets.revision('ws-1', 'metadata_refresh', 'plan-old'), { marker: 'old freshness' })
    client.setQueryData(queryKeys.worksets.current('lib-other', 'conversion'), { marker: 'other library' })
    client.setQueryData(queryKeys.worksets.operation('ws-other', 'conversion'), { marker: 'other library' })
    client.setQueryData(queryKeys.works.content('RJ01'), { marker: 'old copy path' })
    await syncAfterExecutionTerminal(client, 'ws-1', 'rename')
    expect(client.getQueryData(queryKeys.worksets.operation('ws-1', 'metadata_refresh'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.revision('ws-1', 'metadata_refresh', 'plan-old'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.current('lib-a', 'metadata_refresh'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.works.content('RJ01'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.current('lib-other', 'conversion'))).toEqual({ marker: 'other library' })
    expect(client.getQueryData(queryKeys.worksets.operation('ws-other', 'conversion'))).toEqual({ marker: 'other library' })
  })

  it('creating the current record seeds the shared batch entry and drops what it replaced', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.detail('ws-old'), { marker: 'replaced' })
    client.setQueryData(queryKeys.worksets.operation('ws-old', 'conversion'), { marker: 'replaced' })
    client.setQueryData(queryKeys.worksets.draft('ws-old', 'conversion'), { marker: 'replaced' })
    client.setQueryData(queryKeys.worksets.revisionsPrefix('ws-old', 'conversion'), { marker: 'replaced' })
    const options = createCurrentRecordMutationOptions(apiStub(), client, 'lib-a', 'conversion')

    options.onSuccess(
      {
        workset,
        created: true,
        recorded: 1,
        skipped: [],
      },
      {
        request: {
          selection: {
            dir_ids: ['dir-a'],
          },
          expected_current_id: 'ws-old',
        },
      },
    )
    // The prefix refresh runs in a microtask; give it one turn before asserting.
    await flush()

    expect(client.getQueryData(queryKeys.worksets.current('lib-a', 'conversion'))).toEqual({ workset })
    // The replaced record no longer exists: its caches are dropped, not
    // refreshed into a 404.
    expect(client.getQueryData(queryKeys.worksets.detail('ws-old'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.operation('ws-old', 'conversion'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.draft('ws-old', 'conversion'))).toBeUndefined()
  })

  it('draft save refreshes every task, not only the edited one', async () => {
    const client = createTestQueryClient()
    const otherDraftKey = queryKeys.worksets.draft('ws-2', 'conversion')
    const otherOperationKey = queryKeys.worksets.operation('ws-2', 'conversion')
    const otherDetailKey = queryKeys.worksets.detail('ws-2')
    client.setQueryData(otherDraftKey, { marker: 'other-draft' })
    client.setQueryData(otherOperationKey, { marker: 'other-operation' })
    client.setQueryData(otherDetailKey, { marker: 'other-detail' })
    const api = apiStub()
    const options = saveOperationDraftMutationOptions(api, client)

    options.onSuccess()
    await flush()

    // The save's common settings reach every other record, so every task's
    // cached state is refreshed with it (ADR 0008): nothing cached is left
    // holding the pre-save common settings.
    expect(client.getQueryData(otherDraftKey)).toBeUndefined()
    expect(client.getQueryData(otherOperationKey)).toBeUndefined()
    expect(client.getQueryData(otherDetailKey)).toBeUndefined()
  })

  it('generation start refreshes the operation entry only for a fresh session', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.operation('ws-1', 'conversion'), operation)
    const api = apiStub()
    const options = startGenerationMutationOptions(api, client)

    options.onSuccess({ created: false } as { created: boolean }, {
      worksetId: 'ws-1',
      operation: 'conversion',
    })
    await flush()

    expect(client.getQueryData(queryKeys.worksets.operation('ws-1', 'conversion'))).toBeUndefined()
  })

  it('a terminal sync refreshes the operation, its draft and its revisions', async () => {
    const client = createTestQueryClient()
    const keys = [
      queryKeys.worksets.operation('ws-1', 'conversion'),
      queryKeys.worksets.draft('ws-1', 'conversion'),
      queryKeys.worksets.revisionsPrefix('ws-1', 'conversion'),
    ]
    for (const key of keys) client.setQueryData(key, { marker: 'stale' })

    await syncAfterGenerationTerminal(client, 'ws-1', 'conversion')

    for (const key of keys) expect(client.getQueryData(key)).toBeUndefined()
  })

  it('a draft conflict reloads the operation and its draft', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.operation('ws-1', 'conversion'), operation)
    client.setQueryData(queryKeys.worksets.draft('ws-1', 'conversion'), { version: 1, document: draftDocument })

    await syncAfterDraftConflict(client, 'ws-1', 'conversion')

    expect(client.getQueryData(queryKeys.worksets.operation('ws-1', 'conversion'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.draft('ws-1', 'conversion'))).toBeUndefined()
  })
})

const executionView: ExecutionView = {
  execution_id: 'exec-1',
  workset_id: 'ws-1',
  operation_type: 'conversion',
  plan_id: 'plan-1',
  status: 'queued',
  options: { delete_mode: 'soft' },
  total_components: 2,
  completed_components: 0,
  total_operations: 3,
  completed_operations: 0,
  current_root: '',
  current_component_id: '',
  current_phase: '',
  components: [],
  error_code: '',
  error_message: '',
  started_at: '',
  finished_at: '',
  created_at: '2026-09-16T00:00:00Z',
}

describe('execution cache synchronization', () => {
  it('execution start seeds the session entry and refreshes the operation and its revision', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.operation('ws-1', 'conversion'), operation)
    client.setQueryData(queryKeys.worksets.revision('ws-1', 'conversion', 'plan-1'), { marker: 'stale' })
    const api = apiStub()
    const options = startExecutionMutationOptions(api, client)

    options.onSuccess(
      { created: true, execution: executionView },
      { worksetId: 'ws-1', operation: 'conversion', planId: 'plan-1' },
    )
    await flush()

    expect(client.getQueryData(queryKeys.worksets.execution('ws-1', 'conversion', 'exec-1'))).toEqual(executionView)
    expect(client.getQueryData(queryKeys.worksets.operation('ws-1', 'conversion'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.revision('ws-1', 'conversion', 'plan-1'))).toBeUndefined()
  })

  it('a refused execution start refreshes the operation and its revisions, never retrying', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.operation('ws-1', 'conversion'), operation)
    client.setQueryData(queryKeys.worksets.revisionsPrefix('ws-1', 'conversion'), { marker: 'stale' })

    await syncAfterExecutionRefusal(client, 'ws-1', 'conversion')

    expect(client.getQueryData(queryKeys.worksets.operation('ws-1', 'conversion'))).toBeUndefined()
    expect(client.getQueryData(queryKeys.worksets.revisionsPrefix('ws-1', 'conversion'))).toBeUndefined()
  })

  it('an execution terminal refreshes the session report, the operation, the revisions and the library inventory', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.worksets.detail('ws-1'), workset)
    const keys = [
      queryKeys.worksets.operation('ws-1', 'conversion'),
      queryKeys.worksets.revisionsPrefix('ws-1', 'conversion'),
      queryKeys.worksets.executionsPrefix('ws-1', 'conversion'),
      queryKeys.libraries.dirs('lib-a'),
      queryKeys.libraries.memberTreesPrefix('lib-a'),
    ]
    for (const key of keys) client.setQueryData(key, { marker: 'stale' })

    await syncAfterExecutionTerminal(client, 'ws-1', 'conversion')

    for (const key of keys) expect(client.getQueryData(key)).toBeUndefined()
  })

  it('an intake run terminal refreshes the paths, works, current record and workset views like an execution', async () => {
    const client = createTestQueryClient()
    const keys = [
      queryKeys.libraries.dirs('lib-a'),
      queryKeys.libraries.memberTreesPrefix('lib-a'),
      queryKeys.works.content('RJ01'),
      queryKeys.worksets.current('lib-a', 'rename'),
      queryKeys.worksets.operation('ws-1', 'metadata_refresh'),
      queryKeys.worksets.operation('ws-1', 'rename'),
    ]
    for (const key of keys) client.setQueryData(key, { marker: 'stale' })
    const other = queryKeys.libraries.dirs('lib-other')
    client.setQueryData(other, { marker: 'keep' })

    await syncAfterIntakeRun(client, 'lib-a', RUN)

    for (const key of keys) expect(client.getQueryData(key)).toBeUndefined()
    expect(client.getQueryData(other)).toEqual({ marker: 'keep' })
  })

  it('an intake run terminal refreshes the drafts of both operations, which never go stale on their own', async () => {
    const client = createTestQueryClient()
    const drafts = [METADATA_REFRESH, RENAME].map(operation => queryKeys.worksets.draft('ws-1', operation))
    for (const key of drafts) client.setQueryData(key, { marker: 'stale' })

    await syncAfterIntakeRun(client, 'lib-a', RUN)

    for (const key of drafts) expect(client.getQueryData(key)).toBeUndefined()
  })

  it('re-reads member trees, which check the disk, only after a run that could have changed files', async () => {
    const client = createTestQueryClient()
    const tree = queryKeys.libraries.memberTree('lib-a', 'dir')
    const treeRead = vi.fn().mockResolvedValue('read')
    const stop = new QueryObserver(client, { queryKey: tree, queryFn: treeRead }).subscribe(() => {})
    await flushPromises()
    expect(treeRead).toHaveBeenCalledTimes(1)

    await syncAfterIntakeRun(client, 'lib-a', { workset_id: null, started_at: '2026-01-01T00:00:00Z', result: 'refused' })
    expect(treeRead).toHaveBeenCalledTimes(1)

    await syncAfterIntakeRun(client, 'lib-a', { ...RUN, started_at: '2026-01-02T00:00:00Z' })
    expect(treeRead).toHaveBeenCalledTimes(2)
    stop()
  })

  it('an intake run terminal refreshes each prefix once, and one run only once however many callers see it', async () => {
    const client = createTestQueryClient()
    const cancel = vi.spyOn(client, 'cancelQueries')

    await Promise.all([
      syncAfterIntakeRun(client, 'lib-a', RUN),
      syncAfterIntakeRun(client, 'lib-a', RUN),
    ])
    await syncAfterIntakeRun(client, 'lib-a', RUN)

    const keys = cancel.mock.calls.map(([filters]) => JSON.stringify(filters?.queryKey))
    expect(keys.length).toBeGreaterThan(0)
    expect(new Set(keys).size).toBe(keys.length)
    // No prefix is covered by another prefix of the same sync.
    const prefixes = cancel.mock.calls.map(([filters]) => filters?.queryKey as readonly string[])
    for (const a of prefixes) {
      for (const b of prefixes)
        expect(a !== b && a.length < b.length && a.every((part, i) => part === b[i])).toBe(false)
    }

    // A later run of the same library is a new run.
    cancel.mockClear()
    await syncAfterIntakeRun(client, 'lib-a', { ...RUN, started_at: '2026-01-02T00:00:00Z' })
    expect(cancel).toHaveBeenCalledTimes(keys.length)
  })
})

it('caches member review by plan and member, and refreshes live input after its freshness window', async () => {
  const client = createTestQueryClient()
  const api = apiStub({
    getMemberReview: vi.fn().mockResolvedValue({
      conclusion: { input: 'valid' },
    }),
  } as never)
  const read = (planId: string, memberId: string) => operationMemberReviewQueryOptions(api, client, 'ws-1', 'conversion', planId, memberId)
  await client.fetchQuery(read('p1', 'm1'))
  await client.fetchQuery(read('p1', 'm1'))
  expect(api.getMemberReview).toHaveBeenCalledTimes(1)
  await client.fetchQuery(read('p1', 'm2'))
  await client.fetchQuery(read('p2', 'm1'))
  expect(api.getMemberReview).toHaveBeenCalledTimes(3)
  client.setQueryData(queryKeys.worksets.memberReview('ws-1', 'conversion', 'p1', 'm1'), {
    conclusion: { input: 'valid' },
  }, { updatedAt: Date.now() - 60_001 })
  vi.mocked(api.getMemberReview).mockResolvedValueOnce({
    conclusion: { input: 'stale' },
  } as never)
  expect(await client.fetchQuery(read('p1', 'm1'))).toEqual({
    conclusion: { input: 'stale' },
  })
  expect(api.getMemberReview).toHaveBeenCalledTimes(4)
  expect(api.getRevision).not.toHaveBeenCalled()
})

import type { ApiClientContract, Library, LibraryDir, TreeNode } from '@/lib/api/types'
import { describe, expect, it, vi } from 'vitest'
import { apiStub as sharedApiStub } from '@/test/api-stub'
import { createTestQueryClient } from '@/test/query-client'
import {
  createLibraryMutationOptions,
  deleteLibraryMutationOptions,
  fileOperationMutationOptions,
  updateLibraryMutationOptions,
} from './libraries'
import { queryKeys } from './query-keys'

const libA: Library = {
  id: 'lib-a',
  name: 'Archive',
  root_path: 'C:\\Audio\\Archive',
  created_at: '2026-08-22T00:00:00Z',
  updated_at: '2026-08-22T00:00:00Z',
  last_scan_at: null,
  last_scan_status: '',
  last_scan_error: '',
  intake_metadata_refresh: false,
  intake_rename: false,
  intake_enabled_at: null,
  storage_class: 'hdd',
  remote: false,
  auto_scan: true,
  catch_up_pending: false,
}

const newLibrary: Library = { ...libA, id: 'lib-new', name: 'New library' }

const dirs: LibraryDir[] = [
  {
    name: 'Alpha',
    path: '/music/Alpha',
    rel_path: 'Alpha',
    dir_id: 'dir-alpha',
    audio_file_count: 4,
    file_count: 6,
    added_at: '2026-05-01T00:00:00Z',
    work_code: null,
  },
]

const treeRoot: TreeNode = {
  name: 'Alpha',
  path: '/music/Alpha',
  rel_path: '',
  type: 'dir',
  format: '',
  bitrate: null,
  children: [],
}

function apiStub(overrides: Partial<ApiClientContract> = {}): ApiClientContract {
  return sharedApiStub(overrides)
}

const workKeys = [
  queryKeys.works.content('RJ01000001'),
  queryKeys.works.detail('RJ01000001'),
  queryKeys.works.list({}),
]

function seedDerivedCaches(client: ReturnType<typeof createTestQueryClient>) {
  for (const key of workKeys) client.setQueryData(key, 'cached')
  client.setQueryData(queryKeys.libraries.dirs('lib-a'), dirs)
  client.setQueryData(
    queryKeys.libraries.memberTree('lib-a', 'dir-alpha'),
    treeRoot,
  )
}

describe('library mutation cache synchronization', () => {
  it('create upserts the returned library into the cached list', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.libraries.list(), [libA])
    const api = apiStub({
      createLibrary: vi.fn().mockResolvedValue(newLibrary),
    })
    const options = createLibraryMutationOptions(api, client)

    const created = await options.mutationFn({ name: 'New library', root_path: 'C:\\Audio\\New' })
    options.onSuccess?.(created, { name: 'New library', root_path: 'C:\\Audio\\New' }, undefined)

    expect(client.getQueryData<Library[]>(queryKeys.libraries.list())).toContainEqual(newLibrary)
  })

  it('create seeds the cached list with the returned library when no cache exists', async () => {
    const client = createTestQueryClient()
    expect(client.getQueryData(queryKeys.libraries.list())).toBeUndefined()
    const api = apiStub({
      createLibrary: vi.fn().mockResolvedValue(newLibrary),
    })
    const options = createLibraryMutationOptions(api, client)

    const created = await options.mutationFn({ name: 'New library', root_path: 'C:\\Audio\\New' })
    options.onSuccess?.(created, { name: 'New library', root_path: 'C:\\Audio\\New' }, undefined)

    expect(client.getQueryData<Library[]>(queryKeys.libraries.list())).toEqual([newLibrary])
  })

  it('name-only update replaces the row and preserves derived caches', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.libraries.list(), [libA])
    seedDerivedCaches(client)
    const renamed = { ...libA, name: 'Renamed' }
    const api = apiStub({
      updateLibrary: vi.fn().mockResolvedValue(renamed),
    })
    const options = updateLibraryMutationOptions(api, client)

    const updated = await options.mutationFn({
      id: 'lib-a',
      input: { name: 'Renamed' },
    })
    options.onSuccess?.(updated, {
      id: 'lib-a',
      input: { name: 'Renamed' },
    }, undefined)

    expect(client.getQueryData<Library[]>(queryKeys.libraries.list())).toContainEqual(renamed)
    for (const key of workKeys) expect(client.getQueryData(key)).toBe('cached')
    expect(client.getQueryData(queryKeys.libraries.dirs('lib-a'))).toEqual(
      dirs,
    )
  })

  it('delete removes the row and the library-derived cache subtrees', async () => {
    const client = createTestQueryClient()
    client.setQueryData(queryKeys.libraries.list(), [libA, newLibrary])
    seedDerivedCaches(client)
    const api = apiStub({
      deleteLibrary: vi.fn().mockResolvedValue(undefined),
    })
    const options = deleteLibraryMutationOptions(api, client)

    await options.mutationFn('lib-a')
    options.onSuccess?.(undefined, 'lib-a', undefined)

    expect(client.getQueryData<Library[]>(queryKeys.libraries.list())?.map(lib => lib.id)).toEqual(['lib-new'])
    await vi.waitFor(() => {
      for (const key of workKeys) expect(client.getQueryData(key)).toBeUndefined()
      expect(client.getQueryData(queryKeys.libraries.dirs('lib-a'))).toBeUndefined()
      expect(
        client.getQueryData(queryKeys.libraries.memberTree('lib-a', 'Alpha')),
      ).toBeUndefined()
    })
  })
  it('file operations remove stale work list, detail and manifest caches', async () => {
    const client = createTestQueryClient()
    seedDerivedCaches(client)
    const options = fileOperationMutationOptions(apiStub(), client, 'lib-a')
    const input = {
      dirId: 'dir-alpha',
      body: { member_path: 'Alpha', operation: 'soft_delete' as const, items: [] },
    }
    const result = await options.mutationFn(input)
    options.onSuccess(result, input)
    await vi.waitFor(() => {
      for (const key of workKeys) expect(client.getQueryData(key)).toBeUndefined()
    })
  })
})

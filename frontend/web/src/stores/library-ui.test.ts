import type { Library, LibraryDir } from '@/lib/api/types'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'
import { useLibraryUiStore } from './library-ui'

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

const libB: Library = {
  ...libA,
  id: 'lib-b',
  name: 'Brazil',
  root_path: 'C:\\Audio\\Brazil',
}

const dirs: LibraryDir[] = [
  {
    name: 'Alpha',
    path: '/music/Alpha',
    rel_path: 'Alpha',
    dir_id: 'dir-alpha',
    audio_file_count: 4,
    file_count: 4,
    added_at: '2026-05-01T00:00:00Z',
    work_code: null,
  },
  {
    name: 'Beta',
    path: '/music/Beta',
    rel_path: 'Beta',
    dir_id: 'dir-beta',
    audio_file_count: 9,
    file_count: 9,
    added_at: '2026-05-01T00:00:00Z',
    work_code: null,
  },
]

describe('library-ui store', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('never fills an empty active ID from the library list', () => {
    const store = useLibraryUiStore()
    store.reconcileLibraries([libA, libB])
    expect(store.activeLibraryId).toBeNull()
  })

  it('keeps the active ID when it still exists and drops it on deletion', () => {
    const store = useLibraryUiStore()
    store.setActiveLibrary('lib-b')
    store.reconcileLibraries([libA, libB])
    expect(store.activeLibraryId).toBe('lib-b')
    store.toggleDir('Alpha')
    store.reconcileLibraries([libA])
    expect(store.activeLibraryId).toBeNull()
    expect(store.selectedDirPaths).toEqual([])
  })

  it('forgets the remembered 工作集 address when its library is gone, keeps it otherwise', () => {
    const store = useLibraryUiStore()
    store.rememberAddress('worksets', '/worksets/lib-b/conversion', 'lib-b')
    store.reconcileLibraries([libA, libB])
    expect(store.navMemory.worksets).toEqual({ path: '/worksets/lib-b/conversion', libraryId: 'lib-b' })
    store.reconcileLibraries([libA])
    expect(store.navMemory.worksets).toBeUndefined()
  })

  it('keeps the /worksets list and 收藏夹 addresses whatever the library list holds', () => {
    const store = useLibraryUiStore()
    store.rememberAddress('worksets', '/worksets', null)
    store.rememberAddress('collections', '/collections/c1', null)
    store.reconcileLibraries([])
    expect(store.navMemory).toEqual({
      worksets: { path: '/worksets', libraryId: null },
      collections: { path: '/collections/c1', libraryId: null },
    })
  })

  it('clears selection when the active library changes', () => {
    const store = useLibraryUiStore()
    store.setActiveLibrary('lib-a')
    store.toggleDir('Alpha')
    store.setActiveLibrary('lib-b')
    expect(store.activeLibraryId).toBe('lib-b')
    expect(store.selectedDirPaths).toEqual([])
  })

  it('prefers the wall\'s remembered library for copies, then the start library, never the active one', () => {
    const store = useLibraryUiStore()
    store.setActiveLibrary('lib-b')
    store.startLibraryId = 'lib-a'
    expect(store.scopedLibraryId).toBe('lib-a')
    store.wallQuery = { library: 'lib-b' }
    expect(store.scopedLibraryId).toBe('lib-b')
    store.wallQuery = { library: 'all' }
    expect(store.scopedLibraryId).toBeNull()
    store.wallQuery = { size: '60' }
    expect(store.scopedLibraryId).toBe('lib-a')
  })

  it('toggles, selects all and clears selection', () => {
    const store = useLibraryUiStore()
    store.toggleDir('Alpha')
    expect(store.selectedDirPaths).toEqual(['Alpha'])
    store.toggleDir('Beta')
    expect(store.selectedDirPaths).toEqual(['Alpha', 'Beta'])
    store.selectAllDirs(dirs)
    expect(store.selectedDirPaths).toEqual(['Alpha', 'Beta'])
    store.setDirSelected('Alpha', false)
    expect(store.selectedDirPaths).toEqual(['Beta'])
    store.clearSelection()
    expect(store.selectedDirPaths).toEqual([])
  })

  it('adds dirs to the selection without dropping ones not in the list', () => {
    const store = useLibraryUiStore()
    store.toggleDir('Hidden')
    store.toggleDir('Beta')
    store.addDirs(dirs)
    expect(store.selectedDirPaths).toEqual(['Hidden', 'Beta', 'Alpha'])
    expect([...store.selectedDirSet]).toEqual(['Hidden', 'Beta', 'Alpha'])
  })

  it('reconciles the directory selection only against the active library', () => {
    const store = useLibraryUiStore()
    store.setActiveLibrary('lib-a')
    store.toggleDir('Alpha')
    store.toggleDir('Beta')

    // A result belonging to another library must never touch the selection.
    store.reconcileDirs('lib-b', [])
    expect(store.selectedDirPaths).toEqual(['Alpha', 'Beta'])

    store.reconcileDirs('lib-a', dirs.filter(dir => dir.rel_path !== 'Beta'))
    expect(store.selectedDirPaths).toEqual(['Alpha'])
  })

  it('leaves the selection alone when no paths were dropped', () => {
    const store = useLibraryUiStore()
    store.setActiveLibrary('lib-a')
    store.toggleDir('Alpha')
    store.reconcileDirs('lib-a', dirs)
    expect(store.selectedDirPaths).toEqual(['Alpha'])
  })

  it('refuses to select a path that is no longer in the listing', () => {
    const store = useLibraryUiStore()
    store.setActiveLibrary('lib-a')
    // A late click for a folder the reconciled list no longer contains must
    // not enter the selection (the backend would reject the plan payload).
    store.toggleDir('Alpha', [])
    expect(store.selectedDirPaths).toEqual([])
    // A folder still in the list selects normally…
    store.toggleDir('Beta', dirs)
    expect(store.selectedDirPaths).toEqual(['Beta'])
    // …and toggling off an already-selected ID stays allowed without the list.
    store.setDirSelected('Beta', false, [])
    expect(store.selectedDirPaths).toEqual([])
  })
})

import type { RouteLocationRaw } from 'vue-router'

/**
 * The workbench navigation definition.
 *
 * The inline sidebar of the mid/wide tiers and the narrow drawer both render
 * this one list, exactly as the global rail and bottom bar share
 * `global-nav` — two renderers, never two hard-coded entry lists.
 * Entries carry only id/code/label/to/children, and every location is built
 * from a *named* route plus `libraryId`, so a path rename cannot quietly
 * break navigation.
 */
export type WorkbenchNavId = 'overview' | 'conversion' | 'rename' | 'metadata-refresh'

export interface WorkbenchNavItem {
  id: WorkbenchNavId
  code?: string
  label: string
  to: RouteLocationRaw
}

/**
 * The workbench's own entries for one workset: overview plus one entry per
 * operation in pipeline order (识别, 重命名, 转换). Task settings live in
 * the operation header beside the library name.
 */
export function workbenchNav(libraryId: string): WorkbenchNavItem[] {
  return [
    {
      id: 'overview',
      label: '概览',
      to: {
        name: 'workbench-overview',
        params: { libraryId },
      },
    },
    {
      id: 'metadata-refresh',
      code: '01',
      label: '识别',
      to: {
        name: 'metadata-refresh',
        params: { libraryId },
      },
    },
    {
      id: 'rename',
      code: '02',
      label: '重命名',
      to: {
        name: 'rename',
        params: { libraryId },
      },
    },
    {
      id: 'conversion',
      code: '03',
      label: '转换',
      to: {
        name: 'conversion',
        params: { libraryId },
      },
    },
  ]
}

/** Route name → position in the workbench navigation. */
export type WorkbenchRouteName
  = | 'workbench-overview'
    | 'overview-files'
    | 'conversion'
    | 'conversion-member-files'
    | 'conversion-settings'
    | 'conversion-member'
    | 'conversion-member-edit'
    | 'conversion-batch-edit'
    | 'conversion-execution'
    | 'conversion-member-execution'
    | 'rename'
    | 'metadata-refresh'

export interface WorkbenchNavPosition {
  /** The entry that IS the current page. */
  current: WorkbenchNavId
}

const POSITION_BY_ROUTE_NAME: Record<WorkbenchRouteName, WorkbenchNavPosition> = {
  'workbench-overview': { current: 'overview' },
  'overview-files': { current: 'overview' },
  'conversion': { current: 'conversion' },
  'conversion-member-files': { current: 'conversion' },
  // The detail, settings, batch and execution entries are carriers of the
  // conversion list, so the list stays the current entry.
  'conversion-settings': { current: 'conversion' },
  'conversion-member': { current: 'conversion' },
  'conversion-member-edit': { current: 'conversion' },
  'conversion-batch-edit': { current: 'conversion' },
  'conversion-execution': { current: 'conversion' },
  'conversion-member-execution': { current: 'conversion' },
  'rename': { current: 'rename' },
  'metadata-refresh': { current: 'metadata-refresh' },
}

export function workbenchNavPosition(routeName: unknown): WorkbenchNavPosition | null {
  return typeof routeName === 'string' && routeName in POSITION_BY_ROUTE_NAME
    ? POSITION_BY_ROUTE_NAME[routeName as WorkbenchRouteName]
    : null
}

const SECTION_ROUTE_BY_ID: Record<WorkbenchNavId, WorkbenchRouteName> = {
  'overview': 'workbench-overview',
  'metadata-refresh': 'metadata-refresh',
  'rename': 'rename',
  'conversion': 'conversion',
}

/** Route for switching libraries while staying on the corresponding top section. */
export function workbenchSectionRoute(current: WorkbenchNavId | undefined, libraryId: string): RouteLocationRaw {
  const name = current
    ? SECTION_ROUTE_BY_ID[current]
    : 'workbench-overview'
  return {
    name,
    params: { libraryId },
  }
}

import type { RouteLocationNormalized, Router } from 'vue-router'
import type { GlobalNavId } from '@/components/layout/global-nav'
import { GLOBAL_NAV, globalNavOwner } from '@/components/layout/global-nav'

/**
 * The URL parameters each page supports (ADR 0003).
 *
 * Addresses carry identities, never names: a page's own parameters are the few
 * closed vocabularies and id shapes below, and everything else — a retired
 * `folder`, a campaign tag someone pasted on — is removed at the route entry.
 * The work wall is the one page whose search text lives in its address: the
 * wall's whole view is shareable state there. One table
 * therefore answers what any address can mean.
 */
export const MEMBER_FILTERS = [
  'all',
  'change',
  'warn',
  'blocked',
  'source_conflict',
  'excluded',
] as const

/** The conclusion filter of the conversion list. */
export type MemberFilter = (typeof MEMBER_FILTERS)[number]

/** The values each parameter may take. A parameter outside this table is refused. */
const ALLOWED_VALUES: Record<string, readonly string[]> = {
  view: ['current', 'plan'],
  filter: MEMBER_FILTERS,
  // The wall's age rating, tag match mode, order and page size.
  age: ['safe', 'r15', 'r18'],
  listening: ['listening', 'finished', 'none'],
  language: [
    'CHI_HANS',
    'CHI_HANT',
    'JPN',
    'NM',
    'multi',
  ],
  mode: ['all', 'any'],
  sort: [
    'rj',
    'release_date',
    'collected_at',
    'rating',
    'listened_at',
  ],
  direction: ['asc', 'desc'],
  size: ['36', '60', '120', '180'],
}

/**
 * A list of entity ids. Its shape is checked, never its length: a name without
 * a source id is one id per work (ADR 0009), and dropping a long pick here
 * would silently widen the wall. The wall itself refuses an overlong change.
 */
const ID_LIST = /^[\w-]+(,[\w-]+)*$/

/**
 * Parameters whose values are identities rather than a closed vocabulary: each
 * carries its own shape instead of an enumerated list.
 */
const OPEN_VALUE: Record<string, RegExp> = {
  redirect: /[\s\S]/,
  // The selected work of the wall: a work number in either spelling the API
  // accepts (6 or 8 digits, any case); 7 digits is no work number (docs/api.md).
  rj: /^RJ(\d{6}|\d{8})$/i,
  // The wall's media library: a library id, so a reload keeps the library
  // instead of falling back to the first one.
  library: /^[\w-]{1,64}$/,
  // The wall's filters: voice-actor and circle id lists, tag
  // groups in the listing's own `s:`/`u:` spelling, FIND text, and a page
  // number of at least 1 (a malformed one falls back to the first page).
  voice: ID_LIST,
  circle: ID_LIST,
  tag: /^[su]:[\w-]+([|,][su]:[\w-]+)*$/,
  q: /\S/,
  // The personal rating: the unrated set, or an inclusive `from-to` range.
  rating: /^(?:none|(?:10|[1-9])-(?:10|[1-9]))$/,
  page: /^[1-9]\d{0,5}$/,
  // The overview's attention-list page, same shape as the wall's `page`.
  intake_page: /^[1-9]\d{0,5}$/,
}

/**
 * The canonical spelling of a work number — `RJ` plus 8 digits — or null when
 * the text is none. `RJ123456` and `rj00123456` are the same work, and the
 * listing only ever answers the canonical form, so an address is compared in it.
 */
export function canonicalRj(raw: string): string | null {
  const match = /^RJ(\d{6}|\d{8})$/i.exec(raw.trim())
  if (!match)
    return null
  return `RJ${match[1].padStart(8, '0')}`
}

/**
 * The parameters each named route keeps. A route absent here keeps none.
 *
 * The conversion list's filter travels with its whole subtree: the carriers are
 * the same list with a detail open, so the list behind them keeps its view.
 */
const CONVERSION_SUBTREE = [
  'conversion',
  'conversion-member',
  'conversion-member-edit',
  'conversion-settings',
  'conversion-execution',
  'conversion-member-execution',
  'conversion-batch-edit',
]

const ALLOWED_PARAMS: Record<string, readonly string[]> = {
  'login': ['redirect'],
  ...Object.fromEntries(CONVERSION_SUBTREE.map(name => [
    name,
    ['filter'],
  ])),
  'conversion-member-files': ['filter', 'view'],
  'collection-detail': ['sort', 'direction'],
  'workbench-overview': ['intake_page'],
  'works': [
    'library',
    'rj',
    'voice',
    'circle',
    'age',
    'language',
    'rating',
    'listening',
    'tag',
    'mode',
    'sort',
    'q',
    'page',
    'size',
  ],
}

/** The filter an address asks for, or the unfiltered list. */
export function readMemberFilter(value: unknown): MemberFilter {
  return MEMBER_FILTERS.find(candidate => candidate === value) ?? 'all'
}

/**
 * Address hygiene: a page keeps only the parameters it declares, with values
 * from its closed vocabulary. The rewrite replaces the entry instead of pushing
 * a new one, and it happens only when something is actually removed — so it
 * neither creates history nor redirects in a loop.
 */
export function installAddressHygiene(router: Router): void {
  router.beforeEach((to) => {
    const query = cleanedQuery(to)
    if (query === null)
      return true
    return {
      path: to.path,
      query,
      hash: '',
      replace: true,
    }
  })
}

/**
 * Remembers each entry's last address of its own, for the global entries of
 * 工作集 and 收藏夹 (作品库 keeps its Wall View in `wallQuery` instead). An
 * address counts when it was reached from inside the same entry, on the first
 * load, or by arriving at the entry's list or its memory; a jump in from
 * another entry — a work's colophon into a folder, a collection into a work —
 * is not that entry's own place and leaves its memory alone. It records after
 * the navigation settled, so the hygiene rewrite is what gets stored, and
 * never `not-found`, which 工作集 owns only for its highlight. Installed from
 * `main.ts` once Pinia exists: the router is created earlier.
 */
export function installNavMemory(
  router: Router,
  store: {
    navMemory: Partial<Record<GlobalNavId, { path: string }>>
    rememberAddress: (entry: GlobalNavId, path: string, libraryId: string | null) => void
  },
): void {
  router.afterEach((to, from, failure) => {
    const entry = globalNavOwner(to.name)
    if (failure || to.name === 'not-found' || (entry !== 'worksets' && entry !== 'collections'))
      return
    const own = from.matched.length === 0
      || globalNavOwner(from.name) === entry
      || to.fullPath === GLOBAL_NAV.find(item => item.id === entry)?.to
      || to.fullPath === store.navMemory[entry]?.path
    if (!own)
      return
    const libraryId = to.params.libraryId
    store.rememberAddress(entry, to.fullPath, typeof libraryId === 'string'
      ? libraryId
      : null)
  })
}

/**
 * What the rules read of an address: a resolved location and a normalized one
 * both qualify, which is what lets the rules be asserted on a plain resolve.
 */
export type AddressLike = Pick<RouteLocationNormalized, 'query' | 'hash'> & { name?: unknown }

/**
 * The query one route may keep: its own parameters, with values from the closed
 * vocabulary, and nothing else. It answers null when the address is already
 * clean, so the guard neither redirects nor writes history for nothing.
 */
export function cleanedQuery(route: AddressLike): Record<string, string> | null {
  const allowed = typeof route.name === 'string'
    ? (ALLOWED_PARAMS[route.name] ?? [])
    : []
  const kept: Record<string, string> = {}
  for (const key of allowed) {
    const value = route.query[key]
    if (typeof value === 'string' && value !== '') {
      const closed = ALLOWED_VALUES[key]
      const open = OPEN_VALUE[key]
      if (closed?.includes(value) ?? (open?.test(value) ?? false)) {
        kept[key] = value
      }
    }
  }
  const carried = Object.keys(route.query)
  const clean = carried.length === Object.keys(kept).length && carried.every(key => key in kept)
  if (clean && !route.hash)
    return null
  return kept
}

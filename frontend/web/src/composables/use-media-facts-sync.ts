import type { QueryClient } from '@tanstack/vue-query'
import type { ApiClientContract } from '@/lib/api/types'
import { useQueryClient } from '@tanstack/vue-query'
import { onBeforeUnmount, onMounted } from 'vue'
import { ApiError, backOff, useApiClient } from '@/lib/api/client'
import { refreshOrRemoveQueries } from '@/queries/cache-sync'
import { queryKeys } from '@/queries/query-keys'
import { sweepWorkCaches } from '@/queries/works'
import { useMediaFactsStore } from '@/stores/media-facts'
import { useIntakeRunWatch } from './use-intake-run-watch'
import { refreshScanListings } from './use-library-scan'

/** A burst of commits reloads once: quiet for this long, or never later than the ceiling. */
export const WORKS_DEBOUNCE_MS = 1000
export const WORKS_MAX_WAIT_MS = 5000

/**
 * One root-owned notification connection; cache coordination stays here.
 * `onIntakeRun` receives each `intake_run` signal's library. The stream replays
 * no run, so `onConnect` lets each connection reread the latest runs instead.
 */
export async function syncMediaFacts(
  api: ApiClientContract,
  client: QueryClient,
  signal: AbortSignal,
  onIntakeRun?: (libraryId: string) => void,
  onConnect?: (reconnect: boolean) => void,
): Promise<void> {
  const store = useMediaFactsStore()
  let delay = 1
  let timer: ReturnType<typeof setTimeout> | null = null
  let firstPendingAt = 0
  let connections = 0
  const reloadWorks = () => {
    timer = null
    if (!signal.aborted) {
      void sweepWorkCaches(client)
      // The list also supplies the active library's detail view.
      void refreshOrRemoveQueries(client, queryKeys.libraries.list())
      // Member trees are left out: reading one checks the disk, and `changed` refreshes them.
      void refreshScanListings(client)
    }
  }
  const scheduleWorks = () => {
    const now = Date.now()
    if (timer === null)
      firstPendingAt = now
    else clearTimeout(timer)
    timer = setTimeout(reloadWorks, Math.min(WORKS_DEBOUNCE_MS, firstPendingAt + WORKS_MAX_WAIT_MS - now))
  }
  signal.addEventListener('abort', () => {
    if (timer !== null)
      clearTimeout(timer)
  }, { once: true })
  while (!signal.aborted) {
    try {
      let connected = false
      for await (const event of api.streamMediaFactsEvents(signal)) {
        if (signal.aborted)
          return
        if (!connected) {
          connected = true
          // A run may have replaced a library's record while no stream was open.
          onConnect?.(connections++ > 0)
        }
        if (event.type === 'status') {
          delay = 1
          store.status = event.data
          continue
        }
        if (event.type === 'intake_run') {
          delay = 1
          onIntakeRun?.(event.data.library_id)
          continue
        }
        if (event.type === 'works_changed') {
          delay = 1
          scheduleWorks()
          continue
        }
        if (event.type !== 'changed')
          continue
        delay = 1
        await Promise.all([
          refreshOrRemoveQueries(client, queryKeys.works.contentPrefix()),
          refreshOrRemoveQueries(client, queryKeys.libraries.memberTreesAll()),
        ])
      }
    }
    catch (error) {
      if (error instanceof ApiError && error.status === 401)
        return
    }
    store.status = null
    if (signal.aborted)
      return
    try {
      await backOff(delay, signal)
    }
    catch {
      return
    }
    delay = Math.min(delay * 2, 30)
  }
}

export function useMediaFactsSync(): void {
  const api = useApiClient()
  const client = useQueryClient()
  const intake = useIntakeRunWatch()
  const controller = new AbortController()
  onMounted(() => {
    void syncMediaFacts(
      api,
      client,
      controller.signal,
      id => void intake.follow(id),
      reconnect => void intake.calibrate(reconnect),
    )
  })
  onBeforeUnmount(() => controller.abort())
}

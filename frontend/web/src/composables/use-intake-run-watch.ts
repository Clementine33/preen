import type { QueryClient } from '@tanstack/vue-query'
import type { IntakeRun, Library } from '@/lib/api/types'
import type { TaskTone } from '@/stores/task-toast'
import { useQueryClient } from '@tanstack/vue-query'
import { useApiClient } from '@/lib/api/client'
import { intakeReasonText } from '@/lib/intake-text'
import { refreshOrRemoveQueries } from '@/queries/cache-sync'
import { intakeQueryOptions } from '@/queries/libraries'
import { queryKeys } from '@/queries/query-keys'
import { syncAfterIntakeRun, syncIntakeWorkset } from '@/queries/worksets'
import { useTaskResultNotice } from './use-task-toast'

/** How often a run is looked for and followed, and how long a scan waits for one to start. */
export const INTAKE_WATCH_POLL_MS = 2000
export const INTAKE_WATCH_START_GRACE_MS = 15_000

/** The task-toast wording of a finished run; refusals and failures stay until dismissed. */
export function intakeRunNotice(run: IntakeRun): { text: string, tone: TaskTone } {
  const reason = intakeReasonText(run.reason_code)
  switch (run.result) {
    case 'succeeded': {
      const parts = [`入库整理完成 · 已通过 ${run.passed}`]
      if (run.attention > 0)
        parts.push(`需注意 ${run.attention}`)
      if (run.deferred > 0)
        parts.push(`待重试 ${run.deferred}`)
      return {
        text: parts.join(' · '),
        tone: run.attention + run.deferred > 0
          ? 'partial'
          : 'success',
      }
    }
    case 'refused':
      return { text: `入库整理未运行：${reason}。副本仍留在入库整理中，手动扫描会重试，自动扫描发现新副本时重试`, tone: 'warning' }
    case 'stopped':
      return { text: `入库整理已停止：${reason}。剩余副本仍留在入库整理中，手动扫描会重试，自动扫描发现新副本时重试`, tone: 'stopped' }
    case 'interrupted':
      return { text: '入库整理被中断，剩余副本仍留在入库整理中，手动扫描会重试，自动扫描发现新副本时重试', tone: 'interrupted' }
    default:
      return { text: `入库整理失败：${reason}`, tone: 'failed' }
  }
}

const wait = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms))

/**
 * Per client and library, the newest run seen and whether its terminal state was
 * seen. Every path reads the ledger through `admit`, so a late read of an older
 * run, or of a run whose end was already handled, changes nothing; one run still
 * goes from running to terminal.
 */
const seenRuns = new WeakMap<QueryClient, Map<string, { startedAt: number, terminal: boolean }>>()

function admit(queryClient: QueryClient, libraryId: string, run: IntakeRun): boolean {
  const seen = seenRuns.get(queryClient) ?? new Map()
  seenRuns.set(queryClient, seen)
  const last = seen.get(libraryId)
  const startedAt = Date.parse(run.started_at)
  if (last && (startedAt < last.startedAt || (startedAt === last.startedAt && last.terminal)))
    return false
  seen.set(libraryId, { startedAt, terminal: run.result !== 'running' })
  return true
}

/**
 * Follows the Automation Run a successful scan may have started (ADR 0021) and
 * ends it with the result notice. A run exists only when an intake switch was on
 * at scan time; the baseline names the run already recorded before the scan, so
 * only a newer one is reported. Like the scan request, the watch outlives the page.
 * `follow` handles the root stream's `intake_run` signal, which also covers runs
 * after automatic scans; both paths report a run (library, `started_at`) once.
 * `calibrate` rereads, on each stream connection, the runs of the libraries
 * holding a current-record cache, since the stream replays nothing.
 */
export function useIntakeRunWatch() {
  const api = useApiClient()
  const queryClient = useQueryClient()
  const notice = useTaskResultNotice(queryClient)

  // Read past the cache: a notification refreshing the displayed ledger cancels its requests.
  const ledger = (libraryId: string) => intakeQueryOptions(api, libraryId, 1).queryFn({})

  /** The start time of the run recorded now, null for none, undefined when no run can follow. */
  async function baseline(library: Library | undefined): Promise<string | null | undefined> {
    if (!library || !(library.intake_metadata_refresh || library.intake_rename))
      return undefined
    try {
      return (await ledger(library.id)).run?.started_at ?? null
    }
    catch {
      return undefined
    }
  }

  async function watch(library: Library, since: string | null): Promise<void> {
    const startedBy = Date.now() + INTAKE_WATCH_START_GRACE_MS
    try {
      for (;;) {
        const { run } = await ledger(library.id)
        if (run && run.started_at !== since) {
          if (!admit(queryClient, library.id, run))
            return // a newer run, or this one's end, was already handled
          if (run.result !== 'running') {
            report(library, run)
            return
          }
        }
        else if (Date.now() > startedBy) {
          return // no run started: nothing was unfinished, or intake was busy
        }
        await wait(INTAKE_WATCH_POLL_MS)
      }
    }
    catch {
      // The card still shows the run; only the notice is lost.
    }
  }

  /** Rereads one library's latest run after its `intake_run` signal. */
  async function follow(libraryId: string): Promise<void> {
    void refreshOrRemoveQueries(queryClient, queryKeys.libraries.intakePrefix(libraryId))
    let run: IntakeRun | null
    try {
      ({ run } = await ledger(libraryId))
    }
    catch {
      return // the card still shows the run
    }
    if (!run || !admit(queryClient, libraryId, run))
      return
    if (run.workset_id)
      void syncIntakeWorkset(queryClient, libraryId, run.workset_id)
    if (run.result !== 'running') {
      const library = queryClient.getQueryData<Library[]>(queryKeys.libraries.list())
        ?.find(candidate => candidate.id === libraryId)
      report(library ?? { id: libraryId, name: libraryId }, run)
    }
  }

  /**
   * Moves a library's current-record cache to the workset its latest run built,
   * keeping the old ID until then so its caches can be dropped. After a
   * reconnect, a terminal missed while disconnected syncs what it changed,
   * without a notice: the stream replays no history.
   */
  async function calibrate(reconnect: boolean): Promise<void> {
    const libraryIds = new Set(queryClient
      .getQueriesData({
        queryKey: queryKeys.worksets.currentsPrefix(),
      })
      .map(([key]) => String(key[2])))
    await Promise.all([...libraryIds].map(async (libraryId) => {
      let run: IntakeRun | null
      try {
        ({ run } = await ledger(libraryId))
      }
      catch {
        return
      }
      if (!run || !admit(queryClient, libraryId, run))
        return
      if (run.workset_id)
        void syncIntakeWorkset(queryClient, libraryId, run.workset_id)
      if (reconnect && run.result !== 'running')
        void syncAfterIntakeRun(queryClient, libraryId, run)
    }))
  }

  function report(library: Pick<Library, 'id' | 'name'>, run: IntakeRun): void {
    const { text, tone } = intakeRunNotice(run)
    void queryClient.invalidateQueries({
      queryKey: queryKeys.libraries.intakePrefix(library.id),
    })
    void syncAfterIntakeRun(queryClient, library.id, run)
    notice({
      libraryId: library.id,
      libraryName: library.name,
      title: `${library.name} · 入库整理`,
      text,
      tone,
      target: 'workbench-overview',
      quietOn: tone === 'success'
        ? ['workbench-overview', 'overview-files']
        : [],
    })
  }

  return { baseline, watch, follow, calibrate }
}

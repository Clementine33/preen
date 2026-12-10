import type { IntakeRun, Library } from '@/lib/api/types'
import type { TaskTone } from '@/stores/task-toast'
import { useQueryClient } from '@tanstack/vue-query'
import { useApiClient } from '@/lib/api/client'
import { intakeReasonText } from '@/lib/intake-text'
import { intakeQueryOptions } from '@/queries/libraries'
import { queryKeys } from '@/queries/query-keys'
import { syncAfterIntakeRun } from '@/queries/worksets'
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
      return { text: `入库整理未运行：${reason}。副本仍留在入库整理中，下次扫描会重试`, tone: 'warning' }
    case 'stopped':
      return { text: `入库整理已停止：${reason}。剩余副本留待下次扫描`, tone: 'stopped' }
    case 'interrupted':
      return { text: '入库整理被中断，剩余副本留待下次扫描', tone: 'interrupted' }
    default:
      return { text: `入库整理失败：${reason}`, tone: 'failed' }
  }
}

const wait = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms))

/**
 * Follows the Automation Run a successful scan may have started (ADR 0021) and
 * ends it with the result notice. A run exists only when an intake switch was on
 * at scan time; the baseline names the run already recorded before the scan, so
 * only a newer one is reported. Like the scan request, the watch outlives the page.
 */
export function useIntakeRunWatch() {
  const api = useApiClient()
  const queryClient = useQueryClient()
  const notice = useTaskResultNotice(queryClient)

  const ledger = (libraryId: string) =>
    queryClient.fetchQuery({
      ...intakeQueryOptions(api, libraryId, 1),
      staleTime: 0,
    })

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

  function report(library: Library, run: IntakeRun): void {
    const { text, tone } = intakeRunNotice(run)
    void queryClient.invalidateQueries({
      queryKey: queryKeys.libraries.intakePrefix(library.id),
    })
    void syncAfterIntakeRun(queryClient, library.id, run.workset_id)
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

  return { baseline, watch }
}

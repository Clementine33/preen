import { useQuery } from '@tanstack/vue-query'
import { watch } from 'vue'
import { useToast } from '@/composables/use-toast'
import { useApiClient } from '@/lib/api/client'
import { updateCheckQueryOptions } from '@/queries/update-check'

export const UPDATE_NOTICE_KEY = 'preen-update-notice'

/** Whether this browser announces a newer release at launch; on unless turned off. */
export function readUpdateNotice(): boolean {
  try {
    return localStorage.getItem(UPDATE_NOTICE_KEY) !== 'off'
  }
  catch {
    return true
  }
}

export function saveUpdateNotice(enabled: boolean): void {
  // Best-effort: blocked storage only means the next launch announces again.
  try {
    localStorage.setItem(UPDATE_NOTICE_KEY, enabled ? 'on' : 'off')
  }
  catch {
    /* storage unavailable */
  }
}

/**
 * Tells the user that a newer release exists, on every launch while the About
 * page's switch is on. The switch only silences the toast: the check still runs
 * and the About page keeps showing the release. Called from the always-mounted
 * AppShell.
 */
export function useUpdateNotice(): void {
  const { show } = useToast()
  const check = useQuery(updateCheckQueryOptions(useApiClient()))
  watch(check.data, (data) => {
    if (data?.state !== 'available' || !readUpdateNotice())
      return
    show({
      text: `发现新版本 ${data.latest_version}`,
      action: {
        label: '查看',
        run: () => window.open(data.release_url, '_blank', 'noopener,noreferrer'),
      },
    })
  }, { immediate: true })
}

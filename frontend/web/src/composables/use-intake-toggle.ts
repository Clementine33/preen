import type { Library } from '@/lib/api/types'
import { useMutation, useQueryClient } from '@tanstack/vue-query'
import { computed } from 'vue'
import { useToast } from '@/composables/use-toast'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { updateLibraryMutationOptions } from '@/queries/libraries'

/** What a library can do by itself, in pipeline order: automatic scans, then the intake steps. */
export type AutomationStep = 'scan' | 'metadata' | 'rename'

/** Intake automation may only be switched on after the library's last scan succeeded. */
export function canEnableIntake(library: Library | null | undefined): boolean {
  return library?.last_scan_status === 'completed'
}

/** Why a step's switch is locked; undefined when it can be flipped. */
export function intakeLockedTitle(library: Library, on: boolean, label: string): string | undefined {
  return on || canEnableIntake(library)
    ? undefined
    : `最近一次扫描成功后才能开启自动${label}`
}

/**
 * Flipping one automation switch of a library (automatic scans or an intake
 * step), shared by the entry cards and the workbench control cabin. A refusal is reported as a toast.
 */
export function useIntakeToggle() {
  const api = useApiClient()
  const queryClient = useQueryClient()
  const toast = useToast()
  const mutation = useMutation(updateLibraryMutationOptions(api, queryClient))

  /** The library whose switch is being written, if any. */
  const updatingId = computed(() => (mutation.isPending.value
    ? mutation.variables.value?.id ?? null
    : null))

  async function toggle(library: Library, step: AutomationStep) {
    try {
      await mutation.mutateAsync({
        id: library.id,
        input: {
          scan: { auto_scan: !library.auto_scan },
          metadata: { intake_metadata_refresh: !library.intake_metadata_refresh },
          rename: { intake_rename: !library.intake_rename },
        }[step],
      })
    }
    catch (error) {
      if (errorDetails(error).code === 'INTAKE_REQUIRES_SUCCESSFUL_SCAN')
        toast.show({ text: '最近一次扫描未成功（或从未扫描），暂不能开启入库整理；请先成功扫描一次。' })
      else
        toast.error(error, '更新自动处理设置失败')
    }
  }

  return { toggle, updatingId }
}

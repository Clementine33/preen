import type { ComputedRef } from 'vue'
import type { IntakeState, Library } from '@/lib/api/types'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useIntakePage } from '@/composables/use-intake-page'
import { useToast } from '@/composables/use-toast'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { RENAME } from '@/lib/api/types'
import { intakeLoadErrorText } from '@/lib/intake-text'
import { newIdempotencyKey } from '@/lib/utils'
import {
  ignoreIntakeMutationOptions,
  INTAKE_PAGE_SIZE,
  intakeQueryOptions,
  updateLibraryMutationOptions,
} from '@/queries/libraries'
import {
  currentRecordQueryOptions,
  loadIntakeWorksetMutationOptions,
  syncAfterIntakeRun,
} from '@/queries/worksets'

interface LoadSession {
  libraryId: string
  currentId: string
  key: string
}

/**
 * Intake ledger, Automation Run state, attention loading, ignoring and inline
 * switch toggling for one library's workbench overview (ADR 0021).
 */
export function useLibraryIntake(
  libraryId: ComputedRef<string>,
  library: ComputedRef<Library | null>,
) {
  const api = useApiClient()
  const queryClient = useQueryClient()
  const router = useRouter()
  const toast = useToast()

  const pageCount = ref<number | null>(null)
  const { page, setPage } = useIntakePage(libraryId, pageCount)

  const query = useQuery(() => intakeQueryOptions(api, libraryId.value, page.value))
  const ledger = computed(() => query.data.value)
  const pending = computed(() => ledger.value?.pending ?? 0)
  const attention = computed(() => ledger.value?.attention ?? 0)
  const items = computed(() => ledger.value?.items ?? [])
  const lastRun = computed(() => ledger.value?.run ?? null)

  const finishedAt = computed(() => {
    const at = lastRun.value?.finished_at ?? lastRun.value?.started_at
    return at
      ? new Date(at).toLocaleString()
      : ''
  })

  // Counts of a placeholder (the previous library's) must not correct the page.
  watch(() => [ledger.value, query.isPlaceholderData.value] as const, ([data, placeholder]) => {
    pageCount.value = data && !placeholder
      ? Math.max(1, Math.ceil(data.attention / INTAKE_PAGE_SIZE))
      : null
  }, { immediate: true })
  const lastPage = computed(() => pageCount.value ?? 1)

  // The library's one current workset, read as the workbench reads it. The cache
  // can predate a run that built a new one, so it is re-read on mount and when the run changes.
  const currentQuery = useQuery(() => ({
    ...currentRecordQueryOptions(api, libraryId.value, RENAME),
    refetchOnMount: 'always' as const,
  }))
  const currentId = computed(() => currentQuery.data.value?.workset?.workset_id ?? '')
  watch(() => [lastRun.value?.workset_id, lastRun.value?.result], () => void currentQuery.refetch())

  // A run seen finishing has moved files and works: refresh what a finished execution refreshes.
  watch(() => lastRun.value?.result, (result, was) => {
    const run = lastRun.value
    if (run && was === 'running' && result && result !== 'running')
      void syncAfterIntakeRun(queryClient, libraryId.value, run)
  })

  const running = computed(() => lastRun.value?.result === 'running')
  const canOpen = computed(() => Boolean(lastRun.value?.workset_id) && currentId.value === lastRun.value?.workset_id)
  const canLoad = computed(() => !canOpen.value && attention.value > 0)
  const canEnableIntake = computed(() => library.value?.last_scan_status === 'completed')

  /** The workbench page of the step the first attention copy stopped at; the enabled step otherwise. */
  function workbenchPage(): 'metadata-refresh' | 'rename' {
    const step = ledger.value?.items[0]?.step
    if (step) {
      return step === 'metadata_refresh'
        ? 'metadata-refresh'
        : 'rename'
    }
    return library.value?.intake_rename || !library.value?.intake_metadata_refresh
      ? 'rename'
      : 'metadata-refresh'
  }

  function openWorkset() {
    return router.push({
      name: workbenchPage(),
      params: { libraryId: libraryId.value },
    })
  }

  const loadMutation = useMutation(() => loadIntakeWorksetMutationOptions(api, queryClient, libraryId.value))
  const loadOpen = ref(false)
  const loadError = ref('')
  let session: LoadSession = { libraryId: '', currentId: '', key: '' }

  function askLoad() {
    loadError.value = ''
    session = {
      libraryId: libraryId.value,
      currentId: currentId.value,
      key: newIdempotencyKey(),
    }
    loadOpen.value = true
  }
  watch(libraryId, () => { loadOpen.value = false })

  async function load() {
    const mine = session
    if (mine.libraryId !== libraryId.value)
      return
    loadError.value = ''
    try {
      await loadMutation.mutateAsync({ expectedCurrentId: mine.currentId || undefined, idempotencyKey: mine.key })
    }
    catch (error) {
      if (session !== mine)
        return
      const { code, message } = errorDetails(error, '载入工作集失败')
      loadError.value = intakeLoadErrorText(code) ?? message
      if (code === 'RECORD_REPLACED') {
        await currentQuery.refetch()
        if (session !== mine)
          return
        mine.currentId = currentId.value
        mine.key = newIdempotencyKey()
      }
      return
    }
    loadOpen.value = false
    await openWorkset()
  }

  const ignoreMutation = useMutation(() => ignoreIntakeMutationOptions(api, queryClient, libraryId.value))
  const confirmingIgnore = ref<IntakeState | null>(null)

  async function runIgnore(target: { copyId: string } | { state: IntakeState }) {
    try {
      await ignoreMutation.mutateAsync(target)
    }
    catch (error) {
      toast.error(error, '忽略失败')
    }
    finally {
      confirmingIgnore.value = null
    }
  }

  function ignoreOne(copyId: string) {
    return runIgnore({ copyId })
  }

  function askIgnoreState(state: IntakeState) {
    confirmingIgnore.value = state
  }

  function confirmIgnore() {
    if (confirmingIgnore.value)
      return runIgnore({ state: confirmingIgnore.value })
  }

  const updateSwitchMutation = useMutation(updateLibraryMutationOptions(api, queryClient))

  async function toggleIntakeStep(step: 'metadata' | 'rename') {
    const lib = library.value
    if (!lib)
      return
    try {
      await updateSwitchMutation.mutateAsync({
        id: lib.id,
        input: step === 'metadata'
          ? { intake_metadata_refresh: !lib.intake_metadata_refresh }
          : { intake_rename: !lib.intake_rename },
      })
    }
    catch (error) {
      const details = errorDetails(error)
      if (details.code === 'INTAKE_REQUIRES_SUCCESSFUL_SCAN')
        toast.show({ text: '最近一次扫描未成功（或从未扫描），暂不能开启入库整理；请先成功扫描一次。' })
      else
        toast.error(error, '更新入库整理设置失败')
    }
  }

  return {
    query,
    ledger,
    pending,
    attention,
    items,
    lastRun,
    running,
    finishedAt,
    page,
    lastPage,
    setPage,
    currentPending: computed(() => currentQuery.isPending.value),
    canOpen,
    canLoad,
    canEnableIntake,
    openWorkset,
    loadOpen,
    loadError,
    loadPending: computed(() => loadMutation.isPending.value),
    askLoad,
    load,
    ignorePending: computed(() => ignoreMutation.isPending.value),
    confirmingIgnore,
    ignoreOne,
    askIgnoreState,
    confirmIgnore,
    switchUpdating: computed(() => updateSwitchMutation.isPending.value),
    toggleIntakeStep,
  }
}

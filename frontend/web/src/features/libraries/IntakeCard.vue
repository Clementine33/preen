<script setup lang="ts">
import type { IntakeState, Library } from '@/lib/api/types'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import Modal from '@/components/ui/modal/Modal.vue'
import { useIntakePage } from '@/composables/use-intake-page'
import { useToast } from '@/composables/use-toast'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { RENAME } from '@/lib/api/types'
import { INTAKE_RESULT_TEXT, INTAKE_STEP_TEXT, intakeLoadErrorText, intakeProgressText, intakeReasonText } from '@/lib/intake-text'
import { newIdempotencyKey } from '@/lib/utils'
import { ignoreIntakeMutationOptions, INTAKE_PAGE_SIZE, intakeQueryOptions } from '@/queries/libraries'
import { currentRecordQueryOptions, loadIntakeWorksetMutationOptions, syncAfterIntakeRun } from '@/queries/worksets'

/**
 * The 入库整理 card of one library's overview (ADR 0021): how many copies the
 * intake is still holding (pending) or has stopped on (attention), the paged
 * attention list, ignoring, and the latest Automation Run: its step and progress
 * while it runs (the ledger read polls meanwhile) and its summary after. Ignoring
 * deletes ledger rows; nothing here starts a run. The attention copies are worked
 * in the existing workbench pages: 「打开工作集」 while the library's current
 * workset is the one the last run built, else 「载入到工作集」, which replaces the
 * current workset with all attention copies after a confirmation.
 *
 * It is hidden while the ledger is empty and both switches are off (a stored
 * run summary alone does not show it), so a library that never used intake
 * shows nothing. The attention list is collapsed until asked for; its page is
 * part of the address.
 */
const props = defineProps<{ library: Library }>()

const api = useApiClient()
const queryClient = useQueryClient()
const toast = useToast()

const libraryId = computed(() => props.library.id)
const pageCount = ref<number | null>(null)
const { page, setPage } = useIntakePage(libraryId, pageCount)
const query = useQuery(() => intakeQueryOptions(api, props.library.id, page.value))
const ledger = computed(() => query.data.value)
const pending = computed(() => ledger.value?.pending ?? 0)
const attention = computed(() => ledger.value?.attention ?? 0)
const switchesOn = computed(() => props.library.intake_metadata_refresh || props.library.intake_rename)
const lastRun = computed(() => ledger.value?.run ?? null)
const visible = computed(() => switchesOn.value || pending.value + attention.value > 0)
const expanded = ref(page.value > 1)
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
  ...currentRecordQueryOptions(api, props.library.id, RENAME),
  refetchOnMount: 'always' as const,
}))
const currentId = computed(() => currentQuery.data.value?.workset?.workset_id ?? '')
watch(() => [lastRun.value?.workset_id, lastRun.value?.result], () => void currentQuery.refetch())
// A run seen finishing has moved files and works: refresh what a finished execution refreshes.
watch(() => lastRun.value?.result, (result, was) => {
  const run = lastRun.value
  if (run && was === 'running' && result && result !== 'running')
    void syncAfterIntakeRun(queryClient, props.library.id, run)
})
const running = computed(() => lastRun.value?.result === 'running')
const canOpen = computed(() => Boolean(lastRun.value?.workset_id) && currentId.value === lastRun.value?.workset_id)
const canLoad = computed(() => !canOpen.value && attention.value > 0)

/** The workbench page of the step the first attention copy stopped at; the enabled step otherwise. */
function workbenchPage(): 'metadata-refresh' | 'rename' {
  const step = ledger.value?.items[0]?.step
  if (step) {
    return step === 'metadata_refresh'
      ? 'metadata-refresh'
      : 'rename'
  }
  return props.library.intake_rename || !props.library.intake_metadata_refresh
    ? 'rename'
    : 'metadata-refresh'
}

const router = useRouter()
function openWorkset() {
  return router.push({
    name: workbenchPage(),
    params: { libraryId: props.library.id },
  })
}

const loadMutation = useMutation(() => loadIntakeWorksetMutationOptions(api, queryClient, props.library.id))
const loadOpen = ref(false)
const loadError = ref('')
// What the user was shown when the dialog opened: the confirmation covers
// replacing exactly this workset of this library, never a newer one. Each
// opening is its own session object, so an async result of an earlier opening
// (compared by identity) never touches the pin, key or message of a later one.
interface LoadSession { libraryId: string, currentId: string, key: string }
let session: LoadSession = { libraryId: '', currentId: '', key: '' }

function askLoad() {
  loadError.value = ''
  session = {
    libraryId: props.library.id,
    currentId: currentId.value,
    key: newIdempotencyKey(),
  }
  loadOpen.value = true
}
watch(libraryId, () => { loadOpen.value = false })

async function load() {
  const mine = session
  if (mine.libraryId !== props.library.id)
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
      // Nothing is resent: the dialog states the replacement, and the user's next
      // confirmation covers the workset seen now, under a fresh key.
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

const ignore = useMutation(() => ignoreIntakeMutationOptions(api, queryClient, props.library.id))
const confirming = ref<IntakeState | null>(null)

async function run(target: { copyId: string } | { state: IntakeState }) {
  try {
    await ignore.mutateAsync(target)
  }
  catch (error) {
    toast.error(error, '忽略失败')
  }
  finally {
    confirming.value = null
  }
}
</script>

<template>
  <section
    v-if="visible"
    class="mt-4 rounded-lg border border-border bg-card p-3"
    data-testid="intake-card"
  >
    <div class="flex flex-wrap items-center gap-2">
      <h2 class="text-xs font-semibold text-[var(--text-secondary)]">入库整理</h2>
      <span class="text-xs text-[var(--text-muted)]" data-testid="intake-counts">
        待处理 {{ pending }} · 需注意 {{ attention }}
      </span>
      <div class="ml-auto flex items-center gap-1">
        <Button
          v-if="attention > 0"
          size="xs"
          variant="ghost"
          data-testid="intake-toggle"
          :aria-expanded="expanded"
          @click="expanded = !expanded"
        >
          {{ expanded ? '收起' : '展开' }}
        </Button>
        <Button
          v-if="canOpen"
          size="xs"
          data-testid="intake-open-workset"
          @click="openWorkset"
        >
          打开工作集
        </Button>
        <Button
          v-else-if="canLoad"
          size="xs"
          data-testid="intake-load-workset"
          :disabled="running || currentQuery.isPending.value"
          @click="askLoad"
        >
          载入到工作集
        </Button>
        <Button
          size="xs"
          variant="outline"
          data-testid="intake-ignore-attention"
          :disabled="attention === 0 || ignore.isPending.value"
          @click="confirming = 'attention'"
        >
          忽略全部需注意
        </Button>
        <Button
          size="xs"
          variant="outline"
          data-testid="intake-ignore-pending"
          :disabled="pending === 0 || ignore.isPending.value"
          @click="confirming = 'pending'"
        >
          忽略全部待处理
        </Button>
      </div>
    </div>

    <p
      v-if="lastRun?.result === 'running'"
      class="mt-2 text-xs text-[var(--text-secondary)]"
      data-testid="intake-running"
    >
      入库整理进行中 · {{ intakeProgressText(lastRun) }}
    </p>
    <p v-else-if="lastRun" class="mt-2 text-xs text-[var(--text-muted)]" data-testid="intake-last-run">
      最近一次 {{ finishedAt }} · {{ INTAKE_RESULT_TEXT[lastRun.result] }}
      <template v-if="lastRun.reason_code"> · {{ intakeReasonText(lastRun.reason_code) }}</template>
      <template v-if="lastRun.result === 'succeeded'">
        · 通过 {{ lastRun.passed }} · 需注意 {{ lastRun.attention }} · 待重试 {{ lastRun.deferred }}
      </template>
      <template v-if="lastRun.workset_id"> · 工作集 <span class="font-mono" :title="lastRun.workset_id">{{ lastRun.workset_id.slice(0, 12) }}</span></template>
    </p>
    <p v-if="query.isError.value" class="mt-2 text-xs text-destructive" role="alert">
      读取入库整理状态失败
    </p>
    <ul v-if="expanded && attention > 0" class="mt-2 divide-y divide-border" data-testid="intake-attention-list">
      <li
        v-for="item in ledger?.items ?? []"
        :key="item.copy_id"
        class="flex items-center gap-2 py-1.5 text-xs"
        data-testid="intake-attention-row"
      >
        <span class="min-w-0 flex-1 truncate" :title="item.rel_path">{{ item.rel_path }}</span>
        <span class="shrink-0 text-[var(--text-secondary)]">
          {{ item.step ? (INTAKE_STEP_TEXT[item.step] ?? item.step) : '—' }}
        </span>
        <span v-if="item.reason_code" class="shrink-0 font-mono text-[var(--text-muted)]">{{ item.reason_code }}</span>
        <Button
          size="xs"
          variant="ghost"
          data-testid="intake-ignore-one"
          :disabled="ignore.isPending.value"
          @click="run({ copyId: item.copy_id })"
        >
          忽略
        </Button>
      </li>
    </ul>
    <p v-else-if="attention === 0" class="mt-2 text-xs text-[var(--text-muted)]" data-testid="intake-no-attention">
      没有需要注意的副本。
    </p>

    <div v-if="expanded && lastPage > 1" class="mt-2 flex items-center justify-end gap-2 text-xs">
      <Button size="xs" variant="ghost" data-testid="intake-prev" :disabled="page <= 1" @click="setPage(page - 1)">
        上一页
      </Button>
      <span class="text-[var(--text-muted)]" data-testid="intake-page">{{ page }} / {{ lastPage }}</span>
      <Button size="xs" variant="ghost" data-testid="intake-next" :disabled="page >= lastPage" @click="setPage(page + 1)">
        下一页
      </Button>
    </div>
  </section>

  <Modal :open="loadOpen" title="载入到工作集？" @update:open="loadOpen = false">
    <p class="text-xs">
      将用 {{ attention }} 个需注意的副本替换当前工作集，当前工作集中尚未执行的草稿和覆写会被丢弃。文件本身不会被修改。
    </p>
    <p v-if="loadError" class="text-xs text-destructive" role="alert" data-testid="intake-load-error">
      {{ loadError }}
    </p>
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" @click="loadOpen = false">取消</Button>
      <Button size="sm" data-testid="intake-confirm-load" :disabled="loadMutation.isPending.value" @click="load">
        载入
      </Button>
    </div>
  </Modal>

  <Modal
    :open="confirming !== null"
    :title="confirming === 'pending' ? '忽略全部待处理？' : '忽略全部需注意？'"
    @update:open="confirming = null"
  >
    <p class="text-xs">
      {{ confirming === 'pending' ? pending : attention }} 个副本将从入库整理中移除，之后不再自动处理。文件本身不会被修改。
    </p>
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" @click="confirming = null">取消</Button>
      <Button
        size="sm"
        data-testid="intake-confirm-ignore"
        :disabled="ignore.isPending.value"
        @click="confirming && run({ state: confirming })"
      >
        忽略
      </Button>
    </div>
  </Modal>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { Button } from '@/components/ui/button'
import { useCurrentConversion } from '@/composables/use-operation-context'
import ExecutionPanel from '@/features/worksets/ExecutionPanel.vue'
import { planFolderCounts } from '@/features/worksets/plan-readers'

/**
 * The conversion's status page (`.../conversion/execution`, and the wide
 * detail column's default when no folder is open): the operation's planning
 * state and plan facts, then the execution session of the revision in view. Like every other detail it renders in the
 * carrier the container chose — inline beside the list on wide, a modal sheet
 * on mid, the full page on narrow — so progress and the result
 * never crowd the member list. The same page serves a live run (the store's
 * snapshot/progress) and the finished report (the session entry), and it
 * offers the cancel action itself so the run can be stopped from here.
 */
const route = useRoute()
const libraryId = computed(() => (route.params.libraryId as string) || '')
const {
  worksetId,
  execution,
  executionView,
  queries,
  workspace,
} = useCurrentConversion(libraryId)

const operation = workspace.operation
const counts = computed(() => {
  const rev = workspace.revision.value
  const currentId = operation.value?.current_revision?.plan_id
  if (!rev || !currentId || rev.plan_id !== currentId)
    return null
  return planFolderCounts(rev.members)
})

const loading = computed(() => queries.operationQuery.isPending.value || queries.executionQuery.isLoading.value)
const running = computed(() => {
  const status = executionView.value?.status
  return status === 'queued' || status === 'running'
})

async function cancel() {
  const view = executionView.value
  if (!worksetId.value || !view)
    return
  await execution.cancel(worksetId.value, 'conversion', view.execution_id)
}
</script>

<template>
  <div class="flex min-h-0 flex-col">
    <p v-if="loading" class="p-3 text-xs text-[var(--text-muted)]">加载中…</p>
    <template v-else>
      <ExecutionPanel
        :view="executionView"
        :operation="operation"
        :counts="counts"
        :validation-state="operation?.current_revision?.validation_state ?? null"
        :members="workspace.workset.value?.members ?? []"
        :member-route="memberId => ({ name: 'conversion-member-execution', params: { libraryId, memberId }, query: route.query })"
      />
      <div v-if="running" class="flex flex-wrap items-center gap-2 px-4 pb-4">
        <Button
          variant="destructive"
          size="sm"
          :disabled="execution.store.canceling"
          data-testid="execution-cancel"
          @click="cancel()"
        >
          {{ execution.store.canceling ? '取消中…' : '取消执行' }}
        </Button>
        <span class="text-xs text-[var(--text-muted)]">取消在当前组件的安全边界生效，已完成的结果保留。</span>
      </div>
    </template>
  </div>
</template>

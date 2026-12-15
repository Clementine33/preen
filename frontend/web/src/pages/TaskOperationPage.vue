<script setup lang="ts">
import type { ComputedRef } from 'vue'
import type { PlanTab } from '@/features/worksets/TaskPlanTable.vue'
import type {
  MetadataComponent,
  MetadataDraftDocument,
  OperationType,
  RenameComponent,
  RenameDraftDocument,
  RevisionDetailResponse,
} from '@/lib/api/types'
import { useQuery } from '@tanstack/vue-query'
import { createReusableTemplate } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import WorkbenchShell from '@/components/layout/WorkbenchShell.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import Sheet from '@/components/ui/modal/Sheet.vue'
import { useWorksetExecution } from '@/composables/use-workset-execution'
import { useWorksetGeneration } from '@/composables/use-workset-generation'
import { MEMBER_STATUS } from '@/features/worksets/execution-labels'
import ExecutionPanel from '@/features/worksets/ExecutionPanel.vue'
import FilterTabs from '@/features/worksets/FilterTabs.vue'
import MetadataSettingsFields from '@/features/worksets/MetadataSettingsFields.vue'
import OperationHeader from '@/features/worksets/OperationHeader.vue'
import RenameSettingsFields from '@/features/worksets/RenameSettingsFields.vue'
import RowList from '@/features/worksets/RowList.vue'
import TaskMemberResult from '@/features/worksets/TaskMemberResult.vue'
import TaskPlanTable from '@/features/worksets/TaskPlanTable.vue'
import WorkbenchNav from '@/features/worksets/WorkbenchNav.vue'
import { useApiClient } from '@/lib/api/client'
import { newIdempotencyKey } from '@/lib/utils'
import { useLibraryList } from '@/queries/libraries'
import {
  currentRecordQueryOptions,
  executionCoversQueryOptions,
  executionQueryOptions,
  operationDraftQueryOptions,
  operationQueryOptions,
  operationRevisionCategoryQueryOptions,
} from '@/queries/worksets'

/**
 * The rename and metadata refresh section of one library's workbench
 * (ADR 0012). Like the conversion page it addresses the library: the current
 * record of this operation is looked up, and its settings, plan and sessions
 * are what the page shows. Both execute their frozen task units; cover delivery
 * remains an independent metadata queue.
 *
 * Both routes share this component and the router reuses the instance across
 * them, so every query reads `operation` reactively instead of capturing it.
 *
 * Laid out like the overview: the centre column holds the long lists (the
 * rename preview, the members a run needs a look at) under the shared
 * operation header and a 48px toolbar; the cabin — the settings plate, the
 * EXECUTION plate and, for 识别, the COVERS plate — sits in the wide tier's
 * detail column, the mid tier's 控制舱 sheet, and the narrow inline cabin.
 */
const props = defineProps<{ operation: OperationType }>()
const operation = computed(() => props.operation)
const isMetadata = computed(() => operation.value === 'metadata_refresh')
const label = computed(() => (isMetadata.value ? '识别' : '重命名'))

const route = useRoute()
const api = useApiClient()
const generation = useWorksetGeneration()
const execution = useWorksetExecution()

const libraryId = computed(() => (route.params.libraryId as string) || '')
const overviewRoute = computed(() => ({
  name: 'workbench-overview' as const,
  params: { libraryId: libraryId.value },
}))

const { librariesData } = useLibraryList()
const activeLibrary = computed(() => librariesData.value.find(lib => lib.id === libraryId.value) ?? null)

const recordQuery = useQuery(() => currentRecordQueryOptions(api, libraryId.value, operation.value))
const record = computed(() => recordQuery.data.value?.workset ?? null)
const worksetId = computed(() => record.value?.workset_id ?? null)
const libraryDisplayName = computed(() => record.value?.library?.name ?? activeLibrary.value?.name ?? null)

const operationQuery = useQuery(() => operationQueryOptions(api, worksetId.value, operation.value))
const draftQuery = useQuery(() => operationDraftQueryOptions(api, worksetId.value, operation.value))
const op = computed(() => operationQuery.data.value ?? null)
const planId = computed(() => op.value?.current_revision?.plan_id ?? null)

// The plan page reads the revision by category, never every member conclusion:
// `category_counts` give the tab counts, and one category is listed at a time.
// A blocked (skipped) list is shown whole; the others stop at PLAN_LIST_CAP.
const PLAN_LIST_CAP = 200
const BLOCKED_LIST_LIMIT = 10_000
const chosenPlanTab = ref<PlanTab | null>(null)
const readCategory = computed<{ category: string, limit: number }>(() => {
  if (isMetadata.value)
    return { category: 'refresh', limit: 1 }
  const category = chosenPlanTab.value ?? 'blocked'
  return {
    category,
    limit: category === 'blocked'
      ? BLOCKED_LIST_LIMIT
      : PLAN_LIST_CAP,
  }
})
const revisionQuery = useQuery(() => operationRevisionCategoryQueryOptions(
  api,
  worksetId.value,
  operation.value,
  planId.value,
  readCategory.value.category,
  readCategory.value.limit,
))

// The draft and plan payloads belong to their task (ADR 0004): read once here
// in the shapes docs/api.md gives for this operation.
const draftDocument = computed(
  () => (draftQuery.data.value?.document ?? null) as unknown as RenameDraftDocument | MetadataDraftDocument | null,
)
type TaskComponent = RenameComponent | MetadataComponent
const revision: ComputedRef<RevisionDetailResponse<unknown, TaskComponent> | null> = computed(
  () =>
    (revisionQuery.data.value ?? null) as unknown as RevisionDetailResponse<unknown, TaskComponent> | null,
)
// Each listed member's task conclusion is its sole frozen component.
const components = computed(() => (revision.value?.members ?? []).flatMap(conclusion =>
  conclusion.task
    ? [conclusion.task]
    : [],
))
const counts: ComputedRef<Record<string, number> | null> = computed(() => revision.value?.category_counts ?? null)

// ---- settings and the cabin ---------------------------------------------

const sessionActive = computed(() => Boolean(op.value?.active_generation || op.value?.active_execution))
// A plan is generated from the saved settings, so unapplied edits hold it back.
const settingsDirty = ref(false)
const [DefineCabin, ReuseCabin] = createReusableTemplate<{ inDrawer: boolean }>()
const cabinOpen = ref(false)
watch([libraryId, operation], () => {
  cabinOpen.value = false
})
// shortcut: the sheet unmounts the form, so closing it (or crossing the wide
// tier) drops unapplied edits; closing asks first, a resize does not.
function closeCabin() {
  if (!settingsDirty.value || window.confirm('有未应用的设置修改，确定放弃吗？'))
    cabinOpen.value = false
}

function toggleNarrowCabin() {
  if (cabinOpen.value)
    closeCabin()
  else
    cabinOpen.value = true
}

// ---- planning -----------------------------------------------------------

const GENERATE_CODES: Record<string, string> = {
  NO_ACTIVE_MEMBERS: '所有文件夹都被排除',
  SCAN_IN_PROGRESS: '媒体库正在扫描，等扫描结束后再生成',
  EXECUTION_IN_PROGRESS: '该操作已有执行在进行中',
  BUSY: '当前有其他任务在进行，稍后再生成',
  VERSION_CONFLICT: '操作版本已变化，请刷新后重试',
  ORPHANED_WORKSET: '媒体库已删除：该记录只读',
}
const generateError = ref<string | null>(null)

async function generate() {
  if (!worksetId.value || !op.value)
    return
  generateError.value = null
  try {
    await generation.start({
      worksetId: worksetId.value,
      operation: operation.value,
      ifMatchVersion: op.value.version,
      idempotencyKey: newIdempotencyKey(),
    })
  }
  catch (error) {
    const failure = error as { code?: string, message?: string }
    generateError.value = `无法生成：${(failure.code && GENERATE_CODES[failure.code]) ?? failure.message ?? '未知错误'}`
  }
}

// The generation store is shared with conversion: its progress is this page's
// only while it streams this record's session.
const generationProgress = computed(() => {
  const store = generation.store
  const active = op.value?.active_generation
  if (!active)
    return null
  if (store.status === 'streaming' && store.generationId === active.generation_id) {
    return { done: store.completedRoots, total: store.totalRoots }
  }
  return { done: active.completed_roots, total: active.total_roots }
})

const canGenerate = computed(() => Boolean(op.value) && !sessionActive.value && !settingsDirty.value)
const generateBlocked = computed(() => (settingsDirty.value ? '先应用或放弃设置修改' : null))
function cancelGeneration() {
  const active = op.value?.active_generation
  if (worksetId.value && active)
    void generation.cancel(worksetId.value, operation.value, active.generation_id)
}

const LOCALE_LABELS: Record<string, string> = { 'ja-jp': '日本語', 'zh-cn': '简体中文', 'zh-tw': '繁體中文' }
const metadataLocaleLabel = computed(() => {
  const locale = (draftDocument.value as MetadataDraftDocument | null)?.common.locale
  return locale
    ? (LOCALE_LABELS[locale] ?? locale)
    : '—'
})
const metadataPlanCounts = computed(() => {
  const run = counts.value?.refresh ?? 0
  return { run, skip: (counts.value?.cover ?? 0) + (counts.value?.skip ?? 0) }
})

const planNote = computed(() => {
  const state = op.value?.planning_state
  if (state === 'orphaned')
    return '媒体库已删除：该记录只读'
  if (state === 'needs_planning')
    return '设置已改变，需重新生成计划'
  if (op.value?.current_revision?.validation_state === 'stale')
    return '输入已变化，需重新生成计划'
  return null
})

// ---- execution (frozen task units) -------------------------------------

const executionId = computed(
  () => op.value?.active_execution?.execution_id ?? revision.value?.execution?.execution_id ?? null,
)
const executionQuery = useQuery(() =>
  executionQueryOptions(api, worksetId.value, operation.value, executionId.value),
)
// Like generation, the execution store may be streaming another operation.
const executionView = computed(() => {
  const store = execution.store
  const streamed = store.worksetId === worksetId.value && store.operation === operation.value && store.executionId === executionId.value
    ? store.view
    : null
  return store.status === 'streaming' && streamed
    ? streamed
    : (executionQuery.data.value ?? streamed)
})
// The session is read as Member Results: counts per status and the exception
// list the server caps; one member's own result is read when the reader opens it.
const memberBlock = computed(() => executionView.value?.members ?? null)
const hiddenAttention = computed(() => Math.max(0, (memberBlock.value?.attention_total ?? 0) - (memberBlock.value?.attention.length ?? 0)))
const attentionTotal = computed(() => memberBlock.value?.attention_total ?? 0)
const memberNames = computed(() => new Map((record.value?.members ?? []).map(member => [member.member_id, member.folder_name])))
const openMembers = ref(new Set<string>())
function toggleMember(memberId: string) {
  const next = new Set(openMembers.value)
  if (!next.delete(memberId))
    next.add(memberId)
  openMembers.value = next
}

// ---- the results pane --------------------------------------------------

// Plan tabs list what needs a look: skipped folders first. After a run the
// failures come first. Both reset when a new plan or run replaces the list.
watch([planId, executionId], () => {
  chosenPlanTab.value = null
  openMembers.value = new Set()
})
const renameComponents = computed(() => (isMetadata.value
  ? []
  : (components.value as RenameComponent[])))
const planCounts = computed(() => ({
  rename: counts.value?.rename ?? 0,
  blocked: counts.value?.blocked ?? 0,
  unchanged: counts.value?.unchanged ?? 0,
}))
// Opens on the skipped folders; a plan with none opens on the renames instead
// of an empty tab.
const planTab = computed({
  get: (): PlanTab => chosenPlanTab.value ?? (planCounts.value.blocked ? 'blocked' : 'rename'),
  set: (tab: PlanTab) => (chosenPlanTab.value = tab),
})
// The first read is the skipped folders; a plan with none moves on to its renames.
watch(counts, (read) => {
  if (read && chosenPlanTab.value === null && !read.blocked)
    chosenPlanTab.value = 'rename'
})
const planHidden = computed(() => Math.max(0, planCounts.value[planTab.value] - renameComponents.value.length))
const planCountTotal = computed(() => Object.values(planCounts.value).reduce((sum, n) => sum + n, 0))
const planTabs = computed(() => [
  { key: 'rename', label: '重命名', count: planCounts.value.rename },
  { key: 'blocked', label: '跳过', count: planCounts.value.blocked },
])

const executeError = ref<string | null>(null)
const canExecute = computed(
  () =>
    Boolean(revision.value)
    && Boolean(planId.value)
    && !revision.value?.execution
    && !sessionActive.value
    && planNote.value === null,
)

const executeBlocked = computed(() => {
  if (canExecute.value)
    return null
  if (planNote.value)
    return planNote.value
  if (revision.value?.execution)
    return '这个计划版本已执行，需重新生成计划'
  return sessionActive.value
    ? '正在生成或执行'
    : '还没有可执行的计划'
})
function cancelExecution() {
  const active = op.value?.active_execution
  if (worksetId.value && active)
    void execution.cancel(worksetId.value, operation.value, active.execution_id)
}

async function execute() {
  if (!worksetId.value || !op.value || !planId.value)
    return
  executeError.value = null
  try {
    await execution.start({
      worksetId: worksetId.value,
      operation: operation.value,
      planId: planId.value,
      ifMatchVersion: op.value.version,
      idempotencyKey: newIdempotencyKey(),
    })
  }
  catch (error) {
    const failure = error as { message?: string, details?: string[] }
    executeError.value = `无法执行：${failure.details?.join('；') || failure.message || '未知错误'}`
  }
}

const coversQuery = useQuery(() =>
  executionCoversQueryOptions(api, worksetId.value, isMetadata.value ? executionId.value : null),
)
const coversMutation = execution.coversMutation
watch(() => [
  worksetId.value,
  isMetadata.value ? executionId.value : null,
] as const, ([id, executionId]) => {
  if (id && executionId)
    execution.observeCovers(id, executionId)
}, { immediate: true })
function changeCovers(action: 'retry' | 'cancel') {
  if (worksetId.value && executionId.value) {
    coversMutation.mutate({ worksetId: worksetId.value, executionId: executionId.value, action })
  }
}

const coverCounts = computed(() => coversQuery.data.value?.counts ?? null)
/** Only the states some cover is in; a zero says nothing, and all zeros hide the plate. */
const coverFacts = computed(() => {
  const c = coverCounts.value
  return c
    ? [
        { label: '完成', value: c.succeeded },
        { label: '等待', value: c.pending + c.running },
        { label: '跳过', value: c.skipped },
        { label: '失败', value: c.failed },
        { label: '已停止', value: c.canceled },
      ].filter(fact => fact.value > 0)
    : []
})

// Reload and route-return recovery: re-attach whichever session is live. The
// stores refuse an attach while they already stream, so this never doubles.
watch(
  () => [worksetId.value, op.value?.active_generation?.generation_id] as const,
  ([id, generationId]) => {
    if (id && generationId)
      generation.attach(id, operation.value, generationId)
  },
  { immediate: true },
)
watch(
  () => [worksetId.value, op.value?.active_execution?.execution_id] as const,
  ([id, activeId]) => {
    if (id && activeId)
      execution.attach(id, operation.value, activeId)
  },
  { immediate: true },
)
</script>

<template>
  <!-- The cabin is drawn once and mounted where the tier puts it: the wide
       detail column, the mid 控制舱 sheet, or the narrow inline cabin. -->
  <DefineCabin v-slot="{ inDrawer }">
    <component
      :is="isMetadata ? MetadataSettingsFields : RenameSettingsFields"
      :key="operation"
      :in-drawer="inDrawer"
      @dirty="settingsDirty = $event"
    >
      <ExecutionPanel v-if="record" embedded :view="executionView" :members="record.members" />
      <section v-if="isMetadata && coverCounts && coverFacts.length" class="plate text-xs" aria-label="封面" data-testid="covers">
        <div class="strip">
          <span class="strip-name lbl">COVERS</span>
        </div>
        <div class="flex gap-px bg-[var(--wire-fine)] text-center">
          <div v-for="fact in coverFacts" :key="fact.label" class="flex-1 bg-background py-2.5" :data-testid="`cover-count-${fact.label}`">
            <span class="lbl lbl-xs block">{{ fact.label }}</span>
            <span class="plate-value font-medium">{{ fact.value }}</span>
          </div>
        </div>
        <div
          v-if="coverCounts.failed + coverCounts.canceled > 0 || coverCounts.pending + coverCounts.running > 0"
          class="flex gap-px bg-[var(--wire-fine)]"
        >
          <button
            v-if="coverCounts.failed + coverCounts.canceled > 0"
            type="button"
            class="flex h-9 flex-1 items-center justify-center plate-btn"
            :disabled="coversMutation.isPending.value"
            @click="changeCovers('retry')"
          >
            重试
          </button>
          <button
            v-if="coverCounts.pending + coverCounts.running > 0"
            type="button"
            class="flex h-9 flex-1 items-center justify-center plate-btn text-[var(--text-secondary)]"
            :disabled="coversMutation.isPending.value"
            @click="changeCovers('cancel')"
          >
            停止
          </button>
        </div>
        <p v-if="coversMutation.error.value" role="alert" class="bg-background px-3 py-2 text-[var(--danger-ink)]">
          {{ coversMutation.error.value.message }}
        </p>
      </section>
    </component>
  </DefineCabin>

  <WorkbenchShell
    :context-title="record?.title ?? activeLibrary?.name ?? '…'"
    :context-page="label"
    :context-back-to="overviewRoute"
    context-back-label="概览"
    :cabin-open="cabinOpen"
    cabin-label="控制舱"
    :cabin-badge="attentionTotal"
    :cabin-dirty="settingsDirty"
    :has-cabin="true"
    :dock-tag="isMetadata ? '01' : '02'"
    :dock-label="label"
    :dock-count="record ? record.members.length : null"
    @toggle-cabin="toggleNarrowCabin"
  >
    <template #header>
      <nav aria-label="面包屑" class="flex min-w-0 items-center gap-1.5 text-xs">
        <RouterLink to="/worksets" class="rounded px-1 py-0.5 text-[var(--text-secondary)] hover:bg-muted">工作集</RouterLink>
        <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
        <RouterLink :to="overviewRoute" class="max-w-40 truncate rounded px-1 py-0.5 hover:bg-muted">
          {{ libraryDisplayName ?? '…' }}
        </RouterLink>
        <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
        <span class="px-1 font-medium" aria-current="page">{{ label }}</span>
      </nav>
    </template>

    <template #nav="{ compact, canCollapse, indexMode, toggleCompact, closeIndex }">
      <WorkbenchNav
        :library-id="libraryId"
        :library-name="libraryDisplayName ?? undefined"
        :compact="compact"
        :can-collapse="canCollapse"
        :index-mode="indexMode"
        @toggle-compact="toggleCompact"
        @close-index="closeIndex?.()"
      />
    </template>

    <template #main="{ tier }">
      <section class="flex min-h-0 flex-1 flex-col" :data-testid="`task-page-${operation}`">
        <!-- Settings are the Task's, not the record's: with no record the
             cabin still holds them, and below the wide tier the empty state
             opens it. -->
        <div
          v-if="!recordQuery.isPending.value && !record"
          class="grid min-h-0 flex-1 place-items-center px-6 text-center"
          data-testid="no-record"
        >
          <div class="max-w-sm">
            <h2 class="font-heading text-sm font-semibold">这个媒体库还没有工作集批次</h2>
            <p class="mt-1 text-xs text-[var(--text-secondary)]">回到概览，勾选文件夹后点击“设为工作集批次”，各 Task 共用这批文件夹。</p>
            <div class="mt-3 flex items-center justify-center gap-2">
              <RouterLink :to="overviewRoute" class="text-xs text-[var(--brand-ink)]">返回概览 →</RouterLink>
              <Button v-if="tier === 'mid'" size="xs" variant="outline" data-testid="open-cabin" @click="cabinOpen = true">控制舱</Button>
            </div>
          </div>
        </div>

        <template v-else>
          <OperationHeader
            :title="record?.title ?? label"
            :library-name="libraryDisplayName"
            :operation="op"
            :revision-label="null"
            :generating="Boolean(generationProgress)"
            :can-generate="canGenerate"
            :generate-blocked="generateBlocked"
            :progress="generationProgress"
            :execute-blocked="executeBlocked"
            :canceling="execution.store.canceling"
            :busy="false"
            :carriers="false"
            :tier="tier"
            @generate="generate()"
            @cancel="cancelGeneration()"
            @execute="execute()"
            @cancel-execution="cancelExecution()"
          >
            <Button v-if="tier === 'mid'" size="xs" variant="outline" data-testid="open-cabin" @click="cabinOpen = true">
              控制舱
              <span v-if="attentionTotal > 0" class="font-mono text-[var(--warning-ink)]">{{ attentionTotal }}</span>
            </Button>
          </OperationHeader>

          <!-- One line per notice, as on the conversion page. -->
          <p v-if="planNote" class="workbench-bar substrate-panel text-[var(--warning-ink)]" data-testid="plan-note">{{ planNote }}</p>
          <p v-if="generateError" class="workbench-bar substrate-panel text-[var(--danger-ink)]" role="alert">{{ generateError }}</p>
          <p v-if="executeError" class="workbench-bar substrate-panel text-[var(--danger-ink)]" role="alert">{{ executeError }}</p>
          <p v-if="executionView?.error_message" class="workbench-bar substrate-panel text-[var(--danger-ink)]">{{ executionView.error_message }}</p>

          <!-- The list's own 48px toolbar: its line meets the nav's at y = 88. -->
          <div class="workbench-bar substrate-panel" data-testid="task-toolbar">
            <FilterTabs v-if="!executionView && !isMetadata && planCountTotal" v-model="planTab" :tabs="planTabs" />
            <span class="font-mono text-xs text-[var(--text-secondary)]" data-testid="folder-count">
              {{ record?.members.length ?? 0 }} 个文件夹
            </span>
            <span v-if="isMetadata && planId && !executionView" class="text-xs text-[var(--text-secondary)]" data-testid="metadata-plan-count">
              标签语言 {{ metadataLocaleLabel }} · 将刷新 {{ metadataPlanCounts.run }} 个 · 跳过 {{ metadataPlanCounts.skip }} 个
            </span>
            <span v-if="!isMetadata && !executionView && planCounts.unchanged" class="text-xs text-[var(--text-secondary)]" data-testid="plan-unchanged">
              {{ planCounts.unchanged }} 个名称不变（未显示）
            </span>
          </div>

          <div class="min-h-0 flex-1 overflow-y-auto" data-testid="results-pane">
            <div v-if="executionView" data-testid="execution">
              <p v-if="memberBlock && !memberBlock.attention.length" class="workbench-bar substrate-panel text-[var(--text-secondary)]">
                没有需注意的文件夹。
              </p>
              <RowList
                v-else-if="memberBlock"
                :items="memberBlock.attention"
                :item-key="(member) => member.member_id"
                testid="execution-attention"
              >
                <template #head>
                  <span>状态</span>
                  <span>需注意的文件夹 {{ attentionTotal }}</span>
                  <span />
                </template>
                <template #default="{ item: member }">
                  <Badge :tone="MEMBER_STATUS[member.status].tone" class="justify-self-start">{{ MEMBER_STATUS[member.status].label }}</Badge>
                  <div class="min-w-0 break-words" data-testid="execution-attention-item" :data-member-status="member.status">
                    <span class="font-heading text-sm font-semibold" :title="member.root_path">
                      {{ memberNames.get(member.member_id) ?? member.root_path }}
                    </span>
                    <p v-if="member.error_message" class="mt-0.5 text-[var(--danger-ink)]">{{ member.error_message }}</p>
                    <p v-if="member.inventory_sync_error" class="mt-0.5 text-[var(--warning-ink)]">
                      磁盘结果与媒体库索引未完全同步：{{ member.inventory_sync_error }}
                    </p>
                    <TaskMemberResult
                      v-if="openMembers.has(member.member_id) && worksetId"
                      :workset-id="worksetId"
                      :operation="operation"
                      :execution-id="executionView.execution_id"
                      :member-id="member.member_id"
                    />
                  </div>
                  <Button size="xs" variant="ghost" class="self-start" data-testid="execution-member-open" @click="toggleMember(member.member_id)">
                    {{ openMembers.has(member.member_id) ? '收起' : '详情' }}
                  </Button>
                </template>
              </RowList>
              <p v-if="hiddenAttention > 0" class="px-3 py-2 text-xs text-[var(--text-secondary)] rail:px-4" data-testid="execution-attention-more">
                另有 {{ hiddenAttention }} 个
              </p>
            </div>
            <div v-else data-testid="plan">
              <p v-if="!planId && !generationProgress" class="workbench-bar substrate-panel text-[var(--text-secondary)]">尚未生成计划。</p>
              <p v-else-if="isMetadata && planId" class="workbench-bar substrate-panel text-[var(--text-secondary)]">
                识别计划不逐个列出文件夹；执行后，这里列出需注意的文件夹。
              </p>
              <TaskPlanTable v-else-if="planCountTotal" :components="renameComponents" :members="record?.members" :tab="planTab" :hidden="planHidden" />
            </div>
          </div>
        </template>
      </section>
    </template>

    <template #narrow-detail>
      <ReuseCabin :in-drawer="false" />
    </template>

    <template #detail>
      <ReuseCabin :in-drawer="false" />
    </template>

    <template #detail-modal>
      <Sheet :open="cabinOpen" title="控制舱" @close="closeCabin">
        <ReuseCabin :in-drawer="true" />
      </Sheet>
    </template>
  </WorkbenchShell>
</template>

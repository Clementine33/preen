<script setup lang="ts">
import type { RouteLocationRaw } from 'vue-router'
import type { MemberFilter } from '@/app/route-params'
import type { MemberConclusion } from '@/features/worksets/plan-readers'
import type { ExecutionScope, WorksetMember } from '@/lib/api/types'
import { useQuery } from '@tanstack/vue-query'
import { computed, nextTick, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { readMemberFilter } from '@/app/route-params'
import WorkbenchShell from '@/components/layout/WorkbenchShell.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Sheet } from '@/components/ui/modal'
import { useOperationContext } from '@/composables/use-operation-context'
import { useToast } from '@/composables/use-toast'
import MemberFileSidebar from '@/features/folders/MemberFileSidebar.vue'
import { EXECUTION_STATUS } from '@/features/worksets/execution-labels'
import MemberList from '@/features/worksets/MemberList.vue'
import OperationHeader from '@/features/worksets/OperationHeader.vue'
import {

  memberConclusions,
} from '@/features/worksets/plan-readers'
import WorkbenchNav from '@/features/worksets/WorkbenchNav.vue'
import { useApiClient } from '@/lib/api/client'
import { shorterIdSelection } from '@/lib/api/id-selection'
import { newIdempotencyKey } from '@/lib/utils'
import ExecutionDetailPage from '@/pages/ExecutionDetailPage.vue'
import { useLibraryList } from '@/queries/libraries'
import { currentRecordQueryOptions } from '@/queries/worksets'
import { useWorksetEditorStore } from '@/stores/workset-editor'
import { useWorksetUiStore } from '@/stores/workset-ui'

/**
 * The conversion section of one library's workbench (ADR 0001; ADR 0003).
 *
 * The page addresses the library, never a record id: the library's current
 * conversion record is looked up, and its operation — draft, plan, sessions —
 * is what everything below reads. A library without a record says so and
 * points back to the overview, where a scope is chosen.
 *
 * Detail and edit entries are child routes rendered in the carrier the
 * container chose: inline beside the list on wide, a modal sheet on mid; on
 * narrow, member drill-downs take the main area while execution & settings
 * live in the inline control cabin. A member's file page takes the main area
 * while the list stays mounted behind it, so returning keeps the selection,
 * the filters and the scroll position.
 */
const route = useRoute()
const router = useRouter()
const api = useApiClient()
const ui = useWorksetUiStore()
const editor = useWorksetEditorStore()

const libraryId = computed(() => (route.params.libraryId as string) || '')
const recordQuery = useQuery(() => currentRecordQueryOptions(api, libraryId.value, 'conversion'))
const record = computed(() => recordQuery.data.value?.workset ?? null)
const worksetId = computed(() => record.value?.workset_id ?? null)
const { workspace, generation, execution, executionView, applySession, startGeneration }
  = useOperationContext(worksetId, 'conversion')

const workset = workspace.workset
const operation = workspace.operation
const draft = workspace.draft
const revision = workspace.revision

const members = computed<WorksetMember[]>(() => workset.value?.members ?? [])
// Every jump below is a named route: no page assembles a path from ids and
// names by hand. The list's filter is the one view parameter this subtree
// carries along (ADR 0003), and nothing else is forwarded.
const filter = computed<MemberFilter>(() => readMemberFilter(route.query.filter))
const listQuery = computed(() => (filter.value === 'all'
  ? {}
  : { filter: filter.value }))
const listRoute = computed(() => ({
  name: 'conversion' as const,
  params: { libraryId: libraryId.value },
  query: listQuery.value,
}))
const overviewRoute = computed(() => ({
  name: 'workbench-overview' as const,
  params: { libraryId: libraryId.value },
}))

function gotoOverview() {
  void router.push(overviewRoute.value)
}

/** The list's filter is shareable, so it is the page's own URL parameter. */
function setFilter(next: MemberFilter) {
  void router.replace({
    query: next === 'all'
      ? {}
      : { filter: next },
  })
}
/** A child route is active: it occupies the carrier of this container tier. */
const detailOpen = computed(() => route.meta.carrier === true)
/** Narrow inline cabin hosts execution + global settings routes together. */
const isCabinRoute = computed(() =>
  route.name === 'conversion-execution' || route.name === 'conversion-settings',
)
const isMemberDrilldown = computed(() => detailOpen.value && !isCabinRoute.value)
/** The carrier's own name: a modal sheet, the narrow drill-down and the
 *  desktop breadcrumb all say the same thing, and the folder's name is in the
 *  page itself (the frozen review names it) rather than in three places. */
const carrierTitle = computed(() => (route.meta.title as string | undefined) ?? '详情')
/** The settings belong to the deployment: they open without a record too. */
const settingsOpen = computed(() => route.name === 'conversion-settings')
/** A member's file page takes the main area, not a carrier. */
const filesOpen = computed(() => route.name === 'conversion-member-files')
/** The open member's folder, for the dossier beside its files. */
const filesDirId = computed(() => (filesOpen.value
  ? (members.value.find(item => item.member_id === route.params.memberId)?.dir_id ?? null)
  : null))
const { librariesData } = useLibraryList()
const activeLibrary = computed(() => librariesData.value.find(library => library.id === libraryId.value) ?? null)
const rootPath = computed(() => activeLibrary.value?.root_path ?? null)
const libraryDisplayName = computed(() => record.value?.library?.name ?? activeLibrary.value?.name ?? null)
/** Below the wide tier the dossier is a drawer (mid) or inline cabin (narrow), closed again by any jump. */
const fileDrawerOpen = ref(false)
watch(filesDirId, () => {
  fileDrawerOpen.value = false
})

watch(
  () => worksetId.value,
  () => ui.resetForOperation(),
  { immediate: true },
)

const PENDING: MemberConclusion = {
  tone: 'neutral',
  label: '待规划',
  detail: '尚未生成计划版本。',
  filter: null,
}

/** Every member's conclusion, read from the plan once per revision (one index, not one scan per member). */
const conclusions = computed(() => memberConclusions(revision.value, members.value))

function conclusionFor(member: WorksetMember): MemberConclusion {
  return conclusions.value.get(member.member_id) ?? PENDING
}

async function openMember(memberId: string) {
  await router.push({
    name: 'conversion-member',
    params: { libraryId: libraryId.value, memberId },
    query: listQuery.value,
  })
}

/** A member's files: the shared module, in this workbench's main area. */
async function openMemberFiles(memberId: string) {
  await router.push({
    name: 'conversion-member-files',
    params: { libraryId: libraryId.value, memberId },
    query: listQuery.value,
  })
}

/** A member's Member Result in the current execution session. */
async function openMemberExecution(memberId: string) {
  await router.push({
    name: 'conversion-member-execution',
    params: { libraryId: libraryId.value, memberId },
    query: listQuery.value,
  })
}

async function closeDetail() {
  await router.push(listRoute.value)
  await nextTick()
}

async function toggleSettings() {
  if (settingsOpen.value) {
    await closeDetail()
    return
  }
  await router.push({
    name: 'conversion-settings',
    params: { libraryId: libraryId.value },
    query: listQuery.value,
  })
}

/** Continuing a pending edit: the carrier its session targets. */
function continueEditing() {
  const target = editor.session?.target
  if (!target)
    return
  const params = { libraryId: libraryId.value }
  if (target.kind === 'batch') {
    void router.push({ name: 'conversion-batch-edit', params, query: listQuery.value })
  }
  else {
    void router.push({
      name: 'conversion-member-edit',
      params: { ...params, memberId: target.memberId },
      query: listQuery.value,
    })
  }
}

function startBatchEdit() {
  if (ui.selectionCount === 0)
    return
  ui.freezeBatchList()
  void router.push({
    name: 'conversion-batch-edit',
    params: { libraryId: libraryId.value },
    query: listQuery.value,
  })
}

const sessionMemberCount = computed(() => {
  const target = editor.session?.target
  if (!target)
    return 0
  return target.kind === 'batch'
    ? target.memberIds.length
    : target.kind === 'member'
      ? 1
      : 0
})

/** Members that would plan: the record's members minus the draft's exclusions. */
const participants = computed(() =>
  members.value.length - (draft.value?.document.members ?? []).filter(m => m.excluded).length,
)
/** The task's Participation Limit; the server stays the authority. */
const maxParticipants = computed(() => operation.value?.max_participants ?? null)
const overLimit = computed(() => maxParticipants.value !== null && participants.value > maxParticipants.value)
// Crossing the limit is announced once; the note keeps the reason beside the
// disabled generation after the toast is gone.
const toast = useToast()
watch(overLimit, (over) => {
  if (over)
    toast.show({ text: `参与转换的文件夹有 ${participants.value} 个，超过单次转换上限 ${maxParticipants.value} 个，请用批量修改排除一部分后再生成计划` })
}, { immediate: true })
const canGenerate = computed(() => Boolean(draft.value && operation.value && !operation.value.active_generation && !overLimit.value))
const counts = computed(() => revision.value?.counts ?? operation.value?.current_revision?.counts ?? null)
/** Any live session for this operation, or a start in flight: its own actions
 *  are the only ones offered, and a double click cannot fire two starts. */
const busy = computed(
  () =>
    generation.store.status === 'streaming'
    || Boolean(operation.value?.active_execution)
    || execution.startMutation.isPending.value,
)

/**
 * A planned revision is directly executable — generating the plan was the
 * gate, and nothing here writes files until the user starts a run. Eligibility
 * and the session options (the obsolete-audio handling the settings chose) are
 * the server's; the local rule only decides whether the button may open.
 */
const executeError = ref<string | null>(null)
const generateError = ref<string | null>(null)

const GENERATE_CODES: Record<string, string> = {
  INVALID_POLICY: '设置不完整，无法生成：检查无音效匹配（至少一个非空标签）、其他版本目录与目标输出（编码目标必须填码率）',
  NO_ACTIVE_MEMBERS: '所有文件夹都被排除，至少要恢复一个才能生成',
  TOO_MANY_PARTICIPANTS: '参与的文件夹超过转换的单次上限，请用批量修改排除一部分后再生成',
  SCAN_IN_PROGRESS: '媒体库正在扫描，等扫描结束后再生成',
  EXECUTION_IN_PROGRESS: '该操作已有执行在进行中，等它结束后再生成',
  BUSY: '当前有其他任务或后台维护在进行，稍后再生成',
  VERSION_CONFLICT: '操作版本已变化，请刷新后重试',
  ORPHANED_WORKSET: '媒体库已删除：该记录只读',
  DRAFT_NOT_FOUND: '草稿不存在，请重新加载',
}

/** Why the execution entry is unavailable, in the user's words. */
const EXECUTE_REASONS: Record<string, string> = {
  NOT_CURRENT_REVISION: '该版本已不是当前版本，请刷新后重试',
  DRAFT_CHANGED: '草稿在该版本生成后已改变，需重新生成计划版本',
  INPUT_CHANGED: '文件夹输入已变化，需重新生成计划版本',
  BLOCKED_COMPONENTS: '存在阻塞项，处理后才能执行',
  ALREADY_EXECUTED: '该版本已执行过，需重新生成新版本',
}
const EXECUTE_CODES: Record<string, string> = {
  PLAN_NOT_EXECUTABLE: '该版本当前不可执行',
  EXECUTION_IN_PROGRESS: '该操作已有执行在进行中',
  SCAN_IN_PROGRESS: '媒体库正在扫描，稍后再执行',
  BUSY: '当前有其他任务或后台维护在进行，稍后再执行',
  VERSION_CONFLICT: '操作版本已变化，请刷新后重试',
  IDEMPOTENCY_KEY_REUSED: '该请求与之前的执行冲突，请刷新后重试',
  ORPHANED_WORKSET: '媒体库已删除：该记录只读',
  INVALID_DELETE_MODE: '删除模式无效',
  FILESYSTEM_OPERATION_UNSUPPORTED: '未开始转换：文件系统不支持所需的安全移动',
  FILESYSTEM_PRECHECK_FAILED: '未开始转换：文件系统检查失败',
}

/** Why 执行当前版本 is disabled right now; null when it may start. */
function executionBlocked(selected = false): string | null {
  const op = operation.value
  if (!op?.current_revision || op.active_execution)
    return null
  // The terminal fact outranks the derived ones: once a revision ran, that is
  // the reason it cannot run again, whatever else moved since.
  const ran = op.latest_execution?.plan_id === op.current_revision.plan_id
    ? op.latest_execution
    : null
  if (ran)
    return `该版本已执行（${EXECUTION_STATUS[ran.status]?.label ?? ran.status}），需重新生成新版本`
  if (op.planning_state === 'orphaned')
    return '媒体库已删除：该记录只读'
  if (op.active_generation || op.planning_state === 'planning')
    return '生成中，完成后才能执行'
  if (op.planning_state === 'needs_planning')
    return '草稿已改变，需重新生成计划版本'
  if (!selected && op.current_revision.validation_state === 'stale')
    return '输入已变化，需重新生成计划版本'
  if (op.current_revision.validation_state === 'unavailable')
    return '媒体库不可用，无法校验该版本'
  // Selected execution counts only the selected members' blocked components, checked below.
  if (!selected && (counts.value?.blocked ?? 0) > 0)
    return '存在阻塞项，处理后才能执行'
  return null
}
const executeBlocked = computed(() => executionBlocked())

/** A refused generation start is stated in place, never swallowed. */
async function onGenerate() {
  generateError.value = null
  try {
    await startGeneration()
  }
  catch (error) {
    const apiError = error as { code?: string, message?: string }
    const reason = (apiError.code ? GENERATE_CODES[apiError.code] : undefined) ?? apiError.message ?? '未知错误'
    generateError.value = `无法生成：${reason}`
  }
}

async function startExecution(scope?: ExecutionScope) {
  const op = operation.value
  const planId = op?.current_revision?.plan_id
  if (!worksetId.value || !op || !planId)
    return
  executeError.value = null
  try {
    await execution.start({
      worksetId: worksetId.value,
      operation: 'conversion',
      planId,
      ifMatchVersion: op.version,
      idempotencyKey: newIdempotencyKey(),
      scope,
    })
    await openExecution()
  }
  catch (error) {
    // The refusal is explained against refreshed state; the request is never
    // retried with a fresh key (that would be a second run attempt).
    const apiError = error as { code?: string, details?: string[], message?: string }
    const reasons = (apiError.details ?? []).map(reason => EXECUTE_REASONS[reason] ?? reason)
    const head = apiError.code
      ? (EXECUTE_REASONS[apiError.code] ?? EXECUTE_CODES[apiError.code])
      : undefined
    executeError.value
      = reasons.length > 0
        ? `无法执行：${reasons.join('；')}`
        : `无法执行：${head ?? apiError.message ?? '未知错误'}`
  }
}

/** The selection as the record names it — the scope of a partial run, in the shorter form. */
const selectedScope = computed<ExecutionScope>(() => {
  const { all, ids } = shorterIdSelection(ui.selectedMemberIds, members.value.map(member => member.member_id))
  return all
    ? { all_except_member_ids: ids }
    : { member_ids: ids }
})
const selectedMemberCount = computed(() =>
  members.value.filter(member => ui.selectedMemberIds.has(member.member_id)).length,
)

/** Selected execution checks the server input facts of selected members. */
const selectedExecuteBlocked = computed(() => {
  const global = executionBlocked(true)
  if (global)
    return global
  const view = revision.value
  if (!view || view.plan_id !== operation.value?.current_revision?.plan_id)
    return '计划详情加载中…'
  if (view.members.some(member => ui.selectedMemberIds.has(member.member_id)
    && member.has_components
    && (member.input === 'stale' || member.input === 'missing'))) {
    return '选中文件夹输入已变化，需重新生成计划版本'
  }
  if (view.members.some(member => ui.selectedMemberIds.has(member.member_id)
    && (member.task?.matched.blocked || member.task?.unmatched.blocked))) {
    return '选中文件夹存在阻塞项，处理后才能执行'
  }
  return null
})
const selectedPlanRunnable = computed(() => Boolean(operation.value?.current_revision) && !busy.value && !operation.value?.active_execution && selectedExecuteBlocked.value === null)

async function openExecution() {
  await router.push({
    name: 'conversion-execution',
    params: { libraryId: libraryId.value },
    query: listQuery.value,
  })
}

async function cancelExecution() {
  const active = operation.value?.active_execution
  if (!worksetId.value || !active)
    return
  await execution.cancel(worksetId.value, 'conversion', active.execution_id)
}

// Reload and route-return recovery: re-attach the live session's stream. The
// store refuses an attach while it already streams the same session, so the
// initial start and this effect never double-stream.
watch(
  () => operation.value?.active_execution?.execution_id ?? null,
  (executionId) => {
    if (!executionId || !worksetId.value)
      return
    if (execution.store.status === 'streaming' && execution.store.executionId === executionId)
      return
    execution.attach(worksetId.value, 'conversion', executionId)
  },
  { immediate: true },
)

/** The page in view, for the narrow header context. */
const currentPage = computed(() => {
  if (filesOpen.value)
    return '文件'
  if (detailOpen.value)
    return carrierTitle.value
  return '转换'
})

const narrowDockLabel = computed(() => {
  if (filesOpen.value)
    return '目录文件'
  if (isCabinRoute.value)
    return settingsOpen.value ? '全局设置' : '执行结果'
  if (isMemberDrilldown.value)
    return carrierTitle.value
  return '转换'
})

const narrowDockCount = computed(() => (!filesOpen.value && !detailOpen.value && record.value
  ? members.value.length
  : null))

const narrowCabinOpen = computed(() => (filesOpen.value
  ? fileDrawerOpen.value
  : (record.value ? isCabinRoute.value : settingsOpen.value)))

const cabinReturnRoute = ref<RouteLocationRaw | null>(null)
watch([
  libraryId,
  () => route.name,
], ([, name]) => {
  if (name !== 'conversion-execution' && name !== 'conversion-settings')
    cabinReturnRoute.value = null
})

function toggleNarrowCabin() {
  if (filesOpen.value) {
    fileDrawerOpen.value = !fileDrawerOpen.value
    return
  }
  if (narrowCabinOpen.value) {
    const backTo = cabinReturnRoute.value
    cabinReturnRoute.value = null
    if (backTo)
      void router.push(backTo)
    else
      void closeDetail()
    return
  }
  cabinReturnRoute.value = isMemberDrilldown.value ? route.fullPath : null
  void router.push({
    name: record.value ? 'conversion-execution' : 'conversion-settings',
    params: { libraryId: libraryId.value },
    query: listQuery.value,
  })
}

/** The fixed parent of the current page, never guessed from history. */
const parentLink = computed(() => {
  if (route.name === 'conversion-member-edit') {
    return {
      to: {
        name: 'conversion-member',
        params: { libraryId: libraryId.value, memberId: route.params.memberId },
        query: listQuery.value,
      },
      label: '文件夹详情',
    }
  }
  if (filesOpen.value || detailOpen.value) {
    return { to: listRoute.value, label: '转换' }
  }
  return { to: overviewRoute.value, label: '概览' }
})
</script>

<template>
  <WorkbenchShell
    :context-title="record?.title ?? activeLibrary?.name ?? '…'"
    :context-page="currentPage"
    :context-back-to="parentLink.to"
    :context-back-label="parentLink.label"
    :cabin-open="narrowCabinOpen"
    :cabin-label="filesOpen ? '档案' : '控制舱'"
    :has-cabin="filesOpen ? Boolean(filesDirId) : true"
    dock-tag="03"
    :dock-label="narrowDockLabel"
    :dock-count="narrowDockCount"
    @toggle-cabin="toggleNarrowCabin"
  >
    <template #header>
      <nav aria-label="面包屑" class="flex min-w-0 items-center gap-1.5 text-xs" data-testid="workspace-breadcrumb">
        <RouterLink to="/worksets" class="rounded px-1 py-0.5 text-[var(--text-secondary)] hover:bg-muted">
          工作集
        </RouterLink>
        <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
        <RouterLink :to="overviewRoute" class="max-w-40 truncate rounded px-1 py-0.5 hover:bg-muted">
          {{ libraryDisplayName ?? '…' }}
        </RouterLink>
        <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
        <RouterLink
          :to="listRoute"
          :class="detailOpen || filesOpen ? 'rounded px-1 py-0.5 hover:bg-muted' : 'rounded px-1 py-0.5 font-medium'"
          :aria-current="detailOpen || filesOpen ? undefined : 'page'"
        >
          转换
        </RouterLink>
        <template v-if="detailOpen">
          <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
          <span class="max-w-40 truncate px-1 font-medium text-[var(--text-secondary)]" aria-current="page">
            {{ carrierTitle }}
          </span>
        </template>
        <template v-if="filesOpen">
          <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
          <span class="px-1 font-medium text-[var(--text-secondary)]" aria-current="page">文件</span>
        </template>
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
      <!-- The record is gone or the library has none: the workbench says which
           and offers the one action that makes sense (ADR 0001). -->
      <div
        v-if="!recordQuery.isPending.value && !record && !(tier === 'narrow' && settingsOpen)"
        class="grid min-h-0 flex-1 place-items-center px-6 text-center"
        data-testid="no-record"
      >
        <div class="max-w-sm">
          <h2 class="font-heading text-sm font-semibold">这个媒体库还没有工作集批次</h2>
          <p class="mt-1 text-xs leading-5 text-[var(--text-muted)]">
            回到概览，勾选文件夹后点击“设为工作集批次”，各 Task 共用这批文件夹。
          </p>
          <div class="mt-3 flex items-center justify-center gap-2">
            <Button size="sm" data-testid="goto-overview" @click="gotoOverview">
              返回概览
            </Button>
            <Button v-if="tier !== 'narrow'" variant="outline" size="sm" data-testid="open-conversion-settings" @click="toggleSettings">
              全局设置
            </Button>
          </div>
        </div>
      </div>

      <div class="relative flex min-h-0 flex-1 flex-col">
        <!-- The list is covered, never replaced, while a member's files are
           open: it keeps its layout, and with it the selection, the filters
           and the scroll position. A narrow container shows one layer at
           a time, so an open member drill-down takes the main area there. -->
        <div
          v-show="record && (tier !== 'narrow' || !isMemberDrilldown)"
          class="flex min-h-0 flex-1 flex-col"
        >
          <section aria-label="转换" class="flex min-h-0 flex-1 flex-col">
            <OperationHeader
              :title="record?.title ?? '转换记录'"
              :library-name="libraryDisplayName"
              :operation="operation"
              :revision-label="null"
              :generating="generation.store.status === 'streaming'"
              :can-generate="canGenerate"
              :execute-blocked="executeBlocked"
              :canceling="execution.store.canceling"
              :busy="busy"
              :settings-open="settingsOpen"
              :tier="tier"
              @generate="onGenerate()"
              @cancel="operation?.active_generation && generation.cancel(worksetId!, 'conversion', operation.active_generation.generation_id)"
              @execute="startExecution()"
              @open-execution="openExecution()"
              @open-settings="toggleSettings()"
              @cancel-execution="cancelExecution()"
              @restore-current="undefined"
            />

            <!-- A refused start is stated in place; the request is never
               retried with a fresh key. -->
            <p
              v-if="executeError"
              class="workbench-bar substrate-panel text-[var(--danger-ink)]"
              role="alert"
              data-testid="execute-error"
            >
              {{ executeError }}
            </p>
            <p
              v-if="overLimit"
              class="workbench-bar substrate-panel text-[var(--danger-ink)]"
              role="alert"
              data-testid="participation-count"
            >
              参与 {{ participants }} 个文件夹，超过单次转换上限 {{ maxParticipants }} 个：请用批量修改排除一部分后再生成计划
            </p>
            <p
              v-if="generateError"
              class="workbench-bar substrate-panel text-[var(--danger-ink)]"
              role="alert"
              data-testid="generate-error"
            >
              {{ generateError }}
            </p>

            <div
              v-if="tier !== 'narrow' && ui.selectionCount > 0"
              class="workbench-bar substrate-panel"
              data-testid="batch-toolbar"
            >
              <span class="font-medium">已选 {{ ui.selectionCount }} 个文件夹</span>
              <Button size="xs" variant="outline" data-testid="batch-edit" @click="startBatchEdit">
                批量修改
              </Button>
              <!-- A scoped run still spends this revision. -->
              <Button
                size="xs"
                variant="outline"
                data-testid="execute-selected"
                :disabled="!selectedPlanRunnable"
                :title="selectedPlanRunnable ? '只执行选中的文件夹；未选中的需重新生成计划后执行' : (selectedExecuteBlocked ?? '还没有可执行的计划版本')"
                @click="startExecution(selectedScope)"
              >
                仅执行选中（{{ selectedMemberCount }}）
              </Button>
              <Button size="xs" variant="ghost" @click="ui.clearSelection()">清除选择</Button>
            </div>

            <div
              v-if="editor.session && editor.isDirty && sessionMemberCount > 0"
              class="workbench-bar substrate-panel"
              data-testid="edit-session-bar"
            >
              <span class="font-medium">
                正在编辑：{{ sessionMemberCount }} 个文件夹
              </span>
              <Badge :tone="editor.isDirty ? 'warning' : 'neutral'">{{ editor.isDirty ? '有未应用修改' : '无修改' }}</Badge>
              <Button
                size="xs"
                variant="outline"
                :disabled="!editor.isDirty || editor.session.applying"
                data-testid="continue-editing"
                @click="continueEditing"
              >
                继续编辑
              </Button>
              <Button
                size="xs"
                :disabled="!editor.isDirty || editor.session.applying"
                data-testid="apply-session"
                @click="applySession()"
              >
                应用
              </Button>
              <Button size="xs" variant="ghost" data-testid="discard-session" @click="editor.close()">放弃修改</Button>
            </div>

            <MemberList
              v-if="draft"
              class="min-h-0 flex-1"
              :members="members"
              :draft="draft.document"
              :selected-ids="ui.selectedMemberIds"
              :hidden-selected-count="ui.hiddenSelectedCount"
              :filter="filter"
              :search="ui.search"
              :conclusion-for="conclusionFor"
              :execution-scope="executionView ? (executionView.selected_member_ids ?? []) : null"
              :open-id="typeof route.params.memberId === 'string' ? route.params.memberId : null"
              @toggle="ui.toggleMember($event)"
              @toggle-all="ui.toggleAllVisible($event)"
              @open="openMember($event)"
              @open-execution="openMemberExecution($event)"
              @files="openMemberFiles($event)"
              @update:filter="setFilter"
              @update:search="ui.setSearch($event)"
            />
            <p v-else-if="record" class="workbench-bar substrate-panel text-[var(--text-muted)]">加载中…</p>
          </section>
        </div>

        <!-- Narrow: member drill-downs take the main area, one layer at a time.
           Execution & settings live inside #narrow-detail instead. -->
        <div v-if="tier === 'narrow' && isMemberDrilldown && record" class="min-h-0 flex-1 overflow-y-auto">
          <RouterView />
        </div>

        <!-- A member's file page: the shared module, drawn over the list. It is
           the only RouterView for this route, so the page mounts exactly once. -->
        <div v-if="record && filesOpen" class="absolute inset-0 z-10 flex min-h-0 flex-col substrate">
          <RouterView v-slot="{ Component }">
            <component
              :is="Component"
              v-if="Component"
              :tier="tier"
              @open-sidebar="fileDrawerOpen = true"
            />
          </RouterView>
        </div>
      </div>
    </template>

    <!-- Narrow inline Control Cabin / File Dossier -->
    <template #narrow-detail>
      <MemberFileSidebar
        v-if="filesOpen && filesDirId"
        :library-id="libraryId"
        :dir-id="filesDirId"
        :root-path="rootPath"
        :in-drawer="false"
        :folder-actions="false"
      />
      <div v-else class="flex min-h-0 flex-1 flex-col">
        <div
          v-if="record"
          class="grid h-10 shrink-0 grid-cols-2 border-b border-[var(--wire-fine)] bg-card"
          role="tablist"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="route.name === 'conversion-execution'"
            data-testid="cabin-tab-execution"
            class="flex items-center justify-center border-b-2 text-xs transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :class="route.name === 'conversion-execution'
              ? 'border-[var(--invert-bg)] font-medium text-foreground'
              : 'border-transparent text-[var(--text-secondary)] hover:bg-muted/60'"
            @click="openExecution()"
          >
            执行结果
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="settingsOpen"
            data-testid="cabin-tab-settings"
            class="flex items-center justify-center border-b-2 text-xs transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :class="settingsOpen
              ? 'border-[var(--invert-bg)] font-medium text-foreground'
              : 'border-transparent text-[var(--text-secondary)] hover:bg-muted/60'"
            @click="settingsOpen ? undefined : toggleSettings()"
          >
            全局设置
          </button>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto">
          <RouterView />
        </div>
      </div>
    </template>

    <!-- With no folder open, the detail column shows the status page; with
         one open, the same folder dossier the overview's files view shows. -->
    <template #detail>
      <MemberFileSidebar
        v-if="filesOpen && filesDirId"
        :library-id="libraryId"
        :dir-id="filesDirId"
        :root-path="rootPath"
        :folder-actions="false"
      />
      <RouterView v-if="!filesOpen" />
      <ExecutionDetailPage v-if="!detailOpen && !filesOpen && record" />
    </template>

    <template #detail-modal>
      <Sheet :open="detailOpen" :title="carrierTitle" @close="closeDetail">
        <RouterView />
      </Sheet>
      <Sheet
        v-if="filesOpen && filesDirId"
        :open="fileDrawerOpen"
        title="文件夹档案"
        @close="fileDrawerOpen = false"
      >
        <MemberFileSidebar
          :library-id="libraryId"
          :dir-id="filesDirId"
          :root-path="rootPath"
          :in-drawer="true"
          :folder-actions="false"
        />
      </Sheet>
    </template>

    <template #bottom="{ tier }">
      <div
        v-if="tier === 'narrow' && record && !filesOpen && !detailOpen && ui.selectionCount > 0"
        class="flex shrink-0 flex-col gap-2 edge-top substrate-panel px-4 py-2.5"
        data-testid="batch-toolbar"
      >
        <div class="flex items-center gap-2.5">
          <div class="h-4 w-1 shrink-0 bg-[var(--ring)]" aria-hidden="true" />
          <span class="min-w-0 flex-1 truncate text-xs font-medium">已选 {{ ui.selectionCount }} 个文件夹</span>
          <Button class="h-9 shrink-0 px-2" size="xs" variant="ghost" @click="ui.clearSelection()">
            清除选择
          </Button>
        </div>
        <div class="grid grid-cols-2 gap-2">
          <Button class="h-9" size="sm" variant="outline" data-testid="batch-edit" @click="startBatchEdit">
            批量修改
          </Button>
          <Button
            class="h-9"
            size="sm"
            variant="outline"
            data-testid="execute-selected"
            :disabled="!selectedPlanRunnable"
            :title="selectedPlanRunnable ? '只执行选中的文件夹；未选中的需重新生成计划后执行' : (selectedExecuteBlocked ?? '还没有可执行的计划版本')"
            @click="startExecution(selectedScope)"
          >
            仅执行选中（{{ selectedMemberCount }}）
          </Button>
        </div>
      </div>
    </template>
  </WorkbenchShell>
</template>

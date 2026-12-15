<script setup lang="ts">
import type { RouteLocationRaw } from 'vue-router'
import type { PlanFolderCounts } from '@/features/worksets/plan-readers'
import type { ExecutionView, Operation, PlanningState, WorksetMember } from '@/lib/api/types'
import { Folder } from '@lucide/vue'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { EXECUTION_STATUS, MEMBER_COUNT_ORDER, MEMBER_STATUS, TONE_INK } from '@/features/worksets/execution-labels'
import { sessionFailureText } from '@/features/worksets/session-failure'

/**
 * The conversion's status page, drawn as precision-grid plates like the
 * library control cabin. The OPERATION plate carries the planning state, the
 * operation version, the per-folder plan counts and the stale / failed /
 * generating notices — blocking, unmet-target and stale notices are never
 * hidden for density. The EXECUTION plate carries the live progress and the
 * observed result of one execution session, read as
 * Member Results (the `view=members` shape): the session's progress, how many
 * members ended in each state, and only the exceptions — failed, canceled,
 * running or with an inventory warning — capped at what the server sent. A
 * member's own components and files live on its own page, linked from here, so
 * this panel's size does not depend on how many members ran.
 */
const props = defineProps<{
  /** The session of the revision in view; null when it has not run. */
  view: ExecutionView | null
  /** The operation aggregate; absent leaves out the OPERATION plate. */
  operation?: Operation | null
  /** Per-folder plan counts of the revision being shown, when it has one. */
  counts?: PlanFolderCounts | null
  validationState?: string | null
  /** The record's members, to name a folder the way the user chose it. */
  members?: WorksetMember[]
  /** Builds the member execution page's link; absent renders plain text. */
  memberRoute?: (memberId: string) => RouteLocationRaw
  /**
   * Stacked in a Task cabin: the host column owns the gutter, the host's
   * centre pane lists the exceptions, whose names can be long, and the member
   * counts stand for the progress, so the component/operation row is left out.
   */
  embedded?: boolean
}>()

const { warning: WARN, danger: DANGER, info: INFO, brand: BRAND, neutral: MUTED } = TONE_INK

const status = computed(() => {
  const state = props.view ? EXECUTION_STATUS[props.view.status] : null
  return state
    ? { label: state.label, ink: TONE_INK[state.tone] }
    : null
})

// A plan is only an intention: success green is kept for what has actually run.
const PLANNING: Record<PlanningState, { label: string, ink: string }> = {
  unplanned: { label: '待规划', ink: MUTED },
  planning: { label: '规划中', ink: BRAND },
  planned: { label: '已规划', ink: INFO },
  needs_planning: { label: '需重新规划', ink: WARN },
  orphaned: { label: '媒体库已删除（只读）', ink: DANGER },
}

const planning = computed(() => (props.operation ? PLANNING[props.operation.planning_state] : null))

/** Only the plan statuses some folder has; a zero says nothing. */
const facts = computed(() => {
  const c = props.counts
  return c
    ? [
        { label: '有变化', value: c.changed, ink: INFO },
        { label: '目标未满足', value: c.unmet, ink: `font-semibold ${WARN}` },
        { label: '阻塞', value: c.blocked, ink: `font-semibold ${DANGER}` },
        { label: '无变化', value: c.unchanged, ink: '' },
      ].filter(fact => fact.value > 0)
    : []
})

const validationWarning = computed(() => {
  if (props.validationState === 'stale')
    return '输入已变化，当前版本需要重新规划后才能执行'
  if (props.validationState === 'unavailable')
    return '媒体库不可用，无法校验当前版本'
  return null
})

function shortPath(path: string): string {
  const parts = path.split('/')
  return parts.length <= 2
    ? path
    : `…/${parts.slice(-2).join('/')}`
}

const names = computed(() => new Map((props.members ?? []).map(member => [member.member_id, member.folder_name])))
function memberName(memberId: string, rootPath: string): string {
  return names.value.get(memberId) ?? shortPath(rootPath)
}

const memberBlock = computed(() => props.view?.members ?? null)
/** Only the states some member is in; a zero says nothing. */
const memberCounts = computed(() => MEMBER_COUNT_ORDER.filter(key => (memberBlock.value?.counts[key] ?? 0) > 0))
const hiddenAttention = computed(() => Math.max(0, (memberBlock.value?.attention_total ?? 0) - (memberBlock.value?.attention.length ?? 0)))

/**
 * What this session covered, when it was scoped. A revision still runs once, so
 * a scoped run spends it: the folders it left out are not pending here, they are
 * the next plan's work, and the panel has to say so rather than let the reader
 * find out from a missing card.
 */
const scope = computed(() => {
  const selected = props.view?.selected_member_ids ?? []
  const total = props.members?.length ?? 0
  if (selected.length === 0 || total === 0 || selected.length >= total)
    return null
  return { selected: selected.length, total }
})
</script>

<template>
  <section aria-label="执行结果" class="space-y-4 text-xs" :class="embedded ? '' : 'p-4'" data-testid="execution-panel">
    <div v-if="operation" class="plate" data-testid="operation-cabin">
      <div class="strip">
        <span class="strip-name lbl">PLAN</span>
        <span class="lbl lbl-xs">v{{ operation.version }}</span>
      </div>

      <div class="bg-background px-3 py-2.5">
        <span class="lbl lbl-xs block">状态</span>
        <span class="mt-0.5 block text-sm font-medium" :class="planning?.ink" data-testid="operation-state">{{ planning?.label }}</span>
      </div>

      <div v-if="facts.length" class="flex gap-px bg-[var(--wire-fine)] text-center" data-testid="operation-counts">
        <div v-for="fact in facts" :key="fact.label" class="flex-1 bg-background py-2.5">
          <span class="lbl lbl-xs block">{{ fact.label }}</span>
          <span class="plate-value font-medium" :class="fact.ink">{{ fact.value }}</span>
        </div>
      </div>

      <div v-if="validationWarning" class="plate-note" data-testid="validation-warning">
        {{ validationWarning }}
      </div>
      <div v-if="operation.latest_generation?.status === 'failed'" class="bg-background px-3 py-2 text-[var(--danger-ink)]">
        上次生成失败：{{ sessionFailureText(operation.latest_generation.error_code, operation.latest_generation.error_message) }}
      </div>
      <div v-if="operation.active_generation" class="bg-background px-3 py-2 text-[var(--text-secondary)]">
        生成中：{{ operation.active_generation.completed_roots }}/{{ operation.active_generation.total_roots }}
      </div>
    </div>

    <div class="plate">
      <div class="strip">
        <span class="strip-name lbl">EXECUTION</span>
      </div>

      <div v-if="!view" class="bg-background px-3 py-2.5 text-[var(--text-muted)]" data-testid="execution-empty">
        当前版本没有执行记录。
      </div>

      <template v-else>
        <div class="bg-background px-3 py-2.5">
          <span class="lbl lbl-xs block">状态</span>
          <span class="mt-0.5 block text-sm font-medium" :class="status?.ink" data-testid="execution-status">{{ status?.label }}</span>
        </div>
        <div v-if="!embedded" class="grid grid-cols-3 gap-px bg-[var(--wire-fine)]" data-testid="execution-progress">
          <div class="bg-background px-3 py-2.5">
            <span class="lbl lbl-xs block">组件</span>
            <span class="plate-value font-medium">{{ view.completed_components }}/{{ view.total_components }}</span>
          </div>
          <div class="bg-background px-3 py-2.5">
            <span class="lbl lbl-xs block">操作</span>
            <span class="plate-value font-medium">{{ view.completed_operations }}/{{ view.total_operations }}</span>
          </div>
          <div class="bg-background px-3 py-2.5">
            <span class="lbl lbl-xs block">删除方式</span>
            <span class="mt-0.5 block text-sm font-medium">{{ view.options?.delete_mode === 'hard' ? '硬删除' : '软删除' }}</span>
          </div>
        </div>

        <div v-if="view.error_code" class="bg-background px-3 py-2 text-[var(--danger-ink)]" role="alert" data-testid="execution-error">
          执行失败：{{ sessionFailureText(view.error_code, view.error_message) }}
        </div>
        <div v-if="view.status === 'interrupted'" class="bg-background px-3 py-2 text-[var(--danger-ink)]">
          执行被后端中断（进程重启）：已完成的组件结果保留，未执行的操作保持磁盘原样。需重新生成并确认新版本才能继续。
        </div>
        <div v-else-if="view.status === 'canceled'" class="bg-background px-3 py-2 text-[var(--warning-ink)]">
          执行已取消：已完成的组件结果保留，未执行的操作保持磁盘原样。
        </div>
        <div v-if="scope" class="plate-note" data-testid="execution-scope" role="status">
          本次只执行了选中的 {{ scope.selected }} 个文件夹（记录共 {{ scope.total }} 个）；其余文件夹需重新生成计划后执行。
        </div>

        <ul
          v-if="memberBlock && memberCounts.length"
          class="flex gap-px bg-[var(--wire-fine)] text-center"
          aria-label="成员执行状态"
          data-testid="execution-member-counts"
        >
          <li v-for="key in memberCounts" :key="key" class="flex-1 bg-background py-2.5">
            <span class="lbl lbl-xs block">{{ MEMBER_STATUS[key].label }}</span>
            <span
              class="plate-value font-medium"
              :class="TONE_INK[MEMBER_STATUS[key].tone]"
              :data-testid="`execution-count-${key}`"
            >{{ memberBlock.counts[key] }}</span>
          </li>
        </ul>
        <ul v-if="!embedded && memberBlock && memberBlock.attention.length > 0" class="grid gap-px bg-[var(--wire-fine)]" data-testid="execution-attention">
          <li
            v-for="member in memberBlock.attention"
            :key="member.member_id"
            class="bg-background px-3 py-2.5"
            data-testid="execution-attention-item"
            :data-member-status="member.status"
          >
            <div class="flex items-start gap-2.5">
              <Folder class="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              <RouterLink
                v-if="memberRoute"
                :to="memberRoute(member.member_id)"
                class="min-w-0 flex-1 line-clamp-2 break-words font-heading text-sm font-semibold leading-relaxed hover:underline"
                :title="member.root_path"
                data-testid="execution-member-name"
              >
                {{ memberName(member.member_id, member.root_path) }}
              </RouterLink>
              <span
                v-else
                class="min-w-0 flex-1 line-clamp-2 break-words font-heading text-sm font-semibold leading-relaxed"
                :title="member.root_path"
                data-testid="execution-member-name"
              >
                {{ memberName(member.member_id, member.root_path) }}
              </span>
              <Badge :tone="MEMBER_STATUS[member.status].tone" class="shrink-0" data-testid="execution-member-status">
                {{ MEMBER_STATUS[member.status].label }}
              </Badge>
            </div>
            <p v-if="member.error_message" class="mt-1 pl-6.5 text-xs text-[var(--danger-ink)]">{{ member.error_message }}</p>
            <p v-if="member.inventory_sync_error" class="mt-1 pl-6.5 text-xs text-[var(--warning-ink)]" data-testid="execution-inventory-warning">
              磁盘结果与媒体库索引未完全同步：{{ member.inventory_sync_error }}
            </p>
          </li>
        </ul>
        <p v-if="!embedded && hiddenAttention > 0" class="bg-background px-3 py-2 text-[var(--text-secondary)]" data-testid="execution-attention-more">
          另有 {{ hiddenAttention }} 个
        </p>
      </template>
    </div>
  </section>
</template>

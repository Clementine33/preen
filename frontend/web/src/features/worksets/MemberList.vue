<script setup lang="ts">
import type { Virtualizer } from '@tanstack/vue-virtual'
import type { MemberFilter } from '@/app/route-params'
import type { MemberConclusion } from '@/features/worksets/plan-readers'
import type { OperationDraftDocument, WorksetMember } from '@/lib/api/types'
import { FolderOpen, ListChecks } from '@lucide/vue'
import { observeElementOffset, useVirtualizer } from '@tanstack/vue-virtual'
import { computed, ref } from 'vue'
import { Badge } from '@/components/ui/badge'
import { OVERRIDE_UNITS } from '@/features/worksets/draft-intents'

const props = defineProps<{
  members: WorksetMember[]
  draft: OperationDraftDocument
  selectedIds: Set<string>
  hiddenSelectedCount: number
  filter: MemberFilter
  search: string
  conclusionFor: (member: WorksetMember) => MemberConclusion
  /**
   * The current revision's execution scope: `null` when it has no execution
   * session, `[]` for a whole-revision run, else the member ids it covered.
   * Only members in scope offer 执行结果.
   */
  executionScope?: string[] | null
  /** The member whose review is open beside the list; its row carries the bar. */
  openId?: string | null
}>()
const emit = defineEmits<{
  /** Opening a member's files: the shared file module, in this workbench. */
  'files': [memberId: string]
  'toggle': [memberId: string]
  'toggleAll': [ids: string[]]
  'open': [memberId: string]
  'openExecution': [memberId: string]
  'update:filter': [value: MemberFilter]
  'update:search': [value: string]
}>()
/**
 * The operation's member list.
 *
 * Clicking a row body opens the member (view), the checkbox only selects:
 * the open member is marked by a left bar, never a fill, which is selection's.
 * selection never drills in and viewing never selects. Filtering never
 * clears the selection, and a filter that hides selected rows reports how many
 * are hidden so "修改 N 个文件夹" never counts invisible names.
 *
 * Rows are virtualized because a record can hold thousands of folders. A row
 * wraps its name and path, so its height is measured per row rather than fixed;
 * ROW_ESTIMATE only seeds the scroll extent until a row has been drawn.
 */
const ROW_ESTIMATE = 56
const OVERSCAN = 8

const FILTERS: { value: MemberFilter, label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'change', label: '有变化' },
  { value: 'warn', label: '未满足' },
  { value: 'blocked', label: '阻塞' },
  { value: 'source_conflict', label: '源竞争' },
  { value: 'excluded', label: '已排除' },
]

const scopeSet = computed(() => (props.executionScope?.length
  ? new Set(props.executionScope)
  : null))
function hasExecutionResult(member: WorksetMember): boolean {
  return props.executionScope != null && (scopeSet.value === null || scopeSet.value.has(member.member_id))
}

const excluded = computed(() => {
  const set = new Set<string>()
  for (const record of props.draft.members) {
    if (record.excluded)
      set.add(record.member_id)
  }
  return set
})

// A single member reads `member` from readUnit exactly when one unit's override is defined.
const overridden = computed(() => {
  const set = new Set<string>()
  for (const record of props.draft.members) {
    if (OVERRIDE_UNITS.some(unit => record.overrides?.[unit] !== undefined))
      set.add(record.member_id)
  }
  return set
})

const visible = computed(() =>
  props.members.filter((member) => {
    const query = props.search.trim().toLowerCase()
    if (query && !member.folder_name.toLowerCase().includes(query) && !member.rel_path.toLowerCase().includes(query)) {
      return false
    }
    switch (props.filter) {
      case 'excluded':
        return excluded.value.has(member.member_id)
      case 'source_conflict':
      case 'change':
      case 'warn':
      case 'blocked':
        return props.conclusionFor(member).filter === props.filter
      default:
        return true
    }
  }),
)

const scrollEl = ref<HTMLElement | null>(null)
const virtualizer = useVirtualizer(
  computed(() => ({
    count: visible.value.length,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => ROW_ESTIMATE,
    overscan: OVERSCAN,
    // A mounted list is hidden behind narrow member details. The library's
    // scroll-settle timer can then read scrollTop=0 from display:none, losing
    // the return position. Keep the last visible offset while it has no layout.
    observeElementOffset: (instance: Virtualizer<HTMLElement, Element>, report) => observeElementOffset(instance, (offset, scrolling) => {
      if (instance.scrollElement?.offsetHeight)
        report(offset, scrolling)
    }),
    getItemKey: (index: number) => visible.value[index]?.member_id ?? index,
  })),
)

// One stable callback: an inline arrow is a new ref every render, which would
// re-measure on each pass and feed the virtualizer's own updates back in.
function measureRow(el: unknown): void {
  virtualizer.value.measureElement(el as Element | null)
}

const rows = computed(() =>
  virtualizer.value.getVirtualItems().flatMap((row) => {
    const member = visible.value[row.index]
    return member
      ? [
          { row, member },
        ]
      : []
  }),
)

const visibleIds = computed(() => visible.value.map(m => m.member_id))
const allVisibleSelected = computed(
  () => visibleIds.value.length > 0 && visibleIds.value.every(id => props.selectedIds.has(id)),
)

/**
 * Whether a member carries any setting of its own. Which units are overridden
 * is the detail view's job: in the list a single 默认／已修改 state says what
 * the user needs to know without five unreadable per-unit tags.
 */
// The row body opens the member; its own controls (the name button included) act for themselves.
function openFromRow(event: MouseEvent, memberId: string): void {
  if (!(event.target as Element).closest('button, label, input, a'))
    emit('open', memberId)
}

function hasOverride(member: WorksetMember): boolean {
  return overridden.value.has(member.member_id)
}
</script>

<template>
  <div class="@container flex min-h-0 flex-col bg-card">
    <!-- Filter & search bar matching the overview toolbar; the select-all control
         sits in the precision column header below so it aligns with every row. -->
    <div
      class="workbench-bar substrate-panel"
      data-testid="member-toolbar"
    >
      <input
        :value="search"
        type="search"
        placeholder="搜索文件夹"
        aria-label="搜索文件夹"
        class="field-input w-full basis-full text-[length:var(--input-font)]! rail:w-auto rail:max-w-72 rail:flex-1 rail:basis-auto rail:text-xs!"
        @input="emit('update:search', ($event.target as HTMLInputElement).value)"
      >
      <div class="w-full overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden rail:w-auto rail:max-w-full">
        <div
          class="inline-flex flex-nowrap border border-[var(--wire-control)] bg-background"
          role="group"
          aria-label="筛选"
        >
          <button
            v-for="item in FILTERS"
            :key="item.value"
            type="button"
            class="h-7 px-2 text-xs whitespace-nowrap transition-colors focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-[var(--wire-strong)]"
            :class="filter === item.value
              ? 'font-semibold text-foreground shadow-[inset_0_-2px_0_var(--invert-bg)]'
              : 'text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)]'"
            :aria-pressed="filter === item.value"
            @click="emit('update:filter', item.value)"
          >
            {{ item.label }}
          </button>
        </div>
      </div>
      <span class="ml-auto hidden shrink-0 font-mono text-xs tabular-nums text-[var(--text-secondary)] rail:inline">
        {{ visible.length }} / {{ members.length }}
      </span>
      <span v-if="hiddenSelectedCount > 0" class="basis-full text-xs text-[var(--text-muted)]" data-testid="hidden-selection">
        另有 {{ hiddenSelectedCount }} 个已选文件夹被筛选隐藏
      </span>
    </div>

    <div
      class="grid h-9 shrink-0 grid-cols-[44px_minmax(0,1fr)_auto] items-center border-b border-[var(--wire-strong)] bg-muted/35 px-2 text-xs font-medium text-muted-foreground rail:px-4 @[641px]:grid-cols-[38px_minmax(0,1fr)_148px_104px]"
    >
      <label class="flex h-full w-full cursor-pointer items-center justify-center @[641px]:justify-start">
        <input
          type="checkbox"
          class="size-4 rail:size-3.5"
          aria-label="全选当前筛选结果"
          title="全选当前筛选结果"
          :checked="allVisibleSelected"
          @change="emit('toggleAll', visibleIds)"
        >
      </label>
      <div class="min-w-0 truncate">
        <span class="hidden rail:inline">文件夹</span>
        <span class="rail:hidden font-mono tabular-nums">共 {{ visible.length }} / {{ members.length }} 个文件夹</span>
      </div>
      <span class="hidden @[641px]:block">状态</span>
      <span class="hidden text-right @[641px]:block">操作</span>
    </div>

    <div ref="scrollEl" class="min-h-0 flex-1 overflow-y-auto overflow-x-hidden" data-testid="member-scroller">
      <ul
        role="list"
        aria-label="工作集成员与转换结论"
        class="relative m-0 w-full list-none p-0"
        :style="{ height: `${virtualizer.getTotalSize()}px` }"
      >
        <li
          v-for="{ row, member } in rows"
          :key="member.member_id"
          :ref="measureRow"
          :data-index="row.index"
          :aria-posinset="row.index + 1"
          :aria-setsize="visible.length"
          :style="{ transform: `translateY(${row.start}px)` }"
          class="absolute top-0 left-0 grid min-h-14 w-full cursor-pointer grid-cols-[44px_minmax(0,1fr)_auto] items-center gap-y-1 border-b border-transparent px-2 py-2 transition-colors hover:border-border hover:bg-accent/45 rail:px-4 @[641px]:grid-cols-[38px_minmax(0,1fr)_148px_104px] @[641px]:gap-y-0 @[641px]:py-1.5"
          :class="{ 'bg-accent/30': selectedIds.has(member.member_id) }"
          :aria-current="member.member_id === openId ? 'true' : undefined"
          data-testid="member-row"
          @click="openFromRow($event, member.member_id)"
        >
          <span
            v-if="member.member_id === openId"
            class="absolute inset-y-0 left-0 w-[3px] bg-[var(--invert-bg)]"
            aria-hidden="true"
            data-testid="member-open-bar"
          />
          <label class="col-start-1 row-span-2 row-start-1 flex h-full w-full cursor-pointer items-center justify-center @[641px]:row-span-1 @[641px]:justify-start">
            <input
              type="checkbox"
              class="size-4 rail:size-3.5"
              :checked="selectedIds.has(member.member_id)"
              :aria-label="`选择 ${member.folder_name}`"
              @change="emit('toggle', member.member_id)"
            >
          </label>

          <div class="col-start-2 row-start-1 flex min-w-0 items-center gap-2 pr-2">
            <div class="min-w-0 flex-1">
              <button
                type="button"
                class="block w-full text-left font-heading text-sm leading-5 text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                :class="member.member_id === openId ? 'font-medium' : 'font-normal'"
                :title="member.folder_path"
                data-testid="member-open"
                @click="emit('open', member.member_id)"
              >
                <span class="line-clamp-3 [overflow-wrap:anywhere]">{{ member.folder_name }}</span>
              </button>
              <span
                v-if="member.rel_path.lastIndexOf('/') > 0"
                class="block truncate text-xs leading-4 text-[var(--text-muted)]"
                :title="member.folder_path"
              >
                {{ member.rel_path.slice(0, member.rel_path.lastIndexOf('/')) }}
              </span>
            </div>
          </div>

          <div
            class="col-start-2 row-start-2 flex flex-wrap items-center gap-1.5 pl-6 @[641px]:col-start-3 @[641px]:row-start-1 @[641px]:pr-2 @[641px]:pl-0"
          >
            <Badge :tone="conclusionFor(member).tone" :title="conclusionFor(member).detail">
              {{ conclusionFor(member).label }}
            </Badge>
            <!-- Only the exception is marked: a folder on the defaults carries no chip. -->
            <Badge v-if="hasOverride(member)" tone="brand" data-testid="member-override-state">已修改</Badge>
          </div>

          <!-- The member's files: the shared file module, opened inside this
               workbench (ADR 0001). -->
          <div
            class="col-start-3 row-span-2 row-start-1 flex items-center justify-end gap-0.5 @[641px]:col-start-4 @[641px]:row-span-1"
          >
            <button
              type="button"
              class="flex size-10 items-center justify-center rounded-none text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none rail:size-8"
              :aria-label="`打开 ${member.folder_name} 的文件`"
              title="当前文件"
              data-testid="member-files"
              @click="emit('files', member.member_id)"
            >
              <FolderOpen class="size-4" aria-hidden="true" />
            </button>
            <button
              v-if="hasExecutionResult(member)"
              type="button"
              class="flex size-10 items-center justify-center rounded-none text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none rail:size-8"
              :aria-label="`查看 ${member.folder_name} 的执行结果`"
              title="执行结果"
              data-testid="member-execution"
              @click="emit('openExecution', member.member_id)"
            >
              <ListChecks class="size-4" aria-hidden="true" />
            </button>
          </div>
        </li>
      </ul>
      <p v-if="visible.length === 0" class="px-3 py-8 text-center text-xs text-[var(--text-muted)]">
        没有符合当前筛选的文件夹。
      </p>
    </div>
  </div>
</template>

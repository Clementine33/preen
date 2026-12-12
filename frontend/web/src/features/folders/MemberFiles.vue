<script setup lang="ts">
import type { ContainerTier } from '@/composables/use-container-tier'
import type { FileOperation, FileOperationResult, TreeNode } from '@/lib/api/types'
import { AlertTriangle, ChevronsDownUp, ChevronsUpDown, FolderInput, PanelRightOpen, Pencil, RefreshCw, Trash2, X } from '@lucide/vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import Modal from '@/components/ui/modal/Modal.vue'
import { useToast } from '@/composables/use-toast'
import { itemStatusText, refreshText, requestRefusalText } from '@/features/folders/file-ops'
import MemberTree from '@/features/folders/MemberTree.vue'
import MemberWorkCard from '@/features/folders/MemberWorkCard.vue'
import PlanReviewTree from '@/features/folders/PlanReviewTree.vue'
import { joinCopyPath } from '@/features/folders/tree-stats'
import { ApiError, useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { CONVERSION, MEMBER_ROOT_TARGET } from '@/lib/api/types'
import {
  fileOperationMutationOptions,
  memberTreeQueryOptions,
  refreshMemberTreeMutationOptions,
  useLibraryList,
} from '@/queries/libraries'
import { currentRecordQueryOptions, operationQueryOptions } from '@/queries/worksets'

/**
 * The shared current-files page (ADR 0001).
 *
 * One page, two entries: the overview browses a member by the directory identity
 * in its address, and a conversion member resolves that same identity from its
 * stable member id. The module receives (library, member path, where to go back to) and owns
 * reading, refreshing, selecting and modifying the files inside that member —
 * it never reads a conversion draft or interprets a plan (ADR 0001).
 *
 * The plan review is a *view of this same page* on the conversion entry only:
 * it renders the frozen plan, is read-only, and switching back to 当前文件 is
 * what enables modification.
 */
withDefaults(
  defineProps<{
    /** Hosted inside OverviewPage's 380px right dossier / drawer layout. */
    hostedSidebar?: boolean
    tier?: ContainerTier
  }>(),
  {
    hostedSidebar: false,
    tier: 'wide',
  },
)

const emit = defineEmits<{
  openSidebar: []
}>()

const api = useApiClient()
const queryClient = useQueryClient()
const route = useRoute()
const router = useRouter()
const libraryId = computed(() => (route.params.libraryId as string) || '')

// The member is addressed differently by the two entries and resolved here
// once: the conversion entry carries a stable member id and resolves its
// directory identity from the record, the overview carries that identity in the
// address itself. Neither address names a directory: the path it stands for
// comes back with the tree (ADR 0003).
const memberId = computed(() => (route.params.memberId as string) || null)
const recordQuery = useQuery(() => currentRecordQueryOptions(api, libraryId.value, CONVERSION))
const record = computed(() => recordQuery.data.value?.workset ?? null)
const member = computed(() =>
  memberId.value
    ? (record.value?.members.find(item => item.member_id === memberId.value) ?? null)
    : null,
)
const dirId = computed(() =>
  memberId.value
    ? (member.value?.dir_id ?? null)
    : ((route.params.dirId as string) || null),
)
const worksetId = computed(() => (memberId.value
  ? (record.value?.workset_id ?? null)
  : null))
// A member link that no longer resolves against the current record: it was
// replaced by another page, and the only honest thing to offer is the way back
// to the conversion entry.
const recordChanged = computed(
  () => Boolean(memberId.value) && recordQuery.isSuccess.value && member.value === null,
)

const { librariesData } = useLibraryList()

const treeQuery = useQuery(() =>
  memberTreeQueryOptions(api, libraryId.value, dirId.value),
)
const tree = computed<TreeNode | null>(() => treeQuery.data.value?.tree ?? null)
/** The work the directory is bound to; unbound directories have no card. */
const workRj = computed(() => treeQuery.data.value?.rj ?? null)
/** The copy's total bytes: every file under the member root. */
const totalSize = computed(() => {
  const sum = (node: TreeNode): number =>
    node.type === 'file'
      ? (node.size ?? 0)
      : (node.children ?? []).reduce((acc, child) => acc + sum(child), 0)
  return tree.value
    ? sum(tree.value)
    : null
})
const treePending = computed(() => treeQuery.isPending.value)
const treeError = computed(() => {
  const error = treeQuery.error.value
  return error
    ? errorDetails(error)
    : null
})
/** What the tree's path is: the record's member path, or the one the tree answers with. */
const memberPath = computed(() => member.value?.rel_path ?? treeQuery.data.value?.member_path ?? null)
/** The copy's absolute path: the library root and the member path, in the root's own separator. */
const copyPath = computed(() =>
  joinCopyPath(
    librariesData.value.find(library => library.id === libraryId.value)?.root_path,
    memberPath.value,
  ),
)

/**
 * Why the tree is not there, in the user's terms. A directory that disappeared,
 * a library whose root moved and a record that was replaced are different
 * facts, and each says so instead of opening something else (ADR 0003).
 */
const TREE_ERROR_TEXT: Record<string, string> = {
  DIRECTORY_NOT_FOUND: '这个文件夹已不在媒体库里（被改名、删除或换了库根）。它没有被自动创建，也没有跳到别的文件夹。',
  MEMBER_MISSING: '这个文件夹在磁盘上不存在了，没有被自动创建。',
  DIRECTORY_AMBIGUOUS: '这个文件夹标识同时对应多个目录，无法确定是哪一个。请回到概览重新进入。',
  DIR_ID_INVALID: '地址里的文件夹标识无效。',
  DIR_ID_REQUIRED: '地址里缺少文件夹标识。',
}
const treeErrorText = computed(() => {
  const error = treeError.value
  if (!error)
    return null
  const known = error.code ? TREE_ERROR_TEXT[error.code] : undefined
  return known ?? `${error.code ?? ''} ${error.message}`.trim()
})

// The operation answers whether there is a plan to review. It is the same query
// the review itself reads, so opening the page costs one request, not two.
const operationQuery = useQuery(() => operationQueryOptions(api, worksetId.value, CONVERSION))
const hasPlan = computed(() => Boolean(operationQuery.data.value?.current_revision))

// View mode: the conversion entry offers 当前文件 / 计划审阅, and a member the
// plan covers opens on its plan — the proposal is the reason the page exists
// (ADR 0001); with no plan the current files are the only view there is. The
// mode is one of the few parameters a page supports, so a return visit and the
// browser's back button land where the user left off.
const mode = computed<'current' | 'plan'>(() => {
  if (!canReview.value)
    return 'current'
  if (route.query.view === 'current')
    return 'current'
  if (route.query.view === 'plan')
    return 'plan'
  return hasPlan.value ? 'plan' : 'current'
})
const canReview = computed(() => Boolean(worksetId.value))

function setMode(next: 'current' | 'plan') {
  // Only this page's own parameter is written: an internal jump never forwards
  // whatever the previous address happened to carry. 当前文件 is written down
  // explicitly — the default view would otherwise open the plan again.
  void router.replace({
    query: { view: next },
  })
}

// ---- refreshing -------------------------------------------------------

// Options are read through a getter so the mutation follows the current library.
const refreshMutation = useMutation(() =>
  refreshMemberTreeMutationOptions(api, queryClient, libraryId.value),
)
const refreshError = ref<string | null>(null)

/** Entering the page refreshes the member: the cached tree shows first. */
const refreshing = computed(() => refreshMutation.isPending.value)

async function refresh() {
  if (!dirId.value)
    return
  refreshError.value = null
  try {
    await refreshMutation.mutateAsync(dirId.value)
  }
  catch (error) {
    refreshError.value = errorDetails(error, '刷新失败').message
  }
}

/** Which view is opening is only known once the operation answers: until then
 *  the refresh — a real directory read — waits, so a visit that lands on the
 *  plan never scans the disk for a view nobody opened. */
const viewSettled = computed(() => !canReview.value || operationQuery.isFetched.value)

watch(
  () => [
    libraryId.value,
    dirId.value,
    mode.value,
    viewSettled.value,
  ] as const,
  ([, identity, nextMode, settled]) => {
    refreshError.value = null
    // The plan review is a frozen snapshot: it needs no disk read at all.
    if (identity && nextMode === 'current' && settled)
      void refresh()
  },
  { immediate: true },
)

// ---- file operations --------------------------------------------------

const selection = ref<string[]>([])
const treeSearch = ref('')
const treeRef = ref<InstanceType<typeof MemberTree> | null>(null)
// The selection belongs to the tree on screen: another member or the other
// view mounts a fresh tree, so the page's copy starts over with it.
// The result report belongs to the page it was made on, like the selection.
watch(() => [dirId.value, mode.value], () => {
  selection.value = []
  treeSearch.value = ''
  result.value = null
})
const dialog = ref<'none' | 'rename' | 'move' | 'delete'>('none')
/** What the open dialog acts on, fixed when it opened: a background re-read of
 *  the tree must not change what the user is confirming. */
const target = ref<string>('')
const deleteItems = ref<string[]>([])
const renameValue = ref('')
const moveDir = ref('')
const result = ref<FileOperationResult | null>(null)
const opError = ref<string | null>(null)
const toast = useToast()
// A clean result needs no report: the tree already shows the change. Only what
// went wrong (failed, skipped, untouched, refresh failed) keeps a panel, and
// problems list first so the ok items fold into one line.
const problemItems = computed(() => result.value?.items.filter(item => item.status !== 'ok') ?? [])
const okCount = computed(() => (result.value?.items.length ?? 0) - problemItems.value.length)

const fileOps = useMutation(() =>
  fileOperationMutationOptions(api, queryClient, libraryId.value),
)
const busyApplying = computed(() => fileOps.isPending.value)
const modifyDisabled = computed(() => busyApplying.value || refreshing.value || Boolean(treeError.value))
const modifyDisabledReason = computed(() => {
  if (refreshing.value)
    return '正在刷新该文件夹：刷新完成前不能修改。'
  if (treeError.value)
    return '未能读取该文件夹，不能修改。'
  if (busyApplying.value)
    return '正在应用上一项修改。'
  return ''
})

/**
 * The directories a move can target: the member root and its subdirectories,
 * minus where the item already is and, for a folder, itself and its subtree.
 */
const directories = computed(() => {
  const source = target.value
  const parent = source.includes('/')
    ? source.slice(0, source.lastIndexOf('/'))
    : ''
  const out: { relPath: string, label: string }[] = []
  if (!tree.value)
    return out
  if (parent !== '')
    out.push({ relPath: MEMBER_ROOT_TARGET, label: '成员根目录' })
  const walk = (node: TreeNode) => {
    for (const child of node.children ?? []) {
      if (child.type !== 'dir')
        continue
      const inSource = child.rel_path === source || child.rel_path.startsWith(`${source}/`)
      if (!inSource && child.rel_path !== parent)
        out.push({ relPath: child.rel_path, label: child.rel_path })
      walk(child)
    }
  }
  walk(tree.value)
  return out
})

const single = computed(() => (selection.value.length === 1
  ? selection.value[0]
  : null))

function openRename() {
  if (!single.value)
    return
  target.value = single.value
  renameValue.value = single.value.split('/').pop() ?? single.value
  opError.value = null
  dialog.value = 'rename'
}

function openMove() {
  if (!single.value)
    return
  target.value = single.value
  moveDir.value = ''
  opError.value = null
  dialog.value = 'move'
}

function openDelete() {
  deleteItems.value = [...selection.value]
  opError.value = null
  dialog.value = 'delete'
}

async function apply(operation: FileOperation, items: { source: string, name?: string, target_dir?: string }[]) {
  opError.value = null
  result.value = null
  try {
    const outcome = await fileOps.mutateAsync({
      dirId: dirId.value ?? '',
      body: { member_path: memberPath.value ?? '', operation, items },
    })
    dialog.value = 'none'
    if (outcome.refresh.ok && outcome.items.every(item => item.status === 'ok'))
      toast.show({ text: `完成 ${outcome.succeeded} 项 · ${refreshText(outcome.refresh)}` })
    else
      result.value = outcome
  }
  catch (error) {
    // The request never became a scope: nothing ran, and it says why.
    if (error instanceof ApiError) {
      opError.value = requestRefusalText(error.code, error.message)
      return
    }
    opError.value = (error as Error).message
  }
}

function submitRename() {
  const name = renameValue.value.trim()
  if (!name)
    return
  void apply('rename', [
    { source: target.value, name },
  ])
}

function submitMove() {
  if (!moveDir.value)
    return
  void apply('move', [
    { source: target.value, target_dir: moveDir.value },
  ])
}

function submitDelete() {
  void apply(
    'soft_delete',
    deleteItems.value.map(source => ({ source })),
  )
}
</script>

<template>
  <section class="flex min-h-0 flex-1 flex-col" data-testid="member-files">
    <header
      v-if="hostedSidebar"
      class="flex min-h-12 shrink-0 flex-wrap items-center gap-2 border-b border-[var(--wire-fine)] substrate-panel px-4 py-2"
      data-testid="hosted-files-header"
    >
      <input
        v-model="treeSearch"
        type="search"
        placeholder="筛选文件名"
        aria-label="筛选文件名"
        data-testid="tree-search"
        class="field-input min-w-0 flex-1 text-[length:var(--input-font)]! rail:max-w-72 rail:text-xs!"
      >
      <div class="ml-auto flex shrink-0 items-center gap-1.5">
        <template v-if="treeRef?.hasDirs && !treeSearch.trim()">
          <Button size="xs" variant="ghost" data-testid="expand-all" @click="treeRef.expandAll()">
            <ChevronsUpDown class="size-3.5" />全部展开
          </Button>
          <Button size="xs" variant="ghost" data-testid="collapse-all" @click="treeRef.collapseAll()">
            <ChevronsDownUp class="size-3.5" />全部折叠
          </Button>
        </template>
        <span v-if="refreshing" class="text-xs text-[var(--text-muted)]" data-testid="refreshing">
          正在刷新…
        </span>
        <Button
          v-else-if="mode === 'current'"
          size="xs"
          variant="outline"
          data-testid="refresh-tree"
          @click="refresh"
        >
          <RefreshCw class="size-3.5" />
          刷新
        </Button>
        <Button
          v-if="tier !== 'wide'"
          size="xs"
          variant="outline"
          data-testid="open-file-sidebar"
          @click="emit('openSidebar')"
        >
          <PanelRightOpen class="hidden size-3.5 rail:block" />
          档案
        </Button>
      </div>
    </header>

    <header v-else class="flex min-h-12 shrink-0 flex-wrap items-center gap-2 border-b border-border px-3">
      <div v-if="canReview" class="flex items-center gap-1" role="tablist" aria-label="视图">
        <Button
          size="xs"
          :variant="mode === 'current' ? 'default' : 'ghost'"
          role="tab"
          :aria-selected="mode === 'current'"
          data-testid="view-current"
          @click="setMode('current')"
        >
          当前文件
        </Button>
        <Button
          size="xs"
          :variant="mode === 'plan' ? 'default' : 'ghost'"
          role="tab"
          :aria-selected="mode === 'plan'"
          data-testid="view-plan"
          @click="setMode('plan')"
        >
          计划审阅
        </Button>
      </div>
      <span v-else class="text-xs font-medium">当前文件</span>

      <span class="ml-auto flex items-center gap-2">
        <span v-if="refreshing" class="text-xs text-[var(--text-muted)]" data-testid="refreshing">
          正在刷新…
        </span>
        <Button
          v-else-if="mode === 'current'"
          size="xs"
          variant="outline"
          data-testid="refresh-tree"
          @click="refresh"
        >
          <RefreshCw class="size-3.5" />
          刷新
        </Button>
      </span>
    </header>

    <p
      v-if="refreshError"
      class="border-b border-border bg-[var(--warning-weak,var(--muted))] px-3 py-1.5 text-xs"
      data-testid="refresh-error"
      role="alert"
    >
      未能刷新该文件夹：{{ refreshError }}。下面是上次扫描的内容。
    </p>
    <p
      v-if="treeError"
      class="flex items-center gap-2 border-b border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive"
      data-testid="tree-error"
      role="alert"
    >
      <AlertTriangle class="size-3.5 shrink-0" />
      <span>{{ treeErrorText }}</span>
    </p>
    <p
      v-if="hostedSidebar && mode === 'current' && tree && modifyDisabled && selection.length === 0"
      class="border-b border-[var(--wire-fine)] bg-muted/30 px-4 py-1 text-xs text-[var(--warning-ink,var(--text-secondary))]"
      data-testid="modify-disabled-notice"
    >
      {{ modifyDisabledReason }}
    </p>

    <MemberWorkCard
      v-if="!hostedSidebar && workRj && !recordChanged"
      :rj="workRj"
      :size="totalSize"
      :path="copyPath"
      class="border-b border-border"
    />

    <!-- A member link that no longer resolves against the current record: the
         record was replaced by another page, and the only honest thing to
         offer is the way back to the conversion entry (ADR 0001). -->
    <div
      v-if="recordChanged"
      class="grid min-h-0 flex-1 place-items-center px-4 text-center"
      data-testid="record-replaced"
      role="status"
    >
      <div class="max-w-sm">
        <p class="text-xs">处理记录已更新：这个成员属于上一条记录。</p>
        <Button
          v-if="libraryId"
          class="mt-2"
          size="xs"
          variant="outline"
          data-testid="back-to-conversion"
          @click="router.push({ name: 'conversion', params: { libraryId } })"
        >
          返回转换
        </Button>
      </div>
    </div>

    <!-- The plan review is built from the frozen plan alone, so it stands on
         its own: a directory that moved, a failed refresh or a changed input
         does not take the plan off the screen. -->
    <PlanReviewTree
      v-else-if="mode === 'plan' && canReview"
      class="min-h-0 flex-1"
      :workset-id="worksetId ?? ''"
      :member-id="memberId ?? ''"
    />

    <div
      v-else-if="treePending && !tree"
      class="grid min-h-0 flex-1 place-items-center text-xs text-muted-foreground"
    >
      正在读取文件夹…
    </div>

    <MemberTree
      v-else-if="tree"
      ref="treeRef"
      :key="dirId ?? ''"
      class="min-h-0 flex-1"
      :root="tree"
      :frozen="modifyDisabled"
      :stale="Boolean(refreshError)"
      :filter-query="hostedSidebar ? treeSearch : ''"
      :show-expand-controls="!hostedSidebar"
      @selection-change="selection = $event"
      @clear-filter="treeSearch = ''"
    />

    <div
      v-else-if="!treeError && dirId"
      class="grid min-h-0 flex-1 place-items-center px-4 text-center text-xs text-muted-foreground"
      data-testid="member-missing"
    >
      这个文件夹不存在或已被删除，未自动创建同名目录。
    </div>

    <!-- Hosted sidebar mode: conditional bottom bar (matches BatchPlanBar). -->
    <div
      v-if="hostedSidebar && mode === 'current' && tree && selection.length > 0"
      class="flex min-h-14 shrink-0 flex-wrap items-center gap-x-3 gap-y-1 edge-top substrate-panel px-4 py-1.5 rail:px-5"
      data-testid="file-toolbar"
    >
      <div class="h-5 w-1 shrink-0 bg-[var(--ring)]" aria-hidden="true" />
      <div class="min-w-0">
        <p class="font-heading text-sm font-semibold">文件操作</p>
        <p class="tabular-nums text-xs text-muted-foreground">
          已选择 {{ selection.length }} 项
          <template v-if="modifyDisabled"> · {{ modifyDisabledReason }}</template>
        </p>
      </div>
      <div class="ml-auto flex shrink-0 flex-wrap items-center gap-1.5">
        <Button
          class="h-11 rail:h-7"
          variant="ghost"
          size="sm"
          :disabled="busyApplying"
          data-testid="clear-file-selection"
          @click="treeRef?.clearSelection()"
        >
          <X class="size-3.5" />
          清除
        </Button>
        <Button
          v-if="single"
          class="h-11 rail:h-7"
          size="sm"
          variant="outline"
          :disabled="modifyDisabled"
          data-testid="rename-selection"
          @click="openRename"
        >
          <Pencil class="size-3.5" />
          重命名
        </Button>
        <Button
          v-if="single"
          class="h-11 rail:h-7"
          size="sm"
          variant="outline"
          :disabled="modifyDisabled"
          data-testid="move-selection"
          @click="openMove"
        >
          <FolderInput class="size-3.5" />
          移动
        </Button>
        <Button
          class="h-11 rail:h-7 border-[var(--danger-border)] text-[var(--danger-ink)] hover:bg-[var(--danger-weak)] hover:text-[var(--danger-ink)]"
          size="sm"
          variant="outline"
          :disabled="modifyDisabled"
          data-testid="delete-selection"
          @click="openDelete"
        >
          <Trash2 class="size-3.5" />
          移入回收目录（{{ selection.length }}）
        </Button>
      </div>
    </div>

    <!-- Conversion / standalone mode: persistent bottom toolbar. -->
    <div
      v-else-if="!hostedSidebar && mode === 'current' && tree"
      class="flex min-h-12 shrink-0 flex-wrap items-center gap-2 border-t border-border substrate-panel px-3 py-1.5"
      data-testid="file-toolbar"
    >
      <span class="text-xs text-[var(--text-muted)]">
        {{ selection.length ? `${selection.length} 项已选择` : '勾选文件或文件夹后在此操作' }}
      </span>
      <span v-if="modifyDisabled" class="text-xs text-[var(--warning-ink,var(--text-secondary))]">
        {{ modifyDisabledReason }}
      </span>
      <span class="ml-auto flex flex-wrap items-center gap-1">
        <Button
          v-if="single"
          size="sm"
          variant="outline"
          :disabled="modifyDisabled"
          data-testid="rename-selection"
          @click="openRename"
        >
          <Pencil class="size-3.5" />
          重命名
        </Button>
        <Button
          v-if="single"
          size="sm"
          variant="outline"
          :disabled="modifyDisabled"
          data-testid="move-selection"
          @click="openMove"
        >
          <FolderInput class="size-3.5" />
          移动
        </Button>
        <Button
          v-if="selection.length"
          size="sm"
          variant="outline"
          :disabled="modifyDisabled"
          data-testid="delete-selection"
          @click="openDelete"
        >
          <Trash2 class="size-3.5" />
          移入回收目录（{{ selection.length }}）
        </Button>
      </span>
    </div>

    <div
      v-if="result"
      class="max-h-32 shrink-0 overflow-y-auto border-t border-border substrate-panel px-3 py-2"
      data-testid="file-op-result"
      role="status"
    >
      <div class="flex items-start justify-between gap-2">
        <p class="text-xs font-medium">
          完成 {{ result.succeeded }} 项<template v-if="result.failed">，失败 {{ result.failed }} 项</template><template v-if="result.untouched">，未处理 {{ result.untouched }} 项</template>
        </p>
        <button
          type="button"
          class="shrink-0 text-muted-foreground hover:text-foreground"
          aria-label="关闭"
          data-testid="file-op-result-close"
          @click="result = null"
        >
          <X class="size-3.5" />
        </button>
      </div>
      <p class="mt-0.5 text-xs" :class="result.refresh.ok ? 'text-[var(--text-muted)]' : 'text-[var(--danger-ink)]'">
        {{ refreshText(result.refresh) }}
      </p>
      <ul class="mt-1 space-y-0.5">
        <li v-for="item in problemItems" :key="item.source" class="text-xs" :data-status="item.status">
          <span>{{ item.source }}</span>
          <span class="text-[var(--text-secondary)]"> — {{ itemStatusText(item) }}</span>
        </li>
        <li v-if="okCount" class="text-xs text-[var(--text-secondary)]">另有 {{ okCount }} 项已完成</li>
      </ul>
    </div>
    <p v-if="opError" class="border-t border-border px-3 py-1.5 text-xs text-[var(--danger-ink)]" role="alert">
      {{ opError }}
    </p>

    <!-- Rename: a name, never a path. -->
    <Modal :open="dialog === 'rename'" title="重命名" :description="target" @update:open="dialog = 'none'">
      <label class="block text-sm">
        新名称
        <input
          v-model="renameValue"
          data-testid="rename-input"
          class="mt-1 h-9 w-full rounded-md border border-input bg-transparent px-2 text-sm focus-visible:border-[var(--wire-strong)] focus-visible:outline-none"
        >
      </label>
      <p class="text-xs text-[var(--text-muted)]">只能改名称：要换目录请用“移动”。目标已存在时不会覆盖。</p>
      <div class="flex justify-end gap-2">
        <Button variant="ghost" size="sm" @click="dialog = 'none'">取消</Button>
        <Button size="sm" :disabled="busyApplying" data-testid="rename-submit" @click="submitRename">重命名</Button>
      </div>
    </Modal>

    <!-- Move: an existing directory of the same member. -->
    <Modal :open="dialog === 'move'" title="移动到" :description="target" @update:open="dialog = 'none'">
      <label class="block text-sm">
        目标目录
        <select
          v-model="moveDir"
          data-testid="move-target"
          class="mt-1 h-9 w-full rounded-md border border-input bg-background px-2 text-sm"
        >
          <option value="" disabled>选择一个目录</option>
          <option v-for="dir in directories" :key="dir.relPath" :value="dir.relPath">{{ dir.label }}</option>
        </select>
      </label>
      <p v-if="directories.length === 0" class="text-xs text-[var(--text-muted)]">
        没有可移动到的目录（本版本不提供新建目录）。
      </p>
      <div class="flex justify-end gap-2">
        <Button variant="ghost" size="sm" @click="dialog = 'none'">取消</Button>
        <Button size="sm" :disabled="busyApplying || !moveDir" data-testid="move-submit" @click="submitMove">
          移动
        </Button>
      </div>
    </Modal>

    <!-- Soft delete: confirm, then recycle into the library's Delete/. -->
    <Modal :open="dialog === 'delete'" title="移入回收目录" @update:open="dialog = 'none'">
      <p class="text-sm">将把 {{ deleteItems.length }} 项移入媒体库的 Delete/ 目录，目录层级会保留。</p>
      <p class="text-xs text-[var(--text-muted)]">
        已成功的项目不会自动撤销；恢复请在系统文件管理器里完成。
      </p>
      <ul class="max-h-32 overflow-y-auto text-xs">
        <li v-for="source in deleteItems" :key="source">{{ source }}</li>
      </ul>
      <div class="flex justify-end gap-2">
        <Button variant="ghost" size="sm" @click="dialog = 'none'">取消</Button>
        <Button size="sm" :disabled="busyApplying" data-testid="delete-submit" @click="submitDelete">
          移入回收目录
        </Button>
      </div>
    </Modal>
  </section>
</template>

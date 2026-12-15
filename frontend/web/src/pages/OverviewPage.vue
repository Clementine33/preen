<script setup lang="ts">
import type { TaskTarget } from '@/features/libraries/BatchPlanBar.vue'
import type { CreateLibraryInput, LibraryDir, ScanMode, SkippedFolder, SkippedReason, UpdateLibraryInput } from '@/lib/api/types'
import { AlertTriangle, ArrowUpDown, RefreshCw, ScanLine, Search, SlidersHorizontal, Square, X } from '@lucide/vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, nextTick, ref, watch, watchEffect } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import WorkbenchShell from '@/components/layout/WorkbenchShell.vue'
import { Button } from '@/components/ui/button'
import Modal from '@/components/ui/modal/Modal.vue'
import Sheet from '@/components/ui/modal/Sheet.vue'
import { useLibraryEdit } from '@/composables/use-library-edit'
import { useLibraryIntake } from '@/composables/use-library-intake'
import { useLibraryScan } from '@/composables/use-library-scan'
import { useToast } from '@/composables/use-toast'
import MemberFileSidebar from '@/features/folders/MemberFileSidebar.vue'
import AttentionTable from '@/features/libraries/AttentionTable.vue'
import BatchPlanBar from '@/features/libraries/BatchPlanBar.vue'
import DirList from '@/features/libraries/DirList.vue'
import LibraryControlCabin from '@/features/libraries/LibraryControlCabin.vue'
import LibraryManager from '@/features/libraries/LibraryManager.vue'
import ScanProgressBar from '@/features/libraries/ScanProgressBar.vue'
import WorkbenchNav from '@/features/worksets/WorkbenchNav.vue'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { shorterIdSelection } from '@/lib/api/id-selection'
import { CONVERSION } from '@/lib/api/types'
import { newIdempotencyKey } from '@/lib/utils'
import { healthQueryOptions } from '@/queries/health'
import { dirsQueryOptions, useLibraryList } from '@/queries/libraries'
import { appendWorksetMembersMutationOptions, createCurrentRecordMutationOptions, currentRecordQueryOptions } from '@/queries/worksets'
import { useLibraryUiStore } from '@/stores/library-ui'
import { useMediaFactsStore } from '@/stores/media-facts'
import { useScanStore } from '@/stores/scan'

/**
 * The workbench overview of one library (ADR 0001).
 *
 * The library IS the workbench: entering it provides unified folder,
 * intake-attention and current-batch lenses alongside a right control cabin
 * (inline on wide screens, drawer on mid, inline cabin on narrow) for
 * scanning, intake automation switches and library properties.
 */
const route = useRoute()
const router = useRouter()
const api = useApiClient()
const health = useQuery(healthQueryOptions(api))
const memberLimit = computed(() => health.data.value?.workset_max_members)
const queryClient = useQueryClient()
const ui = useLibraryUiStore()
const scan = useScanStore()
const mediaFacts = useMediaFactsStore()
const libraryScan = useLibraryScan()
const toast = useToast()

const libraryId = computed(() => (route.params.libraryId as string) || '')
const filesOpen = computed(() => route.name === 'overview-files')
const overviewDirId = computed(() => (filesOpen.value
  ? ((route.params.dirId as string) || null)
  : null))

const { activeLibrary, defaultLibraryId } = useLibraryList()
const isDefaultLibrary = computed(() => Boolean(activeLibrary.value && activeLibrary.value.id === defaultLibraryId.value))

watch(
  libraryId,
  (id) => {
    if (id)
      ui.setActiveLibrary(id)
  },
  { immediate: true },
)

// One quiet line for this library's Media Facts Pass; absent while nothing is unknown.
const mediaFactsLine = computed(() => {
  const status = mediaFacts.status
  const counts = status?.libraries?.find(item => item.library_id === libraryId.value)
  if (!status || !counts)
    return ''
  if (counts.pending > 0 && status.state !== 'idle') {
    const left = counts.pending.toLocaleString()
    return status.state === 'paused'
      ? `媒体事实 · 已暂停，将自动继续 · 剩 ${left}`
      : `媒体事实 · 测量中 · 剩 ${left}`
  }
  return counts.unmeasurable > 0
    ? `媒体事实 · ${counts.unmeasurable.toLocaleString()} 个文件无法测量`
    : ''
})

const dirsQuery = useQuery(() => dirsQueryOptions(api, libraryId.value))
watchEffect(() => {
  if (dirsQuery.data.value)
    ui.reconcileDirs(libraryId.value, dirsQuery.data.value)
})
const dirs = computed(() => dirsQuery.data.value ?? [])
const dirsPending = computed(() => dirsQuery.isPending.value)
const dirsError = computed(() => {
  const error = dirsQuery.error.value
  return error
    ? errorDetails(error)
    : null
})

// One folder batch is shared by every task page.
const recordQuery = useQuery(() => currentRecordQueryOptions(api, libraryId.value, CONVERSION))
const record = computed(() => recordQuery.data.value?.workset ?? null)

const intake = useLibraryIntake(libraryId, activeLibrary)

type OverviewLens = 'all' | 'attention' | 'batch'
const lens = ref<OverviewLens>(intake.page.value > 1
  ? 'attention'
  : 'all')
const cabinOpen = ref(false)
const fileDrawerOpen = ref(false)
const searchOpen = ref(false)
const searchInput = ref<HTMLInputElement | null>(null)
const searchVisible = computed(() => searchOpen.value || search.value.length > 0)

watch(libraryId, () => {
  lens.value = intake.page.value > 1
    ? 'attention'
    : 'all'
  cabinOpen.value = false
  searchOpen.value = false
})
watch([libraryId, overviewDirId, filesOpen], () => {
  fileDrawerOpen.value = false
})
watch(() => intake.page.value, (nextPage) => {
  if (nextPage > 1)
    lens.value = 'attention'
})

// ---- scope → record ---------------------------------------------------

const confirmOpen = ref(false)
const createError = ref<string | null>(null)
const skipped = ref<SkippedFolder[]>([])
let idempotencyKey = ''

const createMutation = useMutation(() => createCurrentRecordMutationOptions(api, queryClient, libraryId.value, CONVERSION))
const creating = computed(() => createMutation.isPending.value)

const SKIP_TEXT: Record<SkippedReason, string> = {
  unknown_dir: '目录不存在，或不是扫描识别的作品根目录',
  duplicate: '重复选择',
  ambiguous: '多个目录对应同一标识，已拒绝',
}

/** The tasks a workset opens, in pipeline order. */
const WORKSET_TASKS = [
  { name: 'metadata-refresh', label: '识别' },
  { name: 'rename', label: '重命名' },
  { name: 'conversion', label: '转换' },
] as const

// ---- search, order & lenses -------------------------------------------

type DirSort = 'rjid' | 'added'
const SORTS: { value: DirSort, label: string }[] = [
  { value: 'rjid', label: 'RJ号' },
  { value: 'added', label: '最近添加' },
]
const search = ref('')
const sort = ref<DirSort>('rjid')

const batchDirPaths = computed(() => new Set((record.value?.members ?? []).map(member => member.rel_path)))

function byPath(a: LibraryDir, b: LibraryDir) {
  return a.rel_path < b.rel_path
    ? -1
    : a.rel_path > b.rel_path
      ? 1
      : 0
}
/** Descending only. A folder with no work code sorts after every coded one. */
function compareDirs(a: LibraryDir, b: LibraryDir): number {
  if (sort.value === 'rjid') {
    if (a.work_code !== b.work_code) {
      if (a.work_code === null)
        return 1
      if (b.work_code === null)
        return -1
      return a.work_code < b.work_code
        ? 1
        : -1
    }
  }
  else if (a.added_at !== b.added_at) {
    return a.added_at < b.added_at
      ? 1
      : -1
  }
  return byPath(a, b)
}

const baseDirs = computed(() =>
  lens.value === 'batch'
    ? dirs.value.filter(dir => batchDirPaths.value.has(dir.rel_path))
    : dirs.value,
)
const sortedDirs = computed(() => [...baseDirs.value].sort(compareDirs))
const shownDirs = computed(() => {
  const query = search.value.trim().toLowerCase()
  if (!query)
    return sortedDirs.value
  return sortedDirs.value.filter(
    dir => dir.name.toLowerCase().includes(query) || dir.rel_path.toLowerCase().includes(query),
  )
})

/** An empty attention or workset lens has nothing to search or sort. */
const lensEmpty = computed(() =>
  (lens.value === 'attention' && intake.attention.value === 0)
  || (lens.value === 'batch' && baseDirs.value.length === 0),
)
const lensTabs = computed<{ value: OverviewLens, label: string, count: number }[]>(() => [
  { value: 'all', label: '全部目录', count: dirs.value.length },
  { value: 'attention', label: '入库需注意', count: intake.attention.value },
  { value: 'batch', label: '当前工作集', count: batchDirPaths.value.size },
])
const allShownSelected = computed(
  () => shownDirs.value.length > 0 && shownDirs.value.every(dir => ui.selectedDirSet.has(dir.rel_path)),
)

const filteredAttentionItems = computed(() => {
  const query = search.value.trim().toLowerCase()
  if (!query)
    return intake.items.value
  return intake.items.value.filter(
    item => item.rel_path.toLowerCase().includes(query) || item.work_code.toLowerCase().includes(query),
  )
})

const dirPathOf = computed(() => new Map(dirs.value.map(dir => [dir.dir_id, dir.rel_path])))

/** The selection as the caller sees it, so the confirmation names it. */
const selectedDirs = computed(() => dirs.value.filter(dir => ui.selectedDirSet.has(dir.rel_path)))
/** A directory the conversion will skip: it is selectable, but holds no audio. */
const selectedWithoutAudio = computed(() => selectedDirs.value.filter(dir => dir.audio_file_count === 0))

/** The task to open once the selection is the batch. */
let pendingTarget: TaskTarget = 'conversion'
/** The one folder the file sidebar asked to become the batch; null for the list selection. */
let folderEntry: string | null = null

function startEnter(target: TaskTarget) {
  pendingTarget = target
  folderEntry = null
  if (ui.selectedDirPaths.length === 0)
    return
  skipped.value = []
  createError.value = null
  idempotencyKey = newIdempotencyKey()
  if (record.value) {
    // Replacing deletes member edits, plan and execution results; common
    // settings remain available to seed the new record.
    confirmOpen.value = true
    return
  }
  void submit()
}

async function submit() {
  if (folderEntry)
    return submitFolder(folderEntry)
  createError.value = null
  // Taken from the unfiltered list so a search never drops a selected folder;
  // the server orders the members by inventory path.
  const picked = new Set(selectedDirs.value.map(dir => dir.dir_id))
  const { all, ids } = shorterIdSelection(picked, dirs.value.map(dir => dir.dir_id))
  try {
    const response = await createMutation.mutateAsync({
      request: {
        selection: all
          ? { all: true, except_dir_ids: ids }
          : { dir_ids: ids },
        // The record the caller saw as current: a concurrent replace is a
        // conflict, not an overwrite.
        expected_current_id: record.value?.workset_id,
      },
      idempotencyKey,
    })
    skipped.value = response.skipped
    if (response.recorded !== picked.size)
      toast.show({ text: `实际记录了 ${response.recorded} 个文件夹，与选择的 ${picked.size} 个不同（库存在此期间有变动）` })
    confirmOpen.value = false
    ui.clearSelection()
    // A skipped folder is reported here first; the task can be opened from the card.
    if (response.skipped.length === 0) {
      await router.push({
        name: pendingTarget,
        params: { libraryId: libraryId.value },
      })
    }
  }
  catch (error) {
    const apiError = error as { code?: string, message?: string, details?: string[] }
    skipped.value = (apiError.details ?? []).map((detail) => {
      const [dirId, reason] = detail.split(': ')
      return { dir_id: dirId, reason: (reason ?? '') as SkippedReason }
    })
    createError.value = apiError.message ?? '无法创建处理记录'
    confirmOpen.value = false
  }
}

// ---- the open folder → record -------------------------------------------

const appendMutation = useMutation(() => appendWorksetMembersMutationOptions(api, queryClient, libraryId.value))
const folderPending = computed(() => creating.value || appendMutation.isPending.value)
const openFolderInWorkset = computed(() => {
  const rel = overviewDirId.value
    ? dirPathOf.value.get(overviewDirId.value)
    : undefined
  return rel !== undefined && batchDirPaths.value.has(rel)
})

/** Stays on the folder: the toast offers the batch instead of opening a task. */
function worksetToast(text: string) {
  toast.show({
    text,
    action: {
      label: '查看工作集',
      run: () => {
        lens.value = 'batch'
        void router.push({
          name: 'workbench-overview',
          params: { libraryId: libraryId.value },
        })
      },
    },
  })
}

function startFolderEntry() {
  if (!overviewDirId.value)
    return
  folderEntry = overviewDirId.value
  idempotencyKey = newIdempotencyKey()
  if (record.value) {
    confirmOpen.value = true
    return
  }
  void submitFolder(folderEntry)
}

async function submitFolder(dirId: string) {
  try {
    await createMutation.mutateAsync({
      request: {
        selection: {
          dir_ids: [dirId],
        },
        expected_current_id: record.value?.workset_id,
      },
      idempotencyKey,
    })
    worksetToast('已用该文件夹新建工作集')
  }
  catch (error) {
    toast.error(error, '无法新建工作集')
  }
  finally {
    confirmOpen.value = false
    folderEntry = null
  }
}

async function appendFolder() {
  if (!overviewDirId.value || !record.value)
    return
  try {
    await appendMutation.mutateAsync({
      worksetId: record.value.workset_id,
      dirIds: [overviewDirId.value],
      version: record.value.version,
    })
    worksetToast('已添加到当前工作集')
  }
  catch (error) {
    toast.error(error, '无法添加到工作集')
  }
}

/** A renamed folder has a new dir_id (ADR 0003): the address follows it. */
function followRenamed(dirId: string) {
  void router.replace({
    name: 'overview-files',
    params: { libraryId: libraryId.value, dirId },
  })
}

// ---- scanning ---------------------------------------------------------

const scanningThisLibrary = computed(() => scan.status === 'scanning' && scan.libraryId === libraryId.value)

async function runScan(mode?: ScanMode) {
  if (!libraryId.value)
    return
  await libraryScan.start(libraryId.value, mode)
}

// ---- cabin property mutations -----------------------------------------

// The same save/delete flow as the entry page; rename and delete live in the dialog.
const libraryEdit = useLibraryEdit()
const savingProps = libraryEdit.pending

/** The control cabin's state, shared by its wide-column and drawer mounts. */
const cabinProps = computed(() => activeLibrary.value
  ? {
      library: activeLibrary.value,
      dirCount: dirs.value.length,
      mediaFactsLine: mediaFactsLine.value,
      scanningThisLibrary: scanningThisLibrary.value,
      scanActiveForThisLibrary: scan.libraryId === libraryId.value,
      scanStatus: scan.status,
      scanTerminal: scan.terminal,
      filesScanned: scan.filesScanned,
      dirsScanned: scan.dirsScanned,
      scanErrorCode: scan.errorCode,
      scanErrorMessage: scan.errorMessage,
      pending: intake.pending.value,
      attention: intake.attention.value,
      lastRun: intake.lastRun.value,
      running: intake.running.value,
      canLoad: intake.canLoad.value,
      currentPending: intake.currentPending.value,
      ignorePending: intake.ignorePending.value,
      switchUpdating: intake.switchUpdating.value,
      intakeError: intake.query.isError.value,
      savingProps: savingProps.value,
    }
  : null)
const managerOpen = ref(false)

function openManager() {
  cabinOpen.value = false
  libraryEdit.reset()
  managerOpen.value = true
}

async function saveLibrary({ is_default, changes, committed }: CreateLibraryInput & {
  is_default?: boolean
  changes?: UpdateLibraryInput
  committed?: (fields: UpdateLibraryInput) => void
}) {
  if (!activeLibrary.value)
    return
  try {
    await libraryEdit.save(activeLibrary.value.id, { ...changes, is_default }, committed)
    managerOpen.value = false
  }
  catch {
    // The refusal shows inside the dialog, which stays open.
  }
}

async function removeLibrary(id: string) {
  try {
    if (!(await libraryEdit.remove(id)))
      return
    managerOpen.value = false
    cabinOpen.value = false
    await router.push({ name: 'worksets' })
  }
  catch {
    // The refusal shows inside the dialog, which stays open.
  }
}

// ---- misc -------------------------------------------------------------

/** Opening a member: its files, in this same workbench. The address
 * carries the directory's identity, so the folder's name stays out of it. */
async function openMember(dirId: string) {
  await router.push({
    name: 'overview-files',
    params: { libraryId: libraryId.value, dirId },
  })
}

function onSelectAll(value: boolean) {
  if (!value) {
    ui.clearSelection()
    return
  }
  ui.addDirs(shownDirs.value)
}

/** The page in view, named as the navigation names it (ADR 0001; ADR 0003). */
const pageTitle = computed(() => (filesOpen.value ? '文件' : '概览'))
const isCabinActive = computed(() => (filesOpen.value ? fileDrawerOpen.value : cabinOpen.value))
const activeLensTab = computed(() => lensTabs.value.find(item => item.value === lens.value))
const narrowDockTag = computed(() => (filesOpen.value ? 'FILES' : 'OVERVIEW'))
const narrowDockLabel = computed(() => (filesOpen.value
  ? '目录文件'
  : (activeLensTab.value?.label ?? '概览')))
const narrowDockCount = computed(() => (filesOpen.value
  ? null
  : (activeLensTab.value?.count ?? null)))
const hasNarrowCabin = computed(() => (filesOpen.value
  ? Boolean(overviewDirId.value)
  : Boolean(activeLibrary.value)))

function toggleNarrowCabin() {
  if (filesOpen.value)
    fileDrawerOpen.value = !fileDrawerOpen.value
  else
    cabinOpen.value = !cabinOpen.value
}

async function toggleNarrowSearch() {
  if (searchVisible.value) {
    search.value = ''
    searchOpen.value = false
    return
  }
  searchOpen.value = true
  await nextTick()
  searchInput.value?.focus()
}

function selectIndexLens(value: OverviewLens, closeIndex?: () => void) {
  lens.value = value
  cabinOpen.value = false
  closeIndex?.()
  if (filesOpen.value) {
    void router.push({
      name: 'workbench-overview',
      params: { libraryId: libraryId.value },
    })
  }
}
</script>

<template>
  <WorkbenchShell
    nav-title="工作台"
    :detail-column="true"
    :context-title="activeLibrary?.name ?? '…'"
    :context-page="pageTitle"
    :context-back-to="filesOpen ? { name: 'workbench-overview', params: { libraryId } } : { name: 'worksets' }"
    :context-back-label="filesOpen ? '概览' : '工作集列表'"
    :cabin-open="isCabinActive"
    :cabin-label="filesOpen ? '档案' : '控制舱'"
    :cabin-badge="filesOpen ? 0 : intake.attention.value"
    :has-cabin="hasNarrowCabin"
    :dock-tag="narrowDockTag"
    :dock-label="narrowDockLabel"
    :dock-count="narrowDockCount"
    @toggle-cabin="toggleNarrowCabin"
  >
    <template v-if="!filesOpen && !isCabinActive" #header-actions>
      <template v-if="activeLibrary">
        <button
          type="button"
          :disabled="scanningThisLibrary"
          data-testid="scan-button"
          class="inline-flex h-9 shrink-0 items-center gap-1 px-2 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-muted hover:text-foreground disabled:opacity-50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11"
          @click="runScan()"
        >
          <ScanLine class="size-3.5 shrink-0" aria-hidden="true" />
          <span>{{ scanningThisLibrary ? '扫描中…' : '扫描' }}</span>
        </button>
        <button
          v-if="scanningThisLibrary"
          type="button"
          data-testid="cancel-scan"
          class="inline-flex h-9 shrink-0 items-center gap-1 px-2 text-xs text-[var(--text-secondary)] transition-colors hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11"
          @click="libraryScan.cancel"
        >
          <Square class="size-3 shrink-0" aria-hidden="true" />
          <span>取消</span>
        </button>
      </template>
      <button
        v-if="!lensEmpty"
        type="button"
        :aria-expanded="searchVisible"
        :aria-label="searchVisible ? '清空并收起搜索' : '搜索文件夹'"
        data-testid="overview-search-toggle"
        class="inline-flex size-9 shrink-0 items-center justify-center transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11 pointer-coarse:min-w-11"
        :class="searchVisible
          ? 'bg-muted text-foreground'
          : 'text-[var(--text-secondary)] hover:bg-muted hover:text-foreground'"
        @click="toggleNarrowSearch"
      >
        <X v-if="searchVisible" class="size-4" aria-hidden="true" />
        <Search v-else class="size-4" aria-hidden="true" />
      </button>
    </template>

    <template #header>
      <nav aria-label="面包屑" class="flex min-w-0 flex-1 items-center gap-1.5 text-xs" data-testid="overview-breadcrumb">
        <RouterLink to="/worksets" class="rounded px-1 py-0.5 text-[var(--text-secondary)] hover:bg-muted">
          工作集
        </RouterLink>
        <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
        <RouterLink
          :to="{ name: 'workbench-overview', params: { libraryId } }"
          class="max-w-40 truncate rounded px-1 py-0.5 font-medium hover:bg-muted"
        >
          {{ activeLibrary?.name ?? '…' }}
        </RouterLink>
        <template v-if="filesOpen">
          <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
          <span class="px-1 font-medium text-[var(--text-secondary)]" aria-current="page">文件</span>
        </template>
      </nav>
    </template>

    <template #nav="{ compact, canCollapse, indexMode, toggleCompact, closeIndex }">
      <WorkbenchNav
        :library-id="libraryId"
        :library-name="activeLibrary?.name"
        :compact="compact"
        :can-collapse="canCollapse"
        :index-mode="indexMode"
        @toggle-compact="toggleCompact"
        @close-index="closeIndex?.()"
      >
        <template v-if="indexMode" #index-context>
          <section aria-label="视图筛选">
            <p class="mb-2 font-mono text-2xs uppercase tracking-[var(--track-caps)] text-[var(--text-muted)]">
              LENS
            </p>
            <ul class="border-t border-[var(--wire-fine)]">
              <li v-for="item in lensTabs" :key="item.value" class="border-b border-[var(--wire-fine)]">
                <button
                  type="button"
                  :aria-pressed="lens === item.value"
                  class="flex min-h-11 w-full items-center justify-between px-2.5 text-left text-sm transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  :class="lens === item.value
                    ? 'bg-primary font-medium text-primary-foreground'
                    : 'text-foreground hover:bg-muted'"
                  :data-testid="`lens-${item.value}`"
                  @click="selectIndexLens(item.value, closeIndex)"
                >
                  <span class="truncate">{{ item.label }}</span>
                  <span
                    class="font-mono text-xs tabular-nums"
                    :class="item.value === 'attention' && lens !== 'attention' && item.count > 0 ? 'font-bold text-[var(--warning-ink)]' : ''"
                  >
                    {{ item.count }}
                  </span>
                </button>
              </li>
            </ul>
          </section>
        </template>
      </WorkbenchNav>
    </template>

    <template #main="{ tier }">
      <div class="relative flex min-h-0 flex-1 flex-col">
        <!-- Files view: a member of this library, addressed by its relative
         path. It covers the list rather than replacing it, so the list keeps
         its layout — and with it the selection, the filters and the scroll
         position. -->
        <div v-if="filesOpen" class="absolute inset-0 z-10 flex min-h-0 flex-col substrate">
          <RouterView v-slot="{ Component }">
            <component
              :is="Component"
              v-if="Component"
              :hosted-sidebar="true"
              :tier="tier"
              @open-sidebar="fileDrawerOpen = true"
            />
          </RouterView>
        </div>

        <section class="flex min-h-0 flex-1 flex-col" data-testid="overview">
          <!-- Mid/wide lens tabs: narrow accesses lenses inside the fullscreen Index -->
          <div
            v-if="tier !== 'narrow'"
            class="grid h-10 shrink-0 grid-cols-3 border-b border-[var(--wire-fine)] bg-card"
            role="tablist"
          >
            <button
              v-for="item in lensTabs"
              :key="item.value"
              type="button"
              role="tab"
              :aria-selected="lens === item.value"
              :data-testid="`lens-${item.value}`"
              class="flex items-center justify-between border-b-2 px-3 text-xs transition-colors rail:px-4"
              :class="lens === item.value
                ? 'border-[var(--invert-bg)] font-medium text-foreground'
                : 'border-transparent text-[var(--text-secondary)] hover:bg-muted/60'"
              @click="lens = item.value"
            >
              <span class="truncate">{{ item.label }}</span>
              <span
                class="font-mono text-xs tabular-nums"
                :class="item.value === 'attention' && lens !== 'attention' && item.count > 0 ? 'font-bold text-[var(--warning-ink)]' : ''"
              >
                {{ item.count }}
              </span>
            </button>
          </div>

          <!-- Mid/wide toolbar: search, order and (on mid tier) scan and cabin entry -->
          <div
            v-if="tier !== 'narrow' && (!lensEmpty || tier !== 'wide')"
            class="workbench-bar substrate-panel flex-nowrap"
          >
            <template v-if="!lensEmpty">
              <input
                v-model="search"
                type="search"
                placeholder="搜索文件夹"
                aria-label="搜索文件夹"
                data-testid="dir-search"
                class="field-input min-w-0 flex-1 text-[length:var(--input-font)]! rail:max-w-72 rail:text-xs!"
              >
              <div
                v-if="lens !== 'attention'"
                class="inline-flex shrink-0 border border-[var(--wire-control)]"
                role="group"
                aria-label="排序（降序）"
              >
                <button
                  v-for="item in SORTS"
                  :key="item.value"
                  type="button"
                  class="h-7 px-2 text-xs whitespace-nowrap transition-colors focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-[var(--wire-strong)]"
                  :class="sort === item.value
                    ? 'font-semibold text-foreground shadow-[inset_0_-2px_0_var(--invert-bg)]'
                    : 'text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)]'"
                  :aria-pressed="sort === item.value"
                  :data-testid="`sort-${item.value}`"
                  @click="sort = item.value"
                >
                  {{ item.label }}
                </button>
              </div>
            </template>

            <div v-if="tier === 'mid'" class="ml-auto flex shrink-0 items-center gap-1.5">
              <Button
                v-if="activeLibrary"
                size="xs"
                variant="outline"
                data-testid="scan-button"
                :disabled="scanningThisLibrary"
                @click="runScan()"
              >
                <ScanLine class="hidden size-3.5 rail:block" />
                {{ scanningThisLibrary ? '扫描中…' : '扫描' }}
              </Button>
              <Button
                v-if="scanningThisLibrary"
                size="xs"
                variant="ghost"
                data-testid="cancel-scan"
                @click="libraryScan.cancel"
              >
                <Square class="size-3" />
                取消
              </Button>
              <Button
                v-if="activeLibrary"
                size="xs"
                variant="outline"
                data-testid="open-cabin"
                @click="cabinOpen = true"
              >
                <SlidersHorizontal class="hidden size-3.5 rail:block" />
                控制舱
                <span v-if="intake.attention.value > 0" class="font-mono text-[var(--warning-ink)]">
                  {{ intake.attention.value }}
                </span>
              </Button>
            </div>
          </div>

          <!-- Narrow: on-demand clean inline search bar -->
          <div
            v-if="tier === 'narrow' && !lensEmpty && searchVisible"
            class="flex h-11 shrink-0 items-center gap-2 border-b border-[var(--wire-fine)] bg-card px-3"
          >
            <Search class="size-4 shrink-0 text-[var(--text-muted)]" aria-hidden="true" />
            <input
              ref="searchInput"
              v-model="search"
              type="search"
              placeholder="搜索文件夹"
              aria-label="搜索文件夹"
              data-testid="dir-search"
              class="min-w-0 flex-1 bg-transparent text-[length:var(--input-font)]! text-foreground placeholder:text-[var(--text-muted)] focus:outline-none"
            >
            <button
              type="button"
              aria-label="清空并关闭搜索"
              class="flex size-8 shrink-0 items-center justify-center text-[var(--text-muted)] hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11 pointer-coarse:min-w-11"
              @click="search = ''; searchOpen = false"
            >
              <X class="size-3.5" aria-hidden="true" />
            </button>
          </div>

          <!-- Non-wide transient telemetry lines (omitted when inline cabin shows them) -->
          <template v-if="tier !== 'wide' && !(tier === 'narrow' && isCabinActive)">
            <ScanProgressBar
              v-if="scan.libraryId === libraryId"
              class="substrate-panel"
              :status="scan.status"
              :terminal="scan.terminal"
              :files-scanned="scan.filesScanned"
              :dirs-scanned="scan.dirsScanned"
              :error-code="scan.errorCode"
              :error-message="scan.errorMessage"
            />
            <p
              v-if="mediaFactsLine"
              class="workbench-bar substrate-panel text-[var(--text-muted)]"
              data-testid="media-facts-status"
            >
              {{ mediaFactsLine }}
            </p>
          </template>

          <p
            v-if="createError"
            class="workbench-bar substrate-panel text-[var(--danger-ink)]"
            role="alert"
            data-testid="create-error"
          >
            {{ createError }}
          </p>
          <ul
            v-if="skipped.length"
            class="workbench-bar substrate-panel flex-col flex-nowrap items-start justify-center gap-0.5 text-[var(--text-secondary)]"
            data-testid="skipped-report"
          >
            <li v-for="item in skipped" :key="item.dir_id">
              <span>{{ dirPathOf.get(item.dir_id) ?? item.dir_id }}</span> — {{ SKIP_TEXT[item.reason] ?? item.reason }}
            </li>
          </ul>

          <!-- LENS: ATTENTION -->
          <AttentionTable
            v-if="lens === 'attention'"
            :items="filteredAttentionItems"
            :attention="intake.attention.value"
            :page="intake.page.value"
            :last-page="intake.lastPage.value"
            :can-open="intake.canOpen.value"
            :can-load="intake.canLoad.value"
            :running="intake.running.value"
            :current-pending="intake.currentPending.value"
            :ignore-pending="intake.ignorePending.value"
            :query-error="intake.query.isError.value"
            @open-workset="intake.openWorkset()"
            @ask-load="intake.askLoad()"
            @ignore-all-attention="intake.askIgnoreState('attention')"
            @show-all="lens = 'all'"
            @ignore-one="intake.ignoreOne($event)"
            @set-page="intake.setPage($event)"
          />

          <!-- LENS: ALL / BATCH -->
          <div v-else class="flex min-h-0 flex-1 flex-col overflow-hidden">
            <div
              v-if="lens === 'batch' && record && baseDirs.length > 0"
              class="workbench-bar substrate-panel justify-between"
              data-testid="batch-lens-bar"
            >
              <span class="text-[var(--text-secondary)]">这些文件夹会一起处理</span>
              <div class="flex items-center gap-1.5">
                <RouterLink
                  v-for="task in WORKSET_TASKS"
                  :key="task.name"
                  :to="{ name: task.name, params: { libraryId } }"
                  class="border border-[var(--wire-mid)] px-2 py-0.5 hover:bg-muted"
                >
                  {{ task.label }}
                </RouterLink>
              </div>
            </div>

            <p v-if="dirsPending" class="workbench-bar substrate-panel text-[var(--text-muted)]">正在读取文件夹…</p>
            <p v-else-if="dirsError" class="workbench-bar substrate-panel text-[var(--danger-ink)]">
              <AlertTriangle class="size-3.5" />{{ dirsError.code }} {{ dirsError.message }}
              <Button size="xs" variant="outline" @click="dirsQuery.refetch()">
                <RefreshCw class="size-3" />重试
              </Button>
            </p>
            <div
              v-else-if="dirs.length === 0"
              class="workbench-bar substrate-panel justify-between gap-2 text-[var(--text-muted)]"
              data-testid="no-dirs"
            >
              <span>还没有扫描结果。先扫描媒体库，这里会列出根目录下的所有文件夹。</span>
              <Button
                v-if="tier === 'narrow' && activeLibrary && !scanningThisLibrary"
                size="xs"
                variant="outline"
                @click="runScan()"
              >
                开始扫描
              </Button>
            </div>
            <div
              v-else-if="lens === 'batch' && baseDirs.length === 0"
              class="grid flex-1 place-content-center justify-items-center gap-3 p-8 text-xs text-[var(--text-muted)]"
              data-testid="empty-batch"
            >
              <p>当前工作集还没有文件夹。</p>
              <Button size="xs" data-testid="empty-batch-pick" @click="lens = 'all'">去勾选文件夹</Button>
            </div>
            <div v-else class="flex min-h-0 flex-1 flex-col overflow-hidden bg-card">
              <DirList
                :dirs="shownDirs"
                :selected-paths="ui.selectedDirPaths"
                :all-selected="allShownSelected"
                @select="(relPath, selected) => ui.setDirSelected(relPath, selected, dirs)"
                @select-all="onSelectAll"
                @open="openMember"
              >
                <template v-if="tier === 'narrow'" #header-end>
                  <button
                    type="button"
                    :data-testid="`sort-${sort === 'rjid' ? 'added' : 'rjid'}`"
                    :aria-label="`当前排序：${sort === 'rjid' ? 'RJ号' : '最近添加'}，点击切换`"
                    class="flex h-7 shrink-0 items-center gap-1 whitespace-nowrap border border-[var(--wire-control)] bg-background px-2 text-xs text-[var(--text-secondary)] hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11"
                    @click="sort = sort === 'rjid' ? 'added' : 'rjid'"
                  >
                    <ArrowUpDown class="size-3 shrink-0" aria-hidden="true" />
                    <span>{{ sort === 'rjid' ? 'RJ号' : '最近添加' }}</span>
                  </button>
                </template>
              </DirList>
            </div>
          </div>
        </section>
      </div>
    </template>

    <!-- Narrow inline Control Cabin / File Dossier -->
    <template #narrow-detail>
      <MemberFileSidebar
        v-if="filesOpen && overviewDirId"
        :library-id="libraryId"
        :dir-id="overviewDirId"
        :root-path="activeLibrary?.root_path ?? null"
        :in-drawer="false"
        :has-workset="Boolean(record)"
        :in-workset="openFolderInWorkset"
        :workset-pending="folderPending"
        @new-workset="startFolderEntry"
        @append-workset="appendFolder"
        @renamed="followRenamed"
      />
      <LibraryControlCabin
        v-else-if="cabinProps"
        v-bind="cabinProps"
        :in-drawer="false"
        @scan="runScan"
        @cancel-scan="libraryScan.cancel"
        @toggle-automation="intake.toggleAutomationStep"
        @select-attention-lens="lens = 'attention'; cabinOpen = false"
        @ask-load="intake.askLoad()"
        @ignore-pending="intake.askIgnoreState('pending')"
        @edit-library="openManager"
      />
    </template>

    <!-- Wide Tier Inline Detail Column -->
    <template #detail>
      <MemberFileSidebar
        v-if="filesOpen && overviewDirId"
        :library-id="libraryId"
        :dir-id="overviewDirId"
        :root-path="activeLibrary?.root_path ?? null"
        :has-workset="Boolean(record)"
        :in-workset="openFolderInWorkset"
        :workset-pending="folderPending"
        @new-workset="startFolderEntry"
        @append-workset="appendFolder"
        @renamed="followRenamed"
      />
      <LibraryControlCabin
        v-else-if="cabinProps"
        v-bind="cabinProps"
        @scan="runScan"
        @cancel-scan="libraryScan.cancel"
        @toggle-automation="intake.toggleAutomationStep"
        @select-attention-lens="lens = 'attention'"
        @ask-load="intake.askLoad()"
        @ignore-pending="intake.askIgnoreState('pending')"
        @edit-library="openManager"
      />
    </template>

    <!-- Mid Tier Modal Sheet Carriers -->
    <template #detail-modal>
      <Sheet
        v-if="activeLibrary && !filesOpen"
        :open="cabinOpen"
        title="控制舱"
        :description="activeLibrary.root_path"
        @close="cabinOpen = false"
      >
        <LibraryControlCabin
          v-if="cabinProps"
          v-bind="cabinProps"
          :in-drawer="true"
          @scan="runScan"
          @cancel-scan="libraryScan.cancel"
          @toggle-automation="intake.toggleAutomationStep"
          @select-attention-lens="lens = 'attention'; cabinOpen = false"
          @ask-load="intake.askLoad()"
          @ignore-pending="intake.askIgnoreState('pending')"
          @edit-library="openManager"
        />
      </Sheet>

      <Sheet
        v-if="filesOpen && overviewDirId"
        :open="fileDrawerOpen"
        title="文件夹档案"
        @close="fileDrawerOpen = false"
      >
        <MemberFileSidebar
          :library-id="libraryId"
          :dir-id="overviewDirId"
          :root-path="activeLibrary?.root_path ?? null"
          :in-drawer="true"
          :has-workset="Boolean(record)"
          :in-workset="openFolderInWorkset"
          :workset-pending="folderPending"
          @new-workset="startFolderEntry"
          @append-workset="appendFolder"
          @renamed="followRenamed"
        />
      </Sheet>
    </template>

    <!-- The scope bar belongs to the selection and lives in the page's own
       column, so it is reachable at every container tier. -->
    <template #bottom="{ tier }">
      <BatchPlanBar
        v-if="!filesOpen && !(tier === 'narrow' && isCabinActive) && lens !== 'attention' && ui.selectedDirPaths.length > 0"
        :selected-count="ui.selectedDirPaths.length"
        :member-limit="memberLimit"
        :loading="creating"
        :replacing="Boolean(record)"
        :audio-less-count="selectedWithoutAudio.length"
        @clear="ui.clearSelection()"
        @enter="startEnter"
      />
    </template>
  </WorkbenchShell>

  <LibraryManager
    v-if="managerOpen && activeLibrary"
    :open="managerOpen"
    :library="activeLibrary"
    :is-default="isDefaultLibrary"
    :saving="savingProps"
    :error="libraryEdit.error.value?.message"
    @close="managerOpen = false"
    @save="saveLibrary"
    @remove="removeLibrary"
  />

  <!-- The replace confirmation is a page-level decision, not a carrier: it is
       portalled, so it reaches the user at every container tier. -->
  <Modal
    :open="confirmOpen"
    title="替换当前工作集批次？"
    @update:open="confirmOpen = false"
  >
    <p class="text-xs">
      这个媒体库已有一个工作集批次。替换会删除所有 Task 的成员设置、当前计划与执行结果，且无法恢复；全局设置会保留。
    </p>
    <p class="text-xs text-[var(--text-muted)]">文件本身不会被修改。</p>
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" @click="confirmOpen = false">取消</Button>
      <Button size="sm" :disabled="creating" data-testid="confirm-replace" @click="submit">替换</Button>
    </div>
  </Modal>

  <!-- Load attention copies into current workset confirmation -->
  <Modal :open="intake.loadOpen.value" title="载入到工作集？" @update:open="intake.loadOpen.value = false">
    <p class="text-xs">
      将用 {{ intake.attention.value }} 个需注意的副本替换当前工作集，当前工作集中尚未执行的草稿和覆写会被丢弃。文件本身不会被修改。
    </p>
    <p v-if="intake.loadError.value" class="text-xs text-destructive" role="alert" data-testid="intake-load-error">
      {{ intake.loadError.value }}
    </p>
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" @click="intake.loadOpen.value = false">取消</Button>
      <Button size="sm" data-testid="intake-confirm-load" :disabled="intake.loadPending.value" @click="intake.load()">
        载入
      </Button>
    </div>
  </Modal>

  <!-- Bulk ignore confirmation -->
  <Modal
    :open="intake.confirmingIgnore.value !== null"
    :title="intake.confirmingIgnore.value === 'pending' ? '忽略全部待处理？' : '忽略全部需注意？'"
    @update:open="intake.confirmingIgnore.value = null"
  >
    <p class="text-xs">
      {{ intake.confirmingIgnore.value === 'pending' ? intake.pending.value : intake.attention.value }} 个副本将从入库整理中移除，之后不再自动处理。文件本身不会被修改。
    </p>
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" @click="intake.confirmingIgnore.value = null">取消</Button>
      <Button
        size="sm"
        data-testid="intake-confirm-ignore"
        :disabled="intake.ignorePending.value"
        @click="intake.confirmIgnore()"
      >
        忽略
      </Button>
    </div>
  </Modal>
</template>

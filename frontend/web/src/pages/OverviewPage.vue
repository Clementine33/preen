<script setup lang="ts">
import type { TaskTarget } from '@/features/libraries/BatchPlanBar.vue'
import type { IntakeLedgerItem, LibraryDir, ScanMode, SkippedFolder, SkippedReason } from '@/lib/api/types'
import { AlertTriangle, RefreshCw, ScanLine, SlidersHorizontal, Square } from '@lucide/vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref, watch, watchEffect } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import WorkbenchShell from '@/components/layout/WorkbenchShell.vue'
import { Button } from '@/components/ui/button'
import Modal from '@/components/ui/modal/Modal.vue'
import Sheet from '@/components/ui/modal/Sheet.vue'
import { useLibraryIntake } from '@/composables/use-library-intake'
import { useLibraryScan } from '@/composables/use-library-scan'
import { useToast } from '@/composables/use-toast'
import AttentionTable from '@/features/libraries/AttentionTable.vue'
import BatchPlanBar from '@/features/libraries/BatchPlanBar.vue'
import DirList from '@/features/libraries/DirList.vue'
import LibraryControlCabin from '@/features/libraries/LibraryControlCabin.vue'
import ScanProgressBar from '@/features/libraries/ScanProgressBar.vue'
import WorkbenchNav from '@/features/worksets/WorkbenchNav.vue'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { shorterIdSelection } from '@/lib/api/id-selection'
import { CONVERSION } from '@/lib/api/types'
import { newIdempotencyKey } from '@/lib/utils'
import { healthQueryOptions } from '@/queries/health'
import {
  deleteLibraryMutationOptions,
  dirsQueryOptions,
  updateLibraryMutationOptions,
  useLibraryList,
} from '@/queries/libraries'
import { useSetDefaultLibrary } from '@/queries/preferences'
import { createCurrentRecordMutationOptions, currentRecordQueryOptions } from '@/queries/worksets'
import { useLibraryUiStore } from '@/stores/library-ui'
import { useMediaFactsStore } from '@/stores/media-facts'
import { useScanStore } from '@/stores/scan'

/**
 * The workbench overview of one library (ADR 0001).
 *
 * The library IS the workbench: entering it provides unified folder,
 * intake-attention and current-batch lenses alongside a right control cabin
 * (inline on wide screens, drawer on mid/narrow) for scanning, intake
 * automation switches and library properties.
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

const { activeLibrary, defaultLibraryId } = useLibraryList()
const setDefault = useSetDefaultLibrary()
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

watch(libraryId, () => {
  lens.value = intake.page.value > 1
    ? 'attention'
    : 'all'
  cabinOpen.value = false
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

// ---- search, order & lenses -------------------------------------------

type DirSort = 'rjid' | 'added'
const SORTS: { value: DirSort, label: string }[] = [
  { value: 'rjid', label: 'RJ号' },
  { value: 'added', label: '最近添加' },
]
const search = ref('')
const sort = ref<DirSort>('rjid')

const batchDirPaths = computed(() => new Set((record.value?.members ?? []).map(member => member.rel_path)))

const attentionByPath = computed(() => {
  const map = new Map<string, IntakeLedgerItem>()
  for (const item of intake.items.value)
    map.set(item.rel_path, item)
  return map
})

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

function startEnter(target: TaskTarget) {
  pendingTarget = target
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

// ---- scanning ---------------------------------------------------------

const scanningThisLibrary = computed(() => scan.status === 'scanning' && scan.libraryId === libraryId.value)

async function runScan(mode?: ScanMode) {
  if (!libraryId.value)
    return
  await libraryScan.start(libraryId.value, mode)
}

// ---- cabin property mutations -----------------------------------------

const updatePropsMutation = useMutation(updateLibraryMutationOptions(api, queryClient))
const deletePropsMutation = useMutation(deleteLibraryMutationOptions(api, queryClient))
const savingProps = computed(() =>
  updatePropsMutation.isPending.value || deletePropsMutation.isPending.value || setDefault.isPending.value,
)

async function saveLibraryName(name: string) {
  if (!activeLibrary.value)
    return
  try {
    await updatePropsMutation.mutateAsync({
      id: activeLibrary.value.id,
      input: { name },
    })
  }
  catch (error) {
    toast.error(error, '保存名称失败')
  }
}

async function toggleSsd() {
  const lib = activeLibrary.value
  if (!lib)
    return
  try {
    await updatePropsMutation.mutateAsync({
      id: lib.id,
      input: {
        storage_class: lib.storage_class === 'ssd'
          ? 'hdd'
          : 'ssd',
      },
    })
  }
  catch (error) {
    toast.error(error, '更新存储类型失败')
  }
}

async function toggleDefault() {
  const lib = activeLibrary.value
  if (!lib)
    return
  try {
    await setDefault.mutateAsync(isDefaultLibrary.value ? null : lib.id)
  }
  catch (error) {
    toast.error(error, '更新默认媒体库失败')
  }
}

async function removeLibrary() {
  const lib = activeLibrary.value
  if (!lib)
    return
  if (
    !window.confirm(
      '删除这个媒体库条目？它的设置、处理记录、计划和执行结果都会一并删除；磁盘上的音频文件与 Delete/ 回收目录不会被删除。',
    )
  ) {
    return
  }
  try {
    await deletePropsMutation.mutateAsync(lib.id)
    cabinOpen.value = false
    await router.push({ name: 'worksets' })
  }
  catch (error) {
    toast.error(error, '删除媒体库失败')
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
const pageTitle = computed(() => (filesOpen.value ? '文件' : '概览与成员'))
const libraryRoot = computed(() => activeLibrary.value?.root_path ?? '')
</script>

<template>
  <WorkbenchShell
    nav-title="工作台"
    :detail-column="!filesOpen"
    :context-title="activeLibrary?.name ?? '…'"
    :context-page="pageTitle"
    :context-back-to="filesOpen ? { name: 'workbench-overview', params: { libraryId } } : { name: 'worksets' }"
    :context-back-label="filesOpen ? '概览与成员' : '工作集列表'"
  >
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
        <span
          v-if="!filesOpen && libraryRoot"
          class="ml-2 hidden truncate font-mono text-2xs tracking-[var(--track-data)] text-[var(--text-muted)] sm:inline"
          :title="libraryRoot"
        >
          {{ libraryRoot }}
        </span>
        <template v-if="filesOpen">
          <span aria-hidden="true" class="text-[var(--text-muted)]">/</span>
          <span class="px-1 font-medium text-[var(--text-secondary)]" aria-current="page">文件</span>
        </template>
      </nav>
    </template>

    <template #nav>
      <WorkbenchNav :library-id="libraryId" />
    </template>

    <template #main="{ tier }">
      <div class="relative flex min-h-0 flex-1 flex-col">
        <!-- Files view: a member of this library, addressed by its relative
           path. It covers the list rather than replacing it, so the list keeps
           its layout — and with it the selection, the filters and the scroll
           position. -->
        <div v-if="filesOpen" class="absolute inset-0 z-10 flex min-h-0 flex-col substrate">
          <RouterView />
        </div>

        <section class="flex min-h-0 flex-1 flex-col" data-testid="overview">
          <!-- Flush 3-Column Hard-Cut Lens Switcher -->
          <div class="grid shrink-0 grid-cols-3 border-b border-[var(--wire-strong)] bg-card">
            <button
              type="button"
              data-testid="lens-all"
              class="flex h-10 items-center justify-between border-r border-[var(--wire-fine)] px-3 text-xs transition-colors rail:px-4"
              :class="lens === 'all'
                ? 'bg-[var(--invert-bg)] font-semibold text-[var(--invert-fg)]'
                : 'text-[var(--text-secondary)] hover:bg-muted/60'"
              @click="lens = 'all'"
            >
              <span class="truncate">全部目录</span>
              <span class="font-mono text-xs tabular-nums">{{ dirs.length }}</span>
            </button>

            <button
              type="button"
              data-testid="lens-attention"
              class="flex h-10 items-center justify-between border-r border-[var(--wire-fine)] px-3 text-xs transition-colors rail:px-4"
              :class="lens === 'attention'
                ? 'bg-[var(--invert-bg)] font-semibold text-[var(--invert-fg)]'
                : 'text-[var(--text-secondary)] hover:bg-muted/60'"
              @click="lens = 'attention'"
            >
              <span class="truncate">入库需注意</span>
              <span
                class="font-mono text-xs tabular-nums"
                :class="lens !== 'attention' && intake.attention.value > 0 ? 'font-bold text-[var(--warning-ink)]' : ''"
              >
                {{ intake.attention.value }}
              </span>
            </button>

            <button
              type="button"
              data-testid="lens-batch"
              class="flex h-10 items-center justify-between px-3 text-xs transition-colors rail:px-4"
              :class="lens === 'batch'
                ? 'bg-[var(--invert-bg)] font-semibold text-[var(--invert-fg)]'
                : 'text-[var(--text-secondary)] hover:bg-muted/60'"
              @click="lens = 'batch'"
            >
              <span class="truncate">当前工作集</span>
              <span class="font-mono text-xs tabular-nums">{{ batchDirPaths.size }}</span>
            </button>
          </div>

          <!-- Instrument Filter & Non-Wide Action Toolbar -->
          <div class="flex shrink-0 flex-wrap items-center gap-2 border-b border-[var(--wire-fine)] substrate-panel px-4 py-2">
            <input
              v-model="search"
              type="search"
              placeholder="搜索文件夹"
              aria-label="搜索文件夹"
              data-testid="dir-search"
              class="field-input min-w-36 flex-1 rail:max-w-72"
            >
            <div v-if="lens !== 'attention'" class="seg" role="group" aria-label="排序（降序）">
              <button
                v-for="item in SORTS"
                :key="item.value"
                type="button"
                :aria-pressed="sort === item.value"
                :data-testid="`sort-${item.value}`"
                @click="sort = item.value"
              >
                {{ item.label }}
              </button>
            </div>

            <span v-if="lens !== 'attention'" class="text-xs text-[var(--text-secondary)]">
              文件夹（{{ search.trim() ? `${shownDirs.length} / ${baseDirs.length}` : baseDirs.length }}）
            </span>

            <div v-if="tier !== 'wide'" class="ml-auto flex flex-wrap items-center gap-1.5">
              <Button
                v-if="activeLibrary"
                size="xs"
                variant="outline"
                data-testid="scan-button"
                :disabled="scanningThisLibrary"
                @click="runScan()"
              >
                <ScanLine class="size-3.5" />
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
                data-testid="full-rescan-button"
                :disabled="scanningThisLibrary"
                @click="runScan('full')"
              >
                完整重扫
              </Button>
              <Button
                v-if="activeLibrary"
                size="xs"
                variant="outline"
                data-testid="open-cabin"
                @click="cabinOpen = true"
              >
                <SlidersHorizontal class="size-3.5" />
                控制舱
                <span v-if="intake.attention.value > 0" class="font-mono text-[var(--warning-ink)]">
                  {{ intake.attention.value }}
                </span>
              </Button>
            </div>
          </div>

          <!-- Non-wide transient telemetry lines -->
          <template v-if="tier !== 'wide'">
            <ScanProgressBar
              v-if="scan.libraryId === libraryId"
              :status="scan.status"
              :terminal="scan.terminal"
              :files-scanned="scan.filesScanned"
              :dirs-scanned="scan.dirsScanned"
              :error-code="scan.errorCode"
              :error-message="scan.errorMessage"
            />
            <p
              v-if="mediaFactsLine"
              class="border-b border-[var(--wire-fine)] px-4 py-1.5 text-xs text-[var(--text-muted)]"
              data-testid="media-facts-status"
            >
              {{ mediaFactsLine }}
            </p>
          </template>

          <p
            v-if="createError"
            class="border-b border-destructive/30 bg-destructive/10 px-4 py-2 text-xs text-destructive"
            role="alert"
            data-testid="create-error"
          >
            {{ createError }}
          </p>
          <ul
            v-if="skipped.length"
            class="space-y-0.5 border-b border-[var(--wire-fine)] bg-muted/20 px-4 py-2"
            data-testid="skipped-report"
          >
            <li v-for="item in skipped" :key="item.dir_id" class="text-xs text-[var(--text-secondary)]">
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
            @ignore-one="intake.ignoreOne($event)"
            @set-page="intake.setPage($event)"
          />

          <!-- LENS: ALL / BATCH -->
          <div v-else class="flex min-h-0 flex-1 flex-col overflow-hidden">
            <div
              v-if="lens === 'batch'"
              class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-[var(--wire-fine)] bg-muted/25 px-4 py-2 text-xs"
              data-testid="batch-lens-bar"
            >
              <span class="text-[var(--text-secondary)]">
                {{ record ? '当前工作集成员（所有作业共用此批次）' : '当前媒体库还没有工作集批次' }}
              </span>
              <div v-if="record" class="flex items-center gap-1.5">
                <RouterLink
                  :to="{ name: 'metadata-refresh', params: { libraryId } }"
                  class="border border-[var(--wire-mid)] px-2 py-0.5 hover:bg-[var(--invert-bg)] hover:text-[var(--invert-fg)]"
                >
                  获取元数据
                </RouterLink>
                <RouterLink
                  :to="{ name: 'rename', params: { libraryId } }"
                  class="border border-[var(--wire-mid)] px-2 py-0.5 hover:bg-[var(--invert-bg)] hover:text-[var(--invert-fg)]"
                >
                  重命名
                </RouterLink>
                <RouterLink
                  :to="{ name: 'conversion', params: { libraryId } }"
                  class="border border-[var(--wire-mid)] px-2 py-0.5 hover:bg-[var(--invert-bg)] hover:text-[var(--invert-fg)]"
                >
                  转换
                </RouterLink>
              </div>
            </div>

            <p v-if="dirsPending" class="p-4 text-xs text-[var(--text-muted)]">正在读取文件夹…</p>
            <p v-else-if="dirsError" class="flex items-center gap-1.5 p-4 text-xs text-destructive">
              <AlertTriangle class="size-3.5" />{{ dirsError.code }} {{ dirsError.message }}
              <Button size="xs" variant="outline" @click="dirsQuery.refetch()">
                <RefreshCw class="size-3" />重试
              </Button>
            </p>
            <p v-else-if="dirs.length === 0" class="p-4 text-xs text-[var(--text-muted)]" data-testid="no-dirs">
              还没有扫描结果。先扫描媒体库，这里会列出根目录下的所有文件夹。
            </p>
            <p v-else-if="lens === 'batch' && baseDirs.length === 0" class="p-4 text-xs text-[var(--text-muted)]" data-testid="empty-batch">
              当前工作集为空；切换到「全部目录」勾选文件夹即可建立工作集。
            </p>
            <div v-else class="flex min-h-0 flex-1 flex-col overflow-hidden bg-card">
              <DirList
                :dirs="shownDirs"
                :selected-paths="ui.selectedDirPaths"
                :all-selected="allShownSelected"
                :attention-by-path="attentionByPath"
                :batch-paths="batchDirPaths"
                @select="(relPath, selected) => ui.setDirSelected(relPath, selected, dirs)"
                @select-all="onSelectAll"
                @open="openMember"
              />
            </div>
          </div>
        </section>
      </div>
    </template>

    <!-- Wide Tier Inline Control Cabin -->
    <template #detail>
      <LibraryControlCabin
        v-if="activeLibrary && !filesOpen"
        :library="activeLibrary"
        :is-default="isDefaultLibrary"
        :dir-count="dirs.length"
        :media-facts-line="mediaFactsLine"
        :scanning-this-library="scanningThisLibrary"
        :scan-active-for-this-library="scan.libraryId === libraryId"
        :scan-status="scan.status"
        :scan-terminal="scan.terminal"
        :files-scanned="scan.filesScanned"
        :dirs-scanned="scan.dirsScanned"
        :scan-error-code="scan.errorCode"
        :scan-error-message="scan.errorMessage"
        :pending="intake.pending.value"
        :attention="intake.attention.value"
        :last-run="intake.lastRun.value"
        :running="intake.running.value"
        :finished-at="intake.finishedAt.value"
        :can-open="intake.canOpen.value"
        :can-load="intake.canLoad.value"
        :can-enable-intake="intake.canEnableIntake.value"
        :current-pending="intake.currentPending.value"
        :ignore-pending="intake.ignorePending.value"
        :switch-updating="intake.switchUpdating.value"
        :intake-error="intake.query.isError.value"
        :saving-props="savingProps"
        @scan="runScan"
        @cancel-scan="libraryScan.cancel"
        @toggle-intake="intake.toggleIntakeStep"
        @select-attention-lens="lens = 'attention'"
        @open-workset="intake.openWorkset()"
        @ask-load="intake.askLoad()"
        @ignore-pending="intake.askIgnoreState('pending')"
        @save-name="saveLibraryName"
        @toggle-ssd="toggleSsd"
        @toggle-default="toggleDefault"
        @delete-library="removeLibrary"
      />
    </template>

    <!-- The scope bar belongs to the selection and lives in the page's own
         column, so it is reachable at every container tier. -->
    <template #bottom>
      <BatchPlanBar
        v-if="!filesOpen && lens !== 'attention' && ui.selectedDirPaths.length > 0"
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

  <!-- Mid / Narrow Drawer Control Cabin -->
  <Sheet
    v-if="activeLibrary && !filesOpen"
    :open="cabinOpen"
    title="控制舱"
    :description="activeLibrary.root_path"
    @close="cabinOpen = false"
  >
    <LibraryControlCabin
      :library="activeLibrary"
      :is-default="isDefaultLibrary"
      :dir-count="dirs.length"
      :media-facts-line="mediaFactsLine"
      :scanning-this-library="scanningThisLibrary"
      :scan-active-for-this-library="scan.libraryId === libraryId"
      :scan-status="scan.status"
      :scan-terminal="scan.terminal"
      :files-scanned="scan.filesScanned"
      :dirs-scanned="scan.dirsScanned"
      :scan-error-code="scan.errorCode"
      :scan-error-message="scan.errorMessage"
      :pending="intake.pending.value"
      :attention="intake.attention.value"
      :last-run="intake.lastRun.value"
      :running="intake.running.value"
      :finished-at="intake.finishedAt.value"
      :can-open="intake.canOpen.value"
      :can-load="intake.canLoad.value"
      :can-enable-intake="intake.canEnableIntake.value"
      :current-pending="intake.currentPending.value"
      :ignore-pending="intake.ignorePending.value"
      :switch-updating="intake.switchUpdating.value"
      :intake-error="intake.query.isError.value"
      :saving-props="savingProps"
      :in-drawer="true"
      @scan="runScan"
      @cancel-scan="libraryScan.cancel"
      @toggle-intake="intake.toggleIntakeStep"
      @select-attention-lens="lens = 'attention'; cabinOpen = false"
      @open-workset="intake.openWorkset()"
      @ask-load="intake.askLoad()"
      @ignore-pending="intake.askIgnoreState('pending')"
      @save-name="saveLibraryName"
      @toggle-ssd="toggleSsd"
      @toggle-default="toggleDefault"
      @delete-library="removeLibrary"
    />
  </Sheet>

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

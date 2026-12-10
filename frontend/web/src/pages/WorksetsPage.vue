<script setup lang="ts">
import type { CreateLibraryInput, StorageClass } from '@/lib/api/types'
import { AlertTriangle, LibraryBig, Plus, RefreshCw } from '@lucide/vue'
import { useMutation, useQueryClient } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { RouterLink } from 'vue-router'
import GlobalMenu from '@/components/layout/GlobalMenu.vue'
import { Button } from '@/components/ui/button'
import LibraryManager from '@/features/libraries/LibraryManager.vue'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import {
  createLibraryMutationOptions,
  deleteLibraryMutationOptions,
  updateLibraryMutationOptions,
  useLibraryList,
} from '@/queries/libraries'
import { useSetDefaultLibrary } from '@/queries/preferences'
import { useLibraryUiStore } from '@/stores/library-ui'

/**
 * 工作集 — the media-library selection (`/worksets`, ADR 0001; ADR 0003).
 *
 * The product entry keeps the name 工作集, and what it selects is a media
 * library: choosing one enters its workbench, where browsing, conversion and
 * file management all happen. The old global 媒体库 entry is gone with this
 * page, and no old link is maintained.
 */
const api = useApiClient()
const queryClient = useQueryClient()
const ui = useLibraryUiStore()

const { query, librariesData, defaultLibraryId } = useLibraryList()
const setDefault = useSetDefaultLibrary()
const libraries = computed(() => librariesData.value)
const loading = computed(() => query.isPending.value && !query.data.value)

const managerOpen = ref(false)
const editing = ref(false)
const saving = ref(false)

const createMutation = useMutation(createLibraryMutationOptions(api, queryClient))
const updateMutation = useMutation(updateLibraryMutationOptions(api, queryClient))
const deleteMutation = useMutation(deleteLibraryMutationOptions(api, queryClient))

const editingLibrary = computed(() =>
  editing.value
    ? (libraries.value.find(library => library.id === ui.activeLibraryId) ?? null)
    : null,
)

const pageError = computed(() => {
  const queryError = query.error.value
  if (queryError)
    return errorDetails(queryError)
  for (const mutation of [createMutation, updateMutation, deleteMutation]) {
    if (mutation.error.value)
      return errorDetails(mutation.error.value)
  }
  return null
})

// The dialog states the reason in the product's language for the refusal it can cause itself.
const dialogError = computed(() =>
  pageError.value?.code === 'INTAKE_REQUIRES_SUCCESSFUL_SCAN'
    ? '最近一次扫描未成功（或从未扫描），暂不能开启入库整理；请先成功扫描一次。'
    : pageError.value?.message,
)

function openAdd() {
  editing.value = false
  managerOpen.value = true
}

function openEdit(libraryId: string) {
  editing.value = true
  ui.setActiveLibrary(libraryId)
  managerOpen.value = true
}

async function saveLibrary(
  { storage_class, is_default, intake_metadata_refresh, intake_rename, ...input }: CreateLibraryInput & {
    storage_class: StorageClass
    is_default?: boolean
    intake_metadata_refresh?: boolean
    intake_rename?: boolean
  },
) {
  saving.value = true
  try {
    if (editing.value && editingLibrary.value) {
      const id = editingLibrary.value.id
      await updateMutation.mutateAsync({
        id,
        input: {
          name: input.name,
          storage_class,
          intake_metadata_refresh,
          intake_rename,
        },
      })
      if (is_default !== undefined && is_default !== (defaultLibraryId.value === id))
        await setDefault.mutateAsync(is_default ? id : null)
    }
    else {
      const created = await createMutation.mutateAsync(input)
      ui.setActiveLibrary(created.id)
      // Create takes no storage class; a new library starts on HDD. Once it
      // exists, a failed follow-up reopens it as an edit rather than a re-create.
      editing.value = true
      if (storage_class !== 'hdd') {
        await updateMutation.mutateAsync({
          id: created.id,
          input: { storage_class },
        })
      }
    }
    managerOpen.value = false
  }
  catch {
    // Mutation errors surface in the page banner; the dialog stays open.
  }
  finally {
    saving.value = false
  }
}

async function removeLibrary(id: string) {
  if (
    !window.confirm(
      '删除这个媒体库条目？它的设置、处理记录、计划和执行结果都会一并删除；磁盘上的音频文件与 Delete/ 回收目录不会被删除。',
    )
  ) {
    return
  }
  saving.value = true
  try {
    await deleteMutation.mutateAsync(id)
    managerOpen.value = false
  }
  catch {
    // Keep the dialog open and expose the mutation error in the banner.
  }
  finally {
    saving.value = false
  }
}

async function retryPage() {
  for (const mutation of [createMutation, updateMutation, deleteMutation]) mutation.reset()
  await query.refetch()
}
</script>

<template>
  <section class="flex h-full min-w-0 flex-col substrate" data-testid="worksets-page">
    <header class="page-head">
      <GlobalMenu />
      <div class="min-w-0 flex-1">
        <h1 class="font-heading text-sm font-semibold">工作集</h1>
      </div>
      <button class="btn btn-s" type="button" data-testid="worksets-new" @click="openAdd">+ NEW</button>
    </header>

    <div
      v-if="pageError"
      data-testid="page-error"
      class="flex items-center gap-3 border-b border-destructive/30 bg-destructive/10 px-5 py-3 text-xs text-destructive"
    >
      <AlertTriangle class="size-4 shrink-0" />
      <span v-if="pageError.code" class="shrink-0 font-mono font-semibold">{{ pageError.code }}</span>
      <span class="min-w-0 flex-1">{{ pageError.message }}</span>
      <Button data-testid="retry-page" class="h-11 rail:h-7" variant="outline" size="sm" @click="retryPage">
        <RefreshCw class="size-3.5" />
        重试
      </Button>
    </div>

    <div class="min-h-0 flex-1 overflow-y-auto">
      <div v-if="loading" class="grid h-full place-items-center text-xs text-muted-foreground">
        正在连接媒体库…
      </div>

      <div
        v-else-if="libraries.length === 0"
        class="grid h-full place-items-center px-6 text-center"
        data-testid="libraries-empty"
      >
        <div class="max-w-md border border-dashed border-[var(--wire-mid)] px-8 py-10">
          <div class="mx-auto grid size-10 place-items-center border border-border">
            <Plus class="size-4 text-muted-foreground" />
          </div>
          <h1 class="mt-4 font-heading text-lg font-semibold">还没有媒体库</h1>
          <p class="mt-2 text-xs leading-5 text-muted-foreground">
            添加一个音频根目录，扫描它的直接子文件夹，然后进入工作台浏览与转换。
          </p>
          <Button data-testid="empty-add-library" class="mt-5 h-11 rail:h-7" size="sm" @click="openAdd">
            添加媒体库
          </Button>
        </div>
      </div>

      <ul v-else class="mx-auto max-w-3xl space-y-1.5 p-4">
        <li
          v-for="library in libraries" :key="library.id"
          class="flex items-stretch border border-[var(--wire-mid)] bg-background hover:border-[var(--wire-strong)]"
        >
          <RouterLink
            :to="{ name: 'workbench-overview', params: { libraryId: library.id } }"
            class="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset"
            :data-testid="`library-${library.id}`"
          >
            <LibraryBig class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <span class="min-w-0 flex-1">
              <span class="block truncate font-heading text-sm font-semibold">{{ library.name }}</span>
              <span class="block truncate text-xs text-[var(--text-secondary)]">{{ library.root_path }}</span>
            </span>
            <span
              v-if="library.id === defaultLibraryId"
              class="shrink-0 text-xs text-[var(--text-secondary)]"
              :data-testid="`default-${library.id}`"
            >
              默认
            </span>
          </RouterLink>
          <!-- A segment of the row's own frame, not a second button beside it:
               one outline, a hairline between, and the segment inverts on hover. -->
          <button
            type="button"
            class="shrink-0 border-l border-[var(--wire-mid)] px-3 font-mono text-2xs tracking-[var(--track-caps)] text-[var(--text-secondary)] hover:bg-[var(--invert-bg)] hover:text-[var(--invert-fg)] focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset pointer-coarse:min-w-14"
            :aria-label="`编辑 ${library.name}`"
            :data-testid="`edit-${library.id}`"
            @click="openEdit(library.id)"
          >
            EDIT
          </button>
        </li>
      </ul>
    </div>

    <LibraryManager
      v-if="managerOpen"
      :open="managerOpen"
      :library="editingLibrary"
      :is-default="editingLibrary?.id === defaultLibraryId"
      :saving="saving"
      :error="dialogError"
      @close="managerOpen = false"
      @save="saveLibrary"
      @remove="removeLibrary"
    />
  </section>
</template>

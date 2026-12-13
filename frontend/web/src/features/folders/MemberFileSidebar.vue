<script setup lang="ts">
import { FolderOpen } from '@lucide/vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, nextTick, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { useToast } from '@/composables/use-toast'
import { requestRefusalText } from '@/features/folders/file-ops'
import MemberWorkCard from '@/features/folders/MemberWorkCard.vue'
import { computeTreeStats, joinCopyPath } from '@/features/folders/tree-stats'
import { fmtSize } from '@/features/work-detail/derive'
import { useApiClient } from '@/lib/api/client'
import { useDesktopAdapter } from '@/lib/desktop/desktop-adapter'
import { memberTreeQueryOptions, renameMemberFolderMutationOptions } from '@/queries/libraries'
import { useWorkDetail } from '@/queries/works'

/**
 * Read-only dossier sidebar for `overview-files` (wide inline 380px rail and
 * mid/narrow Sheet drawer). Shares the member tree and work detail queries
 * with `MemberFiles`, rendering a `WORK` (or `FOLDER` fallback) plate, an
 * `INVENTORY` telemetry plate and an `ACTIONS` plate on the folder itself:
 * renaming it (records move, nothing is rescanned) and taking it into the
 * library's workset. The workset writes belong to the page, which owns the
 * record and its replace confirmation; this plate only asks for them.
 * The conversion entry shows the same dossier without the ACTIONS plate: its
 * folder is already a member of the record.
 */
const props = withDefaults(
  defineProps<{
    libraryId: string
    dirId: string | null
    rootPath?: string | null
    inDrawer?: boolean
    /** Offer the ACTIONS plate (rename, workset entry). */
    folderActions?: boolean
    /** The library has a current workset to add to. */
    hasWorkset?: boolean
    /** This folder is already one of its members. */
    inWorkset?: boolean
    /** A workset write is in flight. */
    worksetPending?: boolean
  }>(),
  {
    rootPath: null,
    inDrawer: false,
    folderActions: true,
    hasWorkset: false,
    inWorkset: false,
    worksetPending: false,
  },
)

const emit = defineEmits<{
  newWorkset: []
  appendWorkset: []
  /** The folder now lives at another dir_id; the page follows it. */
  renamed: [dirId: string]
}>()

const api = useApiClient()
const adapter = useDesktopAdapter()
const toast = useToast()

const treeQuery = useQuery(() => memberTreeQueryOptions(api, props.libraryId, props.dirId))
const tree = computed(() => treeQuery.data.value?.tree ?? null)
const workRj = computed(() => treeQuery.data.value?.rj ?? null)
const memberPath = computed(() => treeQuery.data.value?.member_path ?? null)
const copyPath = computed(() => joinCopyPath(props.rootPath, memberPath.value))

const { work } = useWorkDetail(() => workRj.value)
const hasWork = computed(() => Boolean(workRj.value && work.value))

const stats = computed(() => computeTreeStats(tree.value))
const folderName = computed(() => tree.value?.name ?? memberPath.value?.split('/').pop() ?? '—')
const canOpenFolder = computed(() => Boolean(adapter.openFolder && copyPath.value))

// ---- rename -------------------------------------------------------------

const queryClient = useQueryClient()
const renameMutation = useMutation(() => renameMemberFolderMutationOptions(api, queryClient, props.libraryId))
const editing = ref(false)
const draftName = ref('')
const renameError = ref<string | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)

watch(() => props.dirId, () => {
  editing.value = false
  renameError.value = null
})

async function startRename() {
  draftName.value = folderName.value
  renameError.value = null
  editing.value = true
  await nextTick()
  nameInput.value?.select()
}

async function submitRename() {
  if (!props.dirId || renameMutation.isPending.value)
    return
  // A name is never padded: outer spaces (typed, pasted or kept from an old
  // name) would be refused as INVALID_NAME, so they are dropped here.
  const name = draftName.value.trim()
  if (!name || name === folderName.value) {
    editing.value = false
    return
  }
  renameError.value = null
  try {
    const result = await renameMutation.mutateAsync({ dirId: props.dirId, name })
    editing.value = false
    emit('renamed', result.dir_id)
  }
  catch (e) {
    const failure = e as { code?: string, message?: string }
    renameError.value = requestRefusalText(failure.code ?? 'REQUEST_REFUSED', failure.message ?? '无法重命名')
  }
}

async function openFolder() {
  if (!adapter.openFolder || !copyPath.value)
    return
  try {
    await adapter.openFolder(copyPath.value)
  }
  catch (e) {
    toast.error(e, '无法打开文件夹')
  }
}
</script>

<template>
  <div
    class="space-y-4 text-xs"
    :class="inDrawer ? '' : 'p-4'"
    data-testid="member-file-sidebar"
  >
    <!-- Band 1: Bound work card or unbound folder fallback -->
    <section>
      <MemberWorkCard
        v-if="workRj && hasWork"
        variant="plate"
        :rj="workRj"
        :size="stats.totalBytes"
        :path="copyPath"
      />
      <div v-else class="plate" data-testid="folder-dossier-card">
        <div class="strip">
          <span class="strip-name lbl">FOLDER</span>
          <span v-if="workRj" class="lbl">{{ workRj }}</span>
        </div>

        <div class="bg-background px-3 py-2.5">
          <p
            class="font-heading text-sm font-semibold leading-5 text-foreground [overflow-wrap:anywhere]"
            data-testid="folder-dossier-name"
          >
            {{ folderName }}
          </p>
          <p
            v-if="memberPath && memberPath !== folderName"
            class="mt-0.5 text-xs text-[var(--text-muted)] [overflow-wrap:anywhere]"
          >
            {{ memberPath }}
          </p>
        </div>

        <button
          v-if="canOpenFolder"
          type="button"
          class="flex h-9 w-full items-center justify-center gap-1.5 plate-btn text-xs text-[var(--text-secondary)]"
          data-testid="folder-path-open"
          @click="openFolder"
        >
          <FolderOpen class="size-3.5" aria-hidden="true" />
          <span>打开目录</span>
        </button>
      </div>
    </section>

    <!-- Band 2: Inventory telemetry plate -->
    <section v-if="tree">
      <div class="plate" data-testid="inventory-plate">
        <div class="strip">
          <span class="strip-name lbl">INVENTORY</span>
          <span v-if="stats.audioCount > 0" class="lbl lbl-xs">{{ stats.audioCount }} 音频</span>
        </div>

        <div class="grid grid-cols-3 gap-px bg-[var(--wire-fine)] text-center">
          <div class="bg-background px-2 py-2.5">
            <span class="lbl lbl-xs block">总大小</span>
            <span class="plate-value font-medium" data-testid="inventory-size">
              {{ fmtSize(stats.totalBytes) }}B
            </span>
          </div>
          <div class="bg-background px-2 py-2.5">
            <span class="lbl lbl-xs block">文件</span>
            <span class="plate-value font-medium" data-testid="inventory-files">
              {{ stats.fileCount }}
            </span>
          </div>
          <div class="bg-background px-2 py-2.5">
            <span class="lbl lbl-xs block">子目录</span>
            <span class="plate-value font-medium" data-testid="inventory-dirs">
              {{ stats.dirCount }}
            </span>
          </div>
        </div>

        <div class="bg-background px-3 py-2.5" data-testid="inventory-formats">
          <span class="lbl lbl-xs block">格式分布</span>
          <div v-if="stats.formats.length > 0" class="mt-1.5 flex flex-wrap gap-1.5">
            <span
              v-for="item in stats.formats"
              :key="item.label"
              class="inline-flex items-center gap-1 border px-1.5 py-0.5 font-mono text-2xs tracking-[var(--track-data)] tabular-nums"
              :class="item.isAudio ? 'border-[var(--wire-mid)] text-foreground' : 'border-[var(--wire-fine)] text-[var(--text-secondary)]'"
              :title="`${item.label}: ${fmtSize(item.bytes)}B`"
            >
              {{ item.label }} {{ item.count }}
            </span>
          </div>
          <span v-else class="mt-1 block text-xs text-[var(--text-muted)]">空目录</span>
        </div>

      </div>
    </section>

    <!-- Band 3: Actions on the folder itself -->
    <section v-if="tree && folderActions">
      <div class="plate" data-testid="folder-actions-plate">
        <div class="strip">
          <span class="strip-name lbl">ACTIONS</span>
        </div>

        <div class="bg-background px-3 py-2.5">
          <span class="lbl lbl-xs block">文件夹名称</span>
          <form v-if="editing" class="mt-1 flex items-center gap-1.5" @submit.prevent="submitRename">
            <input
              ref="nameInput"
              v-model="draftName"
              aria-label="新文件夹名称"
              data-testid="folder-rename-input"
              class="h-8 min-w-0 flex-1 rounded-md border border-input bg-transparent px-2 text-xs focus-visible:border-[var(--wire-strong)] focus-visible:outline-none"
              :disabled="renameMutation.isPending.value"
              @keydown.esc.prevent="editing = false"
            >
            <Button type="submit" size="xs" :disabled="renameMutation.isPending.value" data-testid="folder-rename-save">保存</Button>
            <Button type="button" size="xs" variant="ghost" @click="editing = false">取消</Button>
          </form>
          <div v-else class="mt-1 flex items-center gap-1.5">
            <span class="min-w-0 flex-1 font-mono text-xs [overflow-wrap:anywhere]" data-testid="folder-current-name">{{ folderName }}</span>
            <Button size="xs" variant="outline" data-testid="folder-rename" @click="startRename">重命名</Button>
          </div>
          <p v-if="renameError" class="mt-1 text-xs text-[var(--danger-ink)]" role="alert" data-testid="folder-rename-error">
            {{ renameError }}
          </p>
          <p v-else class="mt-1 text-xs text-[var(--text-muted)]">名称须恰好包含一个作品号</p>
        </div>

        <div class="flex gap-1.5 bg-background px-3 py-2.5">
          <Button
            size="xs"
            variant="outline"
            class="flex-1"
            :disabled="worksetPending"
            data-testid="folder-new-workset"
            @click="emit('newWorkset')"
          >
            新建工作集
          </Button>
          <Button
            v-if="hasWorkset"
            size="xs"
            variant="outline"
            class="flex-1"
            :disabled="worksetPending || inWorkset"
            data-testid="folder-append-workset"
            @click="emit('appendWorkset')"
          >
            {{ inWorkset ? '已在工作集中' : '添加到工作集' }}
          </Button>
        </div>
      </div>
    </section>
  </div>
</template>

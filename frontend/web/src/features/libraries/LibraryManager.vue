<script setup lang="ts">
import type { CreateLibraryInput, Library, StorageClass, UpdateLibraryInput } from '@/lib/api/types'
import { FolderOpen } from '@lucide/vue'
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import Modal from '@/components/ui/modal/Modal.vue'
import { useDesktopAdapter } from '@/lib/desktop/desktop-adapter'

const props = defineProps<{
  open: boolean
  library?: Library | null
  /** Whether `library` is the Default Library now; the checkbox starts from it. */
  isDefault?: boolean
  saving?: boolean
  /** The server's refusal of the last save (e.g. intake needs a successful scan), shown inside the dialog. */
  error?: string | null
}>()
const emit = defineEmits<{
  close: []
  // `is_default` rides along only for an existing library: the Default Library
  // names one that exists, so a new library is set default by editing it.
  // `changes` likewise: only the settings edited since the form opened, so a
  // save never re-sends values another client may have changed meanwhile.
  // The host reports each written PATCH through `committed`, so a retry after
  // a later failure diffs against what the server now holds.
  save: [value: CreateLibraryInput & {
    storage_class: StorageClass
    remote: boolean
    auto_scan: boolean
    is_default?: boolean
    changes?: UpdateLibraryInput
    committed?: (fields: UpdateLibraryInput) => void
  }]
  remove: [id: string]
}>()

const adapter = useDesktopAdapter()
const name = ref('')
const rootPath = ref('')
const ssd = ref(false)
const remote = ref(false)
const autoScan = ref(true)
const makeDefault = ref(false)

function settings() {
  return {
    name: name.value,
    storage_class: (ssd.value ? 'ssd' : 'hdd') as StorageClass,
    remote: remote.value,
    auto_scan: autoScan.value,
  }
}
let initial = settings()
// Bumped whenever the dialog opens, closes or changes library: a folder picked for an older flow is dropped.
let flow = 0

// Keyed by id, not object: a library refetch (e.g. after a scan) must not wipe unsaved edits.
watch(
  [
    () => props.open,
    () => props.library?.id,
  ],
  ([open, id], [wasOpen, oldId]) => {
    flow++
    if (!open)
      return
    // A create just became an edit: keep the user's settings for the follow-up
    // PATCH (and its retry), diffing them against the new library's defaults.
    // The root is now fixed: show the one the server created, not a later edit.
    if (wasOpen && !oldId && id && props.library) {
      const created = props.library
      rootPath.value = created.root_path
      initial = {
        name: created.name,
        storage_class: created.storage_class,
        remote: created.remote,
        auto_scan: created.auto_scan,
      }
      return
    }
    name.value = props.library?.name ?? ''
    rootPath.value = props.library?.root_path ?? ''
    ssd.value = props.library?.storage_class === 'ssd'
    remote.value = props.library?.remote ?? false
    autoScan.value = props.library?.auto_scan ?? true
    makeDefault.value = props.isDefault ?? false
    initial = settings()
  },
  { immediate: true },
)

async function pickFolder() {
  const mine = flow
  const picked = await adapter.pickFolder?.()
  if (picked && mine === flow)
    rootPath.value = picked
}

function submit() {
  if (!name.value || !rootPath.value)
    return
  const current = settings()
  emit('save', {
    ...current,
    root_path: rootPath.value,
    ...(props.library
      ? {
          is_default: makeDefault.value,
          changes: Object.fromEntries(
            Object.entries(current).filter(([key, value]) => value !== initial[key as keyof typeof initial]),
          ) as UpdateLibraryInput,
          committed: (fields: UpdateLibraryInput) => Object.assign(initial, fields),
        }
      : {}),
  })
}
</script>

<template>
  <Modal
    :open="open"
    :title="library ? '编辑媒体库' : '添加媒体库'"
    description="每个条目指向一个音频根目录。可以添加多个媒体库。"
    class="pb-[max(1.25rem,env(safe-area-inset-bottom))]"
    @close="emit('close')"
  >
    <form @submit.prevent="submit">
      <label class="block text-sm font-medium" for="library-name">名称</label>
      <input
        id="library-name"
        v-model="name"
        required
        autocomplete="off"
        class="mt-1.5 h-11 w-full rounded-md border border-input bg-transparent px-3 text-[length:var(--input-font)] focus-visible:border-[var(--wire-strong)] focus-visible:outline-none rail:h-9 rail:text-sm"
      >

      <label class="mt-4 block text-sm font-medium" for="library-root">根目录</label>
      <div class="mt-1.5 flex gap-2">
        <input
          id="library-root"
          v-model="rootPath"
          required
          :readonly="!!library"
          data-testid="library-root"
          autocomplete="off"
          spellcheck="false"
          class="h-11 min-w-0 flex-1 rounded-md border border-input bg-transparent px-3 font-mono text-[length:var(--input-font)] focus-visible:border-[var(--wire-strong)] focus-visible:outline-none rail:h-9 rail:text-xs"
          placeholder="/home/me/music 或 D:\Music"
        >
        <Button v-if="!library && adapter.pickFolder" class="h-11 shrink-0 rail:h-8" type="button" variant="outline" :disabled="saving" @click="pickFolder">
          <FolderOpen class="size-4" />
          选择文件夹
        </Button>
      </div>
      <p class="mt-1.5 text-xs text-muted-foreground">
        <template v-if="library">
          根目录创建后不可更改；要换目录，请删除媒体库后重新添加。
        </template>
        <template v-else-if="adapter.pickFolder">
          选择文件夹或直接粘贴路径。
        </template>
        <template v-else>
          填写 Preen 服务所在机器上的路径，路径会原样发送给后端。
        </template>
      </p>

      <label class="mt-4 flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
        <input v-model="ssd" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-ssd">
        <span>
          <span class="block text-sm font-medium">媒体在 SSD 上</span>
          <span class="mt-0.5 block text-xs text-muted-foreground">
            决定读取媒体信息和转换时的并行宽度。
          </span>
        </span>
      </label>

      <label class="mt-4 flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
        <input v-model="remote" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-remote">
        <span>
          <span class="block text-sm font-medium">远程盘</span>
          <span class="mt-0.5 block text-xs text-muted-foreground">
            媒体经网络挂载时勾选；漏标会让库存静默落后于磁盘。
          </span>
        </span>
      </label>

      <label class="mt-4 flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
        <input v-model="autoScan" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-auto-scan">
        <span>
          <span class="block text-sm font-medium">自动扫描</span>
        </span>
      </label>

      <label v-if="library" class="mt-4 flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
        <input v-model="makeDefault" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-default">
        <span>
          <span class="block text-sm font-medium">设为默认媒体库</span>
        </span>
      </label>

      <p v-if="error" role="alert" class="mt-4 text-sm text-destructive" data-testid="library-error">
        {{ error }}
      </p>

      <div class="mt-6 flex flex-wrap items-center gap-2 border-t border-border pt-4">
        <Button
          v-if="library"
          class="h-11 rail:h-8"
          type="button"
          variant="destructive"
          :disabled="saving"
          @click="emit('remove', library.id)"
        >
          删除媒体库
        </Button>
        <Button type="button" variant="ghost" class="ml-auto h-11 rail:h-8" @click="emit('close')">取消</Button>
        <Button class="h-11 rail:h-8" type="submit" :disabled="saving || !name || !rootPath">
          {{ saving ? '保存中…' : '保存' }}
        </Button>
      </div>
    </form>
  </Modal>
</template>

<script setup lang="ts">
import type { CreateLibraryInput, Library, StorageClass } from '@/lib/api/types'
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
  // The intake switches ride along the same way: only an existing library has a scan to allow them.
  save: [value: CreateLibraryInput & {
    storage_class: StorageClass
    is_default?: boolean
    intake_metadata_refresh?: boolean
    intake_rename?: boolean
  }]
  remove: [id: string]
}>()

const adapter = useDesktopAdapter()
const name = ref('')
const rootPath = ref('')
const ssd = ref(false)
const makeDefault = ref(false)
const intakeMetadata = ref(false)
const intakeRename = ref(false)

watch(
  () => [props.open, props.library] as const,
  () => {
    if (!props.open)
      return
    name.value = props.library?.name ?? ''
    rootPath.value = props.library?.root_path ?? ''
    ssd.value = props.library?.storage_class === 'ssd'
    makeDefault.value = props.isDefault ?? false
    intakeMetadata.value = props.library?.intake_metadata_refresh ?? false
    intakeRename.value = props.library?.intake_rename ?? false
  },
  { immediate: true },
)

async function pickFolder() {
  const picked = await adapter.pickFolder?.()
  if (picked)
    rootPath.value = picked
}

function submit() {
  if (!name.value || !rootPath.value)
    return
  emit('save', {
    name: name.value,
    root_path: rootPath.value,
    storage_class: ssd.value ? 'ssd' : 'hdd',
    ...(props.library
      ? {
          is_default: makeDefault.value,
          intake_metadata_refresh: intakeMetadata.value,
          intake_rename: intakeRename.value,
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
        <Button v-if="!library && adapter.pickFolder" class="h-11 shrink-0 rail:h-8" type="button" variant="outline" @click="pickFolder">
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

      <label v-if="library" class="mt-4 flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
        <input v-model="makeDefault" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-default">
        <span>
          <span class="block text-sm font-medium">设为默认媒体库</span>
        </span>
      </label>

      <fieldset v-if="library" class="mt-4">
        <legend class="text-sm font-medium">入库整理</legend>
        <p class="mt-0.5 text-xs text-muted-foreground">
          扫描发现新作品后自动执行所开启的步骤；需要最近一次扫描成功后才能开启。
        </p>
        <label class="mt-2 flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
          <input v-model="intakeMetadata" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-intake-metadata">
          <span class="block text-sm font-medium">刮削</span>
        </label>
        <label class="flex min-h-11 cursor-pointer items-start gap-3 rail:min-h-0">
          <input v-model="intakeRename" type="checkbox" class="mt-0.5 size-4 shrink-0" data-testid="library-intake-rename">
          <span class="block text-sm font-medium">重命名</span>
        </label>
      </fieldset>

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

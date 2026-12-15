<script lang="ts">
/** Each entry makes the selection the shared batch, then opens its task. */
const TASKS = [
  { target: 'metadata-refresh', label: '识别' },
  { target: 'rename', label: '重命名' },
  { target: 'conversion', label: '转换' },
] as const
export type TaskTarget = (typeof TASKS)[number]['target']
</script>

<script setup lang="ts">
import { X } from '@lucide/vue'
import { computed, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { useToast } from '@/composables/use-toast'

/**
 * The overview's scope bar (ADR 0001). It belongs to a selection, so
 * the page mounts it only while something is selected — there is never
 * an empty strip above the bottom bar. It sits in the page's own column, so
 * the bottom bar and this bar never overlap.
 *
 * The action lives here, not in a detail column, because it must be reachable
 * at every container tier — a phone has no room for a second column and the
 * scope is chosen on the very page the folders are listed on.
 */
const props = defineProps<{
  selectedCount: number
  memberLimit?: number
  loading: boolean
  /** Replacing the batch clears the state of every task. */
  replacing: boolean
  /** Selected folders conversion will skip, because they hold no audio. */
  audioLessCount: number
}>()
const emit = defineEmits<{
  clear: []
  enter: [target: TaskTarget]
}>()
const overLimit = computed(() => props.memberLimit !== undefined && props.selectedCount > props.memberLimit)
// Crossing the cap is announced once; the note below keeps the reason beside
// the disabled entries after the toast is gone.
const toast = useToast()
watch(overLimit, (over) => {
  if (over)
    toast.show({ text: `已选择 ${props.selectedCount} 个文件夹，超过单个批次上限 ${props.memberLimit} 个，请减少选择后再进入` })
}, { immediate: true })
</script>

<template>
  <div
    class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 edge-top substrate-panel px-4 py-2.5 rail:flex rail:min-h-14 rail:flex-wrap rail:items-center rail:gap-x-3 rail:gap-y-1 rail:px-5 rail:py-1.5"
  >
    <div class="flex min-w-0 items-center gap-3">
      <div class="h-5 w-1 shrink-0 bg-[var(--ring)]" aria-hidden="true" />
      <div class="min-w-0">
        <p class="font-heading text-sm font-semibold">处理范围</p>
        <p class="tabular-nums text-xs text-muted-foreground">已选择 {{ selectedCount }} 个文件夹</p>
        <p v-if="overLimit" id="member-limit-note" class="text-xs text-destructive">
          超过上限 {{ memberLimit }} 个文件夹，请减少选择后再进入
        </p>
        <p v-if="audioLessCount > 0" class="text-xs text-[var(--warning-ink,var(--text-secondary))]" data-testid="audio-less-note">
          其中 {{ audioLessCount }} 个没有音频，转换会跳过
        </p>
      </div>
    </div>
    <div class="contents rail:ml-auto rail:flex rail:shrink-0 rail:items-center rail:gap-2">
      <Button
        data-testid="clear-selection"
        class="h-10 pointer-coarse:min-h-11 justify-self-end rail:h-7"
        variant="ghost"
        size="sm"
        :disabled="loading"
        @click="emit('clear')"
      >
        <X class="size-3.5" />
        清除
      </Button>
      <div class="col-span-2 grid grid-cols-3 gap-2 rail:contents">
        <Button
          v-for="task in TASKS"
          :key="task.target"
          :data-testid="`enter-${task.target}`"
          class="h-10 w-full pointer-coarse:min-h-11 rail:h-7 rail:w-auto"
          size="sm"
          :variant="task.target === 'conversion' ? 'default' : 'outline'"
          :disabled="loading || overLimit"
          :aria-describedby="overLimit ? 'member-limit-note' : undefined"
          :title="replacing ? '将替换当前工作集批次' : '设为工作集批次'"
          @click="emit('enter', task.target)"
        >
          {{ task.label }}
        </Button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { ContainerTier } from '@/composables/use-container-tier'
import type { Operation } from '@/lib/api/types'
import { SlidersHorizontal } from '@lucide/vue'
import { computed } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

/**
 * Compact operation context: workspace identity and the generate / execute
 * actions, shared by the conversion, rename and 识别 pages. Planning state and
 * counts live in the page's detail column and list toolbar. A planned
 * revision is directly executable — there is no separate confirmation step.
 * The conversion's carriers (全局设置, 执行结果) are its own; a Task page
 * turns them off and adds its buttons through the default slot.
 */
const props = withDefaults(defineProps<{
  title: string
  libraryName: string | null
  operation: Operation | null
  /** Label of the revision being shown; null while editing the current draft. */
  revisionLabel: string | null
  generating: boolean
  canGenerate: boolean
  /** Why execution is unavailable right now (null when it may start). */
  executeBlocked: string | null
  /** A cancel request is waiting for the server to reach its terminal status. */
  canceling: boolean
  busy: boolean
  /** Whether the conversion global settings drawer/panel is open. */
  settingsOpen?: boolean
  /** Why generating is unavailable, shown on the disabled button. */
  generateBlocked?: string | null
  /** Live progress of the running generation; defaults to the operation's polled one. */
  progress?: { done: number, total: number } | null
  /** Show the conversion's 全局设置 and 执行结果 buttons. */
  carriers?: boolean
  /** Layout tier supplied by WorkbenchShell. */
  tier?: ContainerTier
}>(), {
  settingsOpen: false,
  generateBlocked: null,
  progress: null,
  carriers: true,
  tier: 'wide',
})

const emit = defineEmits<{
  'generate': []
  'cancel': []
  'execute': []
  'open-execution': []
  'open-settings': []
  'cancel-execution': []
  'restore-current': []
}>()

const generationProgress = computed(() => {
  const active = props.operation?.active_generation
  return props.progress ?? (active
    ? { done: active.completed_roots, total: active.total_roots }
    : null)
})
</script>

<template>
  <header
    class="flex shrink-0 items-center border-b border-[var(--wire-fine)] bg-card px-3 py-1.5 rail:min-h-10 rail:px-4 rail:py-1"
    data-testid="operation-header"
  >
    <div class="flex w-full flex-wrap items-center gap-2">
      <div v-if="tier !== 'narrow'" class="flex min-w-0 items-center gap-2">
        <div class="min-w-0">
          <h1 class="truncate font-heading text-sm font-semibold">{{ title }}</h1>
          <p v-if="libraryName && libraryName !== title" class="truncate text-xs text-[var(--text-secondary)]">{{ libraryName }}</p>
        </div>
        <Button
          v-if="carriers"
          variant="ghost"
          size="xs"
          :aria-pressed="settingsOpen"
          :class="settingsOpen ? 'bg-accent text-foreground' : 'text-[var(--text-secondary)]'"
          data-testid="open-conversion-settings"
          @click="emit('open-settings')"
        >
          <SlidersHorizontal class="size-3.5" aria-hidden="true" />
          全局设置
        </Button>
      </div>
      <Badge v-if="revisionLabel" tone="neutral">{{ revisionLabel }}</Badge>

      <div
        class="flex flex-wrap items-center gap-1.5"
        :class="tier === 'narrow' ? 'w-full' : 'ml-auto'"
      >
        <template v-if="operation?.active_generation">
          <span v-if="generationProgress" class="font-mono text-xs tabular-nums text-[var(--text-secondary)]" data-testid="generation-progress">
            生成中 {{ generationProgress.done }}/{{ generationProgress.total }}
          </span>
          <Button
            variant="destructive"
            :size="tier === 'narrow' ? 'sm' : 'xs'"
            :class="tier === 'narrow' ? 'min-w-0 flex-1' : ''"
            :disabled="busy"
            data-testid="cancel-generation"
            @click="emit('cancel')"
          >
            取消生成
          </Button>
        </template>
        <Button
          v-else
          :size="tier === 'narrow' ? 'sm' : 'xs'"
          :class="tier === 'narrow' ? 'min-w-0 flex-1' : ''"
          :disabled="!canGenerate || busy"
          :title="generateBlocked ?? undefined"
          data-testid="start-generation"
          @click="emit('generate')"
        >
          生成计划
        </Button>
        <Button
          v-if="operation?.active_execution"
          variant="destructive"
          :size="tier === 'narrow' ? 'sm' : 'xs'"
          :class="tier === 'narrow' ? 'min-w-0 flex-1' : ''"
          :disabled="canceling"
          data-testid="cancel-execution"
          @click="emit('cancel-execution')"
        >
          {{ canceling ? '取消中…' : '取消执行' }}
        </Button>
        <!-- The plan is directly executable; generating it was the gate. -->
        <Button
          v-else-if="operation?.current_revision && !revisionLabel"
          :size="tier === 'narrow' ? 'sm' : 'xs'"
          :class="tier === 'narrow' ? 'min-w-0 flex-1' : ''"
          :disabled="busy || executeBlocked !== null"
          :title="executeBlocked ?? undefined"
          data-testid="start-execution"
          @click="emit('execute')"
        >
          全部执行
        </Button>
        <!-- The status page (plan facts and the session report) is always
             reachable, also below the wide tier where it has no column. -->
        <Button
          v-if="carriers && tier !== 'narrow'"
          variant="ghost"
          size="xs"
          data-testid="open-execution"
          @click="emit('open-execution')"
        >
          执行结果
        </Button>
        <Button
          v-if="revisionLabel"
          variant="ghost"
          :size="tier === 'narrow' ? 'sm' : 'xs'"
          @click="emit('restore-current')"
        >
          回到当前草稿
        </Button>
        <slot />
      </div>
    </div>
  </header>
</template>

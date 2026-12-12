<script setup lang="ts">
import type { Operation } from '@/lib/api/types'
import { SlidersHorizontal } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

/**
 * Compact operation context: workspace identity and the generate / execute
 * actions. Planning state, counts and notices live in OperationCabin. A
 * planned revision is directly executable — there is no separate
 * confirmation step.
 */
defineProps<{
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
}>()

const emit = defineEmits<{
  'generate': []
  'cancel': []
  'execute': []
  'open-execution': []
  'open-settings': []
  'cancel-execution': []
  'restore-current': []
}>()
</script>

<template>
  <header
    class="flex min-h-10 shrink-0 items-center border-b border-[var(--wire-fine)] bg-card px-3 py-1 rail:px-4"
    data-testid="operation-header"
  >
    <div class="flex w-full flex-wrap items-center gap-2">
      <div class="flex min-w-0 items-center gap-2">
        <div class="min-w-0">
          <h1 class="truncate font-heading text-sm font-semibold">{{ title }}</h1>
          <p v-if="libraryName && libraryName !== title" class="truncate text-xs text-[var(--text-secondary)]">{{ libraryName }}</p>
        </div>
        <Button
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

      <div class="ml-auto flex flex-wrap items-center gap-1.5">
        <Button v-if="operation?.active_generation" variant="destructive" size="xs" :disabled="busy" @click="emit('cancel')">
          取消生成
        </Button>
        <Button v-else size="xs" :disabled="!canGenerate || busy" data-testid="start-generation" @click="emit('generate')">
          生成计划
        </Button>
        <Button
          v-if="operation?.active_execution"
          variant="destructive"
          size="xs"
          :disabled="canceling"
          data-testid="cancel-execution"
          @click="emit('cancel-execution')"
        >
          {{ canceling ? '取消中…' : '取消执行' }}
        </Button>
        <!-- The plan is directly executable; generating it was the gate. -->
        <Button
          v-else-if="operation?.current_revision && !revisionLabel"
          size="xs"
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
          variant="ghost"
          size="xs"
          data-testid="open-execution"
          @click="emit('open-execution')"
        >
          执行结果
        </Button>
        <Button v-if="revisionLabel" variant="ghost" size="xs" @click="emit('restore-current')">回到当前草稿</Button>
      </div>
    </div>
  </header>
</template>

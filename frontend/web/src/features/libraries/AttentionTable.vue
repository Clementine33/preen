<script setup lang="ts">
import type { IntakeLedgerItem } from '@/lib/api/types'
import { Button } from '@/components/ui/button'
import { attentionReasonText, INTAKE_STEP_TEXT } from '@/lib/intake-text'

defineProps<{
  items: IntakeLedgerItem[]
  attention: number
  page: number
  lastPage: number
  canOpen: boolean
  canLoad: boolean
  running: boolean
  currentPending: boolean
  ignorePending: boolean
  queryError: boolean
}>()

const emit = defineEmits<{
  openWorkset: []
  askLoad: []
  ignoreAllAttention: []
  ignoreOne: [copyId: string]
  setPage: [page: number]
}>()
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden" data-testid="intake-attention-panel">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--wire-fine)] bg-muted/25 px-4 py-2 text-xs">
      <span class="text-[var(--text-secondary)]">
        <template v-if="attention > 0">
          入库整理停在以下条目（共 {{ attention }} 项），载入工作集后可在对应页面修复
        </template>
        <template v-else>
          入库整理异常台账
        </template>
      </span>
      <div class="flex items-center gap-2">
        <Button
          size="xs"
          variant="outline"
          data-testid="intake-ignore-attention"
          :disabled="attention === 0 || ignorePending"
          @click="emit('ignoreAllAttention')"
        >
          忽略全部需注意
        </Button>
        <Button
          v-if="canOpen"
          size="xs"
          data-testid="intake-open-workset"
          @click="emit('openWorkset')"
        >
          打开工作集
        </Button>
        <Button
          v-else-if="canLoad"
          size="xs"
          data-testid="intake-load-workset"
          :disabled="running || currentPending"
          @click="emit('askLoad')"
        >
          载入到工作集
        </Button>
      </div>
    </div>

    <p v-if="queryError" class="border-b border-destructive/30 bg-destructive/10 px-4 py-2 text-xs text-destructive" role="alert">
      读取入库整理状态失败
    </p>

    <div
      class="hidden h-8 shrink-0 grid-cols-[104px_minmax(0,1fr)_240px_68px] items-center border-b border-[var(--wire-strong)] bg-muted/35 px-4 text-xs font-semibold text-[var(--text-secondary)] rail:grid"
    >
      <span class="font-mono text-2xs tracking-[var(--track-caps)]">CODE</span>
      <span>目录</span>
      <span>停下步骤与原因</span>
      <span class="text-right">操作</span>
    </div>

    <div
      v-if="attention === 0"
      class="grid flex-1 place-items-center p-8 text-xs text-[var(--text-muted)]"
      data-testid="intake-no-attention"
    >
      没有需要注意的副本。
    </div>

    <ul
      v-else
      class="min-h-0 flex-1 divide-y divide-[var(--wire-fine)] overflow-y-auto"
      data-testid="intake-attention-list"
    >
      <li
        v-for="item in items"
        :key="item.copy_id"
        class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 px-4 py-2.5 text-xs hover:bg-muted/35 rail:grid-cols-[104px_minmax(0,1fr)_240px_68px]"
        data-testid="intake-attention-row"
      >
        <span class="hidden truncate font-mono text-xs text-[var(--text-muted)] rail:block">
          {{ item.work_code }}
        </span>

        <div class="min-w-0">
          <p class="truncate font-medium" :title="item.rel_path">{{ item.rel_path }}</p>
          <p class="mt-0.5 flex flex-wrap items-center gap-1.5 text-[var(--warning-ink)] rail:hidden">
            <span class="font-mono text-[var(--text-muted)]">{{ item.work_code }}</span>
            <span>·</span>
            <span>{{ item.step ? (INTAKE_STEP_TEXT[item.step] ?? item.step) : '—' }}</span>
            <span>·</span>
            <span>{{ attentionReasonText(item.reason_code) }}</span>
          </p>
        </div>

        <div class="hidden min-w-0 rail:block">
          <span class="block truncate text-[var(--warning-ink)]" :title="item.reason_code ?? undefined">
            {{ item.step ? (INTAKE_STEP_TEXT[item.step] ?? item.step) : '—' }} · {{ attentionReasonText(item.reason_code) }}
          </span>
          <span v-if="item.reason_code" class="block truncate font-mono text-2xs text-[var(--text-muted)]">
            {{ item.reason_code }}
          </span>
        </div>

        <div class="text-right">
          <Button
            size="xs"
            variant="ghost"
            data-testid="intake-ignore-one"
            :disabled="ignorePending"
            @click="emit('ignoreOne', item.copy_id)"
          >
            忽略
          </Button>
        </div>
      </li>
    </ul>

    <div
      v-if="lastPage > 1"
      class="flex shrink-0 items-center justify-end gap-2 border-t border-[var(--wire-fine)] bg-muted/20 px-4 py-2 text-xs"
    >
      <Button size="xs" variant="ghost" data-testid="intake-prev" :disabled="page <= 1" @click="emit('setPage', page - 1)">
        上一页
      </Button>
      <span class="font-mono text-[var(--text-muted)]" data-testid="intake-page">{{ page }} / {{ lastPage }}</span>
      <Button size="xs" variant="ghost" data-testid="intake-next" :disabled="page >= lastPage" @click="emit('setPage', page + 1)">
        下一页
      </Button>
    </div>
  </div>
</template>

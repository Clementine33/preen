<script setup lang="ts">
import type { Library } from '@/lib/api/types'
import { ArrowUpRight } from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { useApiClient } from '@/lib/api/client'
import { intakeQueryOptions } from '@/queries/libraries'
import { useScanStore } from '@/stores/scan'

/**
 * Entry plate for one media library on `/worksets`.
 *
 * Displays scan status, inline intake automation toggles (guarded by the
 * library's last-scan status), live intake ledger counts, and direct scan/edit
 * triggers in a flat architectural card.
 */
const props = defineProps<{
  library: Library
  isDefault: boolean
  updating?: boolean
}>()

const emit = defineEmits<{
  edit: [libraryId: string]
  toggleIntake: [library: Library, step: 'metadata' | 'rename']
  scan: [libraryId: string]
}>()

const api = useApiClient()
const scan = useScanStore()

const intakeQuery = useQuery(() => intakeQueryOptions(api, props.library.id, 1))
const attention = computed(() => intakeQuery.data.value?.attention ?? 0)
const pending = computed(() => intakeQuery.data.value?.pending ?? 0)
const intakeRunning = computed(() => intakeQuery.data.value?.run?.result === 'running')

const scanningThis = computed(() => scan.status === 'scanning' && scan.libraryId === props.library.id)
const canEnableIntake = computed(() => props.library.last_scan_status === 'completed')

const scanStatusText = computed(() => {
  if (scanningThis.value)
    return '扫描中…'
  const status = props.library.last_scan_status
  if (status === 'completed') {
    if (props.library.last_scan_at) {
      const date = new Date(props.library.last_scan_at)
      if (!Number.isNaN(date.getTime())) {
        const hhmm = date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })
        return `✓ ${hhmm}`
      }
    }
    return '✓ 已扫描'
  }
  if (status === 'cancelled')
    return '已取消'
  if (status)
    return '扫描失败'
  return '未扫描'
})

function switchTitle(currentlyOn: boolean, label: string): string {
  if (currentlyOn)
    return `关闭自动${label}`
  return canEnableIntake.value
    ? `开启自动${label}`
    : '最近一次扫描成功后才能开启入库整理'
}
</script>

<template>
  <article
    class="flex flex-col justify-between border border-[var(--wire-mid)] bg-background p-5 transition-colors hover:border-[var(--wire-strong)]"
    :data-testid="`library-card-${library.id}`"
  >
    <div>
      <div class="flex items-start justify-between gap-3">
        <RouterLink
          :to="{ name: 'workbench-overview', params: { libraryId: library.id } }"
          class="group min-w-0 flex-1 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          :data-testid="`library-${library.id}`"
        >
          <div class="flex items-center gap-1.5">
            <h2 class="truncate font-heading text-base font-semibold group-hover:underline">
              {{ library.name }}
            </h2>
            <ArrowUpRight class="size-4 shrink-0 text-[var(--text-muted)] group-hover:text-foreground" aria-hidden="true" />
          </div>
          <p class="mt-1 truncate font-mono text-xs text-[var(--text-muted)]" :title="library.root_path">
            {{ library.root_path }}
          </p>
        </RouterLink>

        <div class="flex shrink-0 items-center gap-1.5">
          <span
            v-if="library.storage_class === 'ssd'"
            class="border border-[var(--wire-mid)] px-1.5 py-0.5 font-mono text-2xs tracking-[var(--track-label)] text-[var(--text-secondary)]"
          >
            SSD
          </span>
          <span
            v-if="isDefault"
            class="border border-[var(--wire-mid)] px-1.5 py-0.5 text-xs text-[var(--text-secondary)]"
            :data-testid="`default-${library.id}`"
          >
            默认
          </span>
        </div>
      </div>

      <div class="mt-4 flex flex-wrap items-center gap-2 text-xs">
        <button
          type="button"
          class="border px-2 py-0.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50"
          :class="library.intake_metadata_refresh
            ? 'border-[var(--invert-bg)] bg-[var(--invert-bg)] text-[var(--invert-fg)]'
            : 'border-[var(--wire-control)] text-[var(--text-secondary)] hover:border-[var(--wire-strong)]'"
          :aria-pressed="library.intake_metadata_refresh"
          :disabled="updating || (!library.intake_metadata_refresh && !canEnableIntake)"
          :title="switchTitle(library.intake_metadata_refresh, '刮削')"
          :data-testid="`card-intake-metadata-${library.id}`"
          @click="emit('toggleIntake', library, 'metadata')"
        >
          刮削 {{ library.intake_metadata_refresh ? '开' : '关' }}
        </button>

        <button
          type="button"
          class="border px-2 py-0.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50"
          :class="library.intake_rename
            ? 'border-[var(--invert-bg)] bg-[var(--invert-bg)] text-[var(--invert-fg)]'
            : 'border-[var(--wire-control)] text-[var(--text-secondary)] hover:border-[var(--wire-strong)]'"
          :aria-pressed="library.intake_rename"
          :disabled="updating || (!library.intake_rename && !canEnableIntake)"
          :title="switchTitle(library.intake_rename, '重命名')"
          :data-testid="`card-intake-rename-${library.id}`"
          @click="emit('toggleIntake', library, 'rename')"
        >
          重命名 {{ library.intake_rename ? '开' : '关' }}
        </button>

        <span v-if="intakeRunning" class="ml-auto text-[var(--text-secondary)]" :data-testid="`card-intake-running-${library.id}`">
          入库整理中…
        </span>
        <span
          v-else-if="attention > 0 || pending > 0"
          class="ml-auto flex items-center gap-2"
          :data-testid="`card-intake-counts-${library.id}`"
        >
          <span v-if="attention > 0" class="font-medium text-[var(--warning-ink)]">
            需注意 {{ attention }}
          </span>
          <span v-if="pending > 0" class="text-[var(--text-secondary)]">
            待处理 {{ pending }}
          </span>
        </span>
      </div>
    </div>

    <div class="mt-4 flex items-center justify-between border-t border-[var(--wire-fine)] pt-3 text-xs text-[var(--text-secondary)]">
      <span
        class="font-mono"
        :class="library.last_scan_status && library.last_scan_status !== 'completed' && !scanningThis ? 'text-destructive' : ''"
        :data-testid="`scan-status-${library.id}`"
      >
        {{ scanStatusText }}
      </span>
      <div class="flex items-center gap-3">
        <button
          type="button"
          class="hover:text-foreground hover:underline disabled:cursor-not-allowed disabled:opacity-50"
          :disabled="scanningThis"
          :data-testid="`scan-${library.id}`"
          @click="emit('scan', library.id)"
        >
          {{ scanningThis ? '扫描中…' : '扫描' }}
        </button>
        <button
          type="button"
          class="text-[var(--text-muted)] hover:text-foreground hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          :aria-label="`编辑 ${library.name}`"
          :data-testid="`edit-${library.id}`"
          @click="emit('edit', library.id)"
        >
          编辑
        </button>
      </div>
    </div>
  </article>
</template>

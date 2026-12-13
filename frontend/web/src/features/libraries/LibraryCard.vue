<script setup lang="ts">
import type { Library } from '@/lib/api/types'
import { useQuery } from '@tanstack/vue-query'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { canEnableIntake, intakeLockedTitle } from '@/composables/use-intake-toggle'
import { useApiClient } from '@/lib/api/client'
import { scanStateText } from '@/lib/scan-text'
import { intakeQueryOptions } from '@/queries/libraries'
import { useScanStore } from '@/stores/scan'

/**
 * Entry plate for one media library on `/worksets`.
 *
 * Displays scan status only when it is not a healthy completed scan, inline intake automation toggles (guarded by the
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

// A healthy scan is the normal state, so the card says nothing about it.
const scanStatusText = computed(() => scanStateText(props.library, scanningThis.value))

function switchTitle(currentlyOn: boolean, label: string): string {
  return intakeLockedTitle(props.library, currentlyOn, label)
    ?? `${currentlyOn ? '关闭' : '开启'}自动${label}`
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
            v-if="library.catch_up_pending"
            class="px-1.5 py-0.5 text-xs text-[var(--text-secondary)]"
            :data-testid="`catch-up-${library.id}`"
          >
            待补扫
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

      <div class="mt-4 flex flex-wrap items-center gap-2 text-xs" role="group" aria-label="入库自动处理">
        <span class="text-[var(--text-muted)]">入库自动</span>
        <button
          type="button"
          class="min-h-11 border px-2.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50 rail:min-h-7"
          :class="library.intake_metadata_refresh
            ? 'border-[var(--invert-bg)] bg-[var(--invert-bg)] font-medium text-[var(--invert-fg)]'
            : 'border-[var(--wire-control)] text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] hover:text-foreground'"
          :aria-pressed="library.intake_metadata_refresh"
          :disabled="updating || (!library.intake_metadata_refresh && !canEnableIntake(library))"
          :title="switchTitle(library.intake_metadata_refresh, '识别')"
          :data-testid="`card-intake-metadata-${library.id}`"
          @click="emit('toggleIntake', library, 'metadata')"
        >
          识别 {{ library.intake_metadata_refresh ? '开' : '关' }}
        </button>

        <button
          type="button"
          class="min-h-11 border px-2.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50 rail:min-h-7"
          :class="library.intake_rename
            ? 'border-[var(--invert-bg)] bg-[var(--invert-bg)] font-medium text-[var(--invert-fg)]'
            : 'border-[var(--wire-control)] text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] hover:text-foreground'"
          :aria-pressed="library.intake_rename"
          :disabled="updating || (!library.intake_rename && !canEnableIntake(library))"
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
        v-if="scanStatusText"
        class="font-mono"
        :class="library.last_scan_status && library.last_scan_status !== 'completed' && !scanningThis ? 'text-destructive' : ''"
        :data-testid="`scan-status-${library.id}`"
      >
        {{ scanStatusText }}
      </span>
      <div class="ml-auto flex items-center gap-3">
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

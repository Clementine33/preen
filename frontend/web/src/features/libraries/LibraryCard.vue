<script setup lang="ts">
import type { AutomationStep } from '@/composables/use-intake-toggle'
import type { Library } from '@/lib/api/types'
import { useQuery } from '@tanstack/vue-query'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { Button } from '@/components/ui/button'
import { intakeLockedTitle } from '@/composables/use-intake-toggle'
import LibraryScanStatus from '@/features/libraries/LibraryScanStatus.vue'
import { useApiClient } from '@/lib/api/client'
import { scanStateText } from '@/lib/scan-text'
import { intakeQueryOptions } from '@/queries/libraries'
import { useScanStore } from '@/stores/scan'

/**
 * Entry plate for one media library on `/worksets`.
 *
 * Three bands: what the library is (name, tags, path), what runs by itself
 * (automatic scans, then the intake steps, which need a successful last scan),
 * and a foot holding everything that wants attention beside the scan/edit
 * actions. A healthy library leaves the foot's status side empty.
 */
const props = defineProps<{
  library: Library
  isDefault: boolean
  updating?: boolean
}>()

const emit = defineEmits<{
  edit: [libraryId: string]
  toggleAutomation: [library: Library, step: AutomationStep]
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

const switches = computed(() => {
  const { library } = props
  return [
    {
      step: 'scan',
      label: '扫描',
      on: library.auto_scan,
      lockedTitle: undefined,
    },
    {
      step: 'metadata',
      label: '识别',
      on: library.intake_metadata_refresh,
      lockedTitle: intakeLockedTitle(library, library.intake_metadata_refresh, '识别'),
    },
    {
      step: 'rename',
      label: '重命名',
      on: library.intake_rename,
      lockedTitle: intakeLockedTitle(library, library.intake_rename, '重命名'),
    },
  ] as const
})
</script>

<template>
  <article
    class="flex flex-col border border-[var(--wire-mid)] bg-background transition-colors hover:border-[var(--wire-strong)]"
    :data-testid="`library-card-${library.id}`"
  >
    <RouterLink
      :to="{ name: 'workbench-overview', params: { libraryId: library.id } }"
      class="group block min-w-0 px-5 pt-5 pb-4 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      :data-testid="`library-${library.id}`"
    >
      <div class="flex items-center gap-2">
        <h2 class="truncate font-heading text-base font-semibold group-hover:underline">
          {{ library.name }}
        </h2>
        <span
          v-if="isDefault"
          class="inline-flex h-5 shrink-0 items-center border border-[var(--wire-mid)] px-1.5 text-xs text-[var(--text-secondary)]"
          :data-testid="`default-${library.id}`"
        >
          默认
        </span>
        <span
          v-if="library.storage_class === 'ssd'"
          class="inline-flex h-5 shrink-0 items-center border border-[var(--wire-mid)] px-1.5 font-mono text-2xs tracking-[var(--track-label)] text-[var(--text-secondary)]"
        >
          SSD
        </span>
        <span
          v-if="library.remote"
          class="inline-flex h-5 shrink-0 items-center border border-[var(--wire-mid)] px-1.5 text-xs text-[var(--text-secondary)]"
          :data-testid="`remote-${library.id}`"
        >
          远程盘
        </span>
      </div>
      <p class="mt-1 truncate font-mono text-xs text-[var(--text-muted)]" :title="library.root_path">
        {{ library.root_path }}
      </p>
    </RouterLink>

    <div class="flex items-center gap-3 px-5 pb-4 text-xs" role="group" aria-label="自动处理">
      <span class="shrink-0 text-[var(--text-muted)]">自动</span>
      <div class="grid min-w-0 flex-1 grid-cols-3 gap-2">
        <button
          v-for="item in switches"
          :key="item.step"
          type="button"
          class="min-h-11 border px-2 whitespace-nowrap transition-colors disabled:cursor-not-allowed disabled:opacity-50 rail:min-h-7"
          :class="item.on
            ? 'border-[var(--invert-bg)] bg-[var(--invert-bg)] font-medium text-[var(--invert-fg)]'
            : 'border-[var(--wire-control)] text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] hover:text-foreground'"
          :aria-pressed="item.on"
          :disabled="updating || !!item.lockedTitle"
          :title="item.lockedTitle ?? `${item.on ? '关闭' : '开启'}自动${item.label}`"
          :data-testid="`card-auto-${item.step}-${library.id}`"
          @click="emit('toggleAutomation', library, item.step)"
        >
          {{ item.label }} {{ item.on ? '开' : '关' }}
        </button>
      </div>
    </div>

    <div class="mt-auto flex items-center justify-between gap-3 border-t border-[var(--wire-fine)] py-2 pr-3 pl-5 text-xs text-[var(--text-secondary)]">
      <div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5">
        <span
          v-if="scanStatusText"
          :class="library.last_scan_status && library.last_scan_status !== 'completed' && !scanningThis ? 'text-destructive' : ''"
          :data-testid="`scan-status-${library.id}`"
        >
          {{ scanStatusText }}
        </span>
        <LibraryScanStatus :library="library" class="flex flex-wrap gap-x-3" />
        <span v-if="intakeRunning" :data-testid="`card-intake-running-${library.id}`">
          入库整理中…
        </span>
        <span
          v-else-if="attention > 0 || pending > 0"
          class="flex gap-3"
          :data-testid="`card-intake-counts-${library.id}`"
        >
          <span v-if="attention > 0" class="font-medium text-[var(--warning-ink)]">
            需注意 {{ attention }}
          </span>
          <span v-if="pending > 0">
            待处理 {{ pending }}
          </span>
        </span>
      </div>
      <div class="flex shrink-0 items-center gap-1">
        <Button
          class="h-11 rail:h-7"
          variant="ghost"
          size="sm"
          :disabled="scanningThis"
          :data-testid="`scan-${library.id}`"
          @click="emit('scan', library.id)"
        >
          {{ scanningThis ? '扫描中…' : '立即扫描' }}
        </Button>
        <Button
          class="h-11 rail:h-7"
          variant="ghost"
          size="sm"
          :aria-label="`编辑 ${library.name}`"
          :data-testid="`edit-${library.id}`"
          @click="emit('edit', library.id)"
        >
          编辑
        </Button>
      </div>
    </div>
  </article>
</template>

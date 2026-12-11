<script setup lang="ts">
import type { IntakeRun, Library, ScanMode } from '@/lib/api/types'
import type { ScanStatus, ScanTerminal } from '@/stores/scan'
import { Square } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import ScanProgressBar from '@/features/libraries/ScanProgressBar.vue'
import { INTAKE_RESULT_TEXT, intakeProgressText, intakeReasonText } from '@/lib/intake-text'

const props = defineProps<{
  library: Library
  isDefault: boolean
  dirCount: number
  mediaFactsLine: string
  scanningThisLibrary: boolean
  scanActiveForThisLibrary: boolean
  scanStatus: ScanStatus
  scanTerminal?: ScanTerminal | null
  filesScanned: number
  dirsScanned: number
  scanErrorCode?: string | null
  scanErrorMessage?: string | null
  pending: number
  attention: number
  lastRun: IntakeRun | null
  running: boolean
  finishedAt: string
  canOpen: boolean
  canLoad: boolean
  canEnableIntake: boolean
  currentPending: boolean
  ignorePending: boolean
  switchUpdating: boolean
  intakeError: boolean
  savingProps: boolean
  /** True when mounted inside the mid/narrow Sheet drawer (scan buttons stay on main toolbar). */
  inDrawer?: boolean
}>()

const emit = defineEmits<{
  scan: [mode?: ScanMode]
  cancelScan: []
  toggleIntake: [step: 'metadata' | 'rename']
  selectAttentionLens: []
  openWorkset: []
  askLoad: []
  ignorePending: []
  saveName: [name: string]
  toggleSsd: []
  toggleDefault: []
  deleteLibrary: []
}>()

const editName = ref('')
watch(
  () => props.library.name,
  (value) => {
    editName.value = value
  },
  { immediate: true },
)

const scanStatusCode = computed(() => {
  if (props.scanningThisLibrary)
    return 'SCANNING'
  if (props.library.last_scan_status === 'completed')
    return 'READY'
  if (props.library.last_scan_status)
    return 'ERR'
  return 'UNSCANNED'
})

const lastScanDisplay = computed(() => {
  if (props.scanningThisLibrary)
    return '扫描中…'
  if (props.library.last_scan_status === 'completed') {
    if (props.library.last_scan_at) {
      const date = new Date(props.library.last_scan_at)
      if (!Number.isNaN(date.getTime()))
        return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })
    }
    return '已完成'
  }
  if (props.library.last_scan_status === 'cancelled')
    return '已取消'
  if (props.library.last_scan_status)
    return '扫描失败'
  return '未扫描'
})

const nameChanged = computed(() => {
  const trimmed = editName.value.trim()
  return trimmed.length > 0 && trimmed !== props.library.name
})
</script>

<template>
  <div class="space-y-5 p-4 text-xs" data-testid="library-control-cabin">
    <!-- Band 1: Library Telemetry & Scan -->
    <section v-if="!inDrawer" class="space-y-2.5">
      <div class="strip">
        <span class="strip-name lbl">LIBRARY</span>
        <span class="lbl">{{ scanStatusCode }}</span>
      </div>

      <div class="grid grid-cols-2 border border-[var(--wire-fine)] bg-background">
        <div class="border-r border-b border-[var(--wire-fine)] p-2">
          <span class="lbl block">LAST SCAN</span>
          <span class="mt-0.5 block font-mono text-xs tabular-nums">{{ lastScanDisplay }}</span>
        </div>
        <div class="border-b border-[var(--wire-fine)] p-2">
          <span class="lbl block">DIRS</span>
          <span class="mt-0.5 block font-mono text-xs tabular-nums">{{ dirCount }}</span>
        </div>
        <div class="col-span-2 p-2">
          <span class="lbl block">MEDIA FACTS</span>
          <span
            v-if="mediaFactsLine"
            class="mt-0.5 block text-xs text-[var(--text-secondary)]"
            data-testid="media-facts-status"
          >
            {{ mediaFactsLine }}
          </span>
          <span v-else class="mt-0.5 block text-xs text-[var(--text-muted)]">
            全部音频属性已测量
          </span>
        </div>
      </div>

      <ScanProgressBar
        v-if="scanActiveForThisLibrary"
        :status="scanStatus"
        :terminal="scanTerminal"
        :files-scanned="filesScanned"
        :dirs-scanned="dirsScanned"
        :error-code="scanErrorCode"
        :error-message="scanErrorMessage"
      />

      <div class="flex items-center gap-1.5">
        <Button
          size="xs"
          class="flex-1"
          data-testid="scan-button"
          :disabled="scanningThisLibrary"
          @click="emit('scan')"
        >
          {{ scanningThisLibrary ? '扫描中…' : '扫描' }}
        </Button>
        <Button
          v-if="scanningThisLibrary"
          size="xs"
          variant="outline"
          data-testid="cancel-scan"
          @click="emit('cancelScan')"
        >
          <Square class="size-3" />
          取消
        </Button>
        <Button
          v-else
          size="xs"
          variant="outline"
          class="flex-1"
          data-testid="full-rescan-button"
          :disabled="scanningThisLibrary"
          @click="emit('scan', 'full')"
        >
          完整重扫
        </Button>
      </div>
    </section>

    <!-- Band 2: Intake Automation Pipeline -->
    <section class="space-y-2.5">
      <div class="strip">
        <span class="strip-name lbl">INTAKE PIPELINE</span>
        <span class="lbl">{{ canEnableIntake ? 'ARMED' : 'LOCKED' }}</span>
      </div>

      <div class="divide-y divide-[var(--wire-fine)] border border-[var(--wire-fine)] bg-background">
        <div class="flex items-center justify-between px-3 py-2">
          <div class="flex items-center gap-2">
            <span class="font-mono text-2xs text-[var(--text-muted)]">01</span>
            <span class="text-[var(--text-secondary)]">扫描触发</span>
          </div>
          <span class="font-mono text-2xs text-[var(--text-muted)]">ON SCAN</span>
        </div>

        <div class="flex items-center justify-between px-3 py-2">
          <div class="flex items-center gap-2">
            <span class="font-mono text-2xs text-[var(--text-muted)]">02</span>
            <span class="font-medium">刮削元数据</span>
          </div>
          <label
            class="switch"
            :title="library.intake_metadata_refresh || canEnableIntake ? '切换自动刮削' : '最近一次扫描成功后才能开启'"
          >
            <input
              type="checkbox"
              data-testid="cabin-intake-metadata"
              :checked="library.intake_metadata_refresh"
              :disabled="switchUpdating || (!library.intake_metadata_refresh && !canEnableIntake)"
              @change="emit('toggleIntake', 'metadata')"
            >
            <span class="track" />
          </label>
        </div>

        <div class="flex items-center justify-between px-3 py-2">
          <div class="flex items-center gap-2">
            <span class="font-mono text-2xs text-[var(--text-muted)]">03</span>
            <span class="font-medium">目录重命名</span>
          </div>
          <label
            class="switch"
            :title="library.intake_rename || canEnableIntake ? '切换自动重命名' : '最近一次扫描成功后才能开启'"
          >
            <input
              type="checkbox"
              data-testid="cabin-intake-rename"
              :checked="library.intake_rename"
              :disabled="switchUpdating || (!library.intake_rename && !canEnableIntake)"
              @change="emit('toggleIntake', 'rename')"
            >
            <span class="track" />
          </label>
        </div>

        <div class="flex items-center justify-between border-t border-dashed border-[var(--wire-mid)] px-3 py-2 text-[var(--text-muted)]">
          <div class="flex items-center gap-2">
            <span class="font-mono text-2xs">04</span>
            <span>音频转换</span>
          </div>
          <span class="text-xs">后续接入</span>
        </div>
      </div>

      <p
        v-if="!canEnableIntake"
        class="border border-[var(--warning-border)] bg-[var(--warning-weak)] px-2.5 py-1.5 text-[var(--warning-ink)]"
        data-testid="intake-locked-note"
      >
        最近一次扫描未成功（或从未扫描），暂不能开启入库整理；请先成功扫描一次。
      </p>
      <p v-else class="text-[var(--text-muted)]">
        仅处理开启后新扫描到的新作品；首次扫描不自动执行。
      </p>

      <!-- 3-Column KPI Readout -->
      <div class="grid grid-cols-3 border border-[var(--wire-fine)] bg-background text-center">
        <div class="border-r border-[var(--wire-fine)] py-2">
          <span class="lbl block">PASS</span>
          <span class="font-mono text-base font-semibold tabular-nums">
            {{ lastRun?.passed ?? 0 }}
          </span>
        </div>
        <button
          type="button"
          class="border-r border-[var(--wire-fine)] py-2 transition-colors hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          title="查看需注意条目"
          @click="emit('selectAttentionLens')"
        >
          <span class="lbl block">ATTN</span>
          <span
            class="font-mono text-base font-semibold tabular-nums"
            :class="attention > 0 ? 'text-[var(--warning-ink)]' : ''"
          >
            {{ attention }}
          </span>
        </button>
        <div class="py-2">
          <span class="lbl block">PEND</span>
          <span class="font-mono text-base font-semibold tabular-nums">{{ pending }}</span>
        </div>
      </div>

      <span class="sr-only" data-testid="intake-counts">待处理 {{ pending }} · 需注意 {{ attention }}</span>

      <p v-if="running && lastRun" class="text-[var(--text-secondary)]" data-testid="intake-running">
        入库整理进行中 · {{ intakeProgressText(lastRun) }}
      </p>
      <p v-else-if="lastRun" class="text-[var(--text-muted)]" data-testid="intake-last-run">
        最近一次 {{ finishedAt }} · {{ INTAKE_RESULT_TEXT[lastRun.result] }}
        <template v-if="lastRun.reason_code"> · {{ intakeReasonText(lastRun.reason_code) }}</template>
        <template v-else-if="lastRun.result === 'succeeded'">
          · 通过 {{ lastRun.passed }} · 需注意 {{ lastRun.attention }} · 待重试 {{ lastRun.deferred }}
        </template>
      </p>
      <p v-if="intakeError" class="text-destructive" role="alert">
        读取入库整理状态失败
      </p>

      <div class="flex flex-wrap items-center gap-1.5">
        <Button
          v-if="canOpen"
          size="xs"
          class="flex-1"
          data-testid="cabin-open-workset"
          @click="emit('openWorkset')"
        >
          打开工作集
        </Button>
        <Button
          v-else-if="canLoad"
          size="xs"
          class="flex-1"
          data-testid="cabin-load-workset"
          :disabled="running || currentPending"
          @click="emit('askLoad')"
        >
          载入需注意 ({{ attention }})
        </Button>
        <Button
          size="xs"
          variant="outline"
          data-testid="intake-ignore-pending"
          :disabled="pending === 0 || ignorePending"
          @click="emit('ignorePending')"
        >
          忽略全部待处理 ({{ pending }})
        </Button>
      </div>
    </section>

    <!-- Band 3: Inline Library Properties -->
    <section class="space-y-2">
      <div class="strip">
        <span class="strip-name lbl">PROPERTIES</span>
        <span class="lbl">{{ library.storage_class.toUpperCase() }}</span>
      </div>

      <div class="space-y-2.5 border border-[var(--wire-fine)] bg-background p-2.5">
        <form class="flex items-center gap-1.5" @submit.prevent="nameChanged && emit('saveName', editName.trim())">
          <input
            v-model="editName"
            aria-label="媒体库名称"
            data-testid="cabin-library-name"
            class="field-input flex-1"
          >
          <Button
            size="xs"
            type="submit"
            variant="outline"
            data-testid="cabin-save-name"
            :disabled="!nameChanged || savingProps"
          >
            保存
          </Button>
        </form>

        <div class="flex items-center justify-between">
          <span>媒体位于 SSD</span>
          <label class="switch">
            <input
              type="checkbox"
              data-testid="cabin-library-ssd"
              :checked="library.storage_class === 'ssd'"
              :disabled="savingProps"
              @change="emit('toggleSsd')"
            >
            <span class="track" />
          </label>
        </div>

        <div class="flex items-center justify-between">
          <span>设为默认媒体库</span>
          <label class="switch">
            <input
              type="checkbox"
              data-testid="cabin-library-default"
              :checked="isDefault"
              :disabled="savingProps"
              @change="emit('toggleDefault')"
            >
            <span class="track" />
          </label>
        </div>

        <div class="border-t border-[var(--wire-fine)] pt-2">
          <button
            type="button"
            class="text-xs text-destructive hover:underline disabled:opacity-50"
            data-testid="cabin-delete-library"
            :disabled="savingProps"
            @click="emit('deleteLibrary')"
          >
            删除媒体库
          </button>
        </div>
      </div>
    </section>
  </div>
</template>

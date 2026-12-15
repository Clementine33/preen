<script setup lang="ts">
import type { AutomationStep } from '@/composables/use-intake-toggle'
import type { IntakeRun, Library, ScanMode } from '@/lib/api/types'
import type { ScanStatus, ScanTerminal } from '@/stores/scan'
import { ChevronRight, Square } from '@lucide/vue'
import { computed } from 'vue'
import { canEnableIntake, intakeLockedTitle } from '@/composables/use-intake-toggle'
import LibraryScanStatus from '@/features/libraries/LibraryScanStatus.vue'
import ScanProgressBar from '@/features/libraries/ScanProgressBar.vue'
import SwitchRow from '@/features/settings/SwitchRow.vue'
import { intakeProgressText } from '@/lib/intake-text'
import { scanStateText } from '@/lib/scan-text'

const props = defineProps<{
  library: Library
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
  canLoad: boolean
  currentPending: boolean
  ignorePending: boolean
  switchUpdating: boolean
  intakeError: boolean
  savingProps: boolean
  /** True when mounted inside the mid/narrow Sheet drawer (the scan button stays on the main toolbar). */
  inDrawer?: boolean
}>()

const emit = defineEmits<{
  scan: [mode?: ScanMode]
  cancelScan: []
  toggleAutomation: [step: AutomationStep]
  selectAttentionLens: []
  askLoad: []
  ignorePending: []
  editLibrary: []
}>()

/** Only surface scan strip badge when active or abnormal; normal state lives in the cells below. */
const scanStatusCode = computed(() =>
  props.scanningThisLibrary || props.library.last_scan_status
    ? scanStateText(props.library, props.scanningThisLibrary)
    : '')

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

const lastScanDisplay = computed(() => {
  const text = scanStateText(props.library, props.scanningThisLibrary)
  if (text)
    return text
  const date = new Date(props.library.last_scan_at ?? '')
  return Number.isNaN(date.getTime())
    ? '已完成'
    : `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`
})

/** The pipeline's real state, not just whether it could be switched on. */
const pipelineStatus = computed(() => {
  if (props.running)
    return '运行中'
  if (props.library.intake_metadata_refresh || props.library.intake_rename)
    return '已开启'
  if (!canEnableIntake(props.library))
    return '需先扫描'
  return props.library.auto_scan
    ? '已开启'
    : '未开启'
})

function switchTitle(on: boolean, label: string): string | undefined {
  return intakeLockedTitle(props.library, on, label)
}
</script>

<template>
  <div
    class="space-y-4 text-xs"
    :class="inDrawer ? '' : 'p-4'"
    data-testid="library-control-cabin"
  >
    <!-- Band 1: Library telemetry + embedded scan footer -->
    <section>
      <div class="plate">
        <div class="strip">
          <span class="strip-name lbl">LIBRARY</span>
          <span v-if="scanStatusCode" class="lbl lbl-xs">{{ scanStatusCode }}</span>
          <LibraryScanStatus :library="library" class="lbl lbl-xs" />
        </div>

        <div class="grid grid-cols-[2fr_1fr] gap-px bg-[var(--wire-fine)]">
          <div class="bg-background px-3 py-2.5">
            <span class="lbl lbl-xs block">上次扫描</span>
            <span class="plate-value font-medium">{{ lastScanDisplay }}</span>
          </div>
          <div class="bg-background px-3 py-2.5">
            <span class="lbl lbl-xs block">目录</span>
            <span class="plate-value font-medium">{{ dirCount }}</span>
          </div>
        </div>

        <div class="bg-background px-3 py-2">
          <span class="lbl lbl-xs block">媒体事实</span>
          <span
            v-if="mediaFactsLine"
            class="mt-0.5 block text-xs text-[var(--text-secondary)]"
            :data-testid="inDrawer ? undefined : 'media-facts-status'"
          >
            {{ mediaFactsLine }}
          </span>
          <span v-else class="mt-0.5 block text-xs text-[var(--text-muted)]">
            全部音频属性已测量
          </span>
        </div>

        <div v-if="scanActiveForThisLibrary && !inDrawer" class="bg-background">
          <ScanProgressBar
            :status="scanStatus"
            :terminal="scanTerminal"
            :files-scanned="filesScanned"
            :dirs-scanned="dirsScanned"
            :error-code="scanErrorCode"
            :error-message="scanErrorMessage"
          />
        </div>

        <div v-if="!inDrawer" class="grid grid-cols-[2fr_1fr] gap-px bg-[var(--wire-fine)]">
          <button
            type="button"
            class="flex h-9 items-center justify-center plate-btn-primary"
            data-testid="scan-button"
            :disabled="scanningThisLibrary"
            @click="emit('scan')"
          >
            {{ scanningThisLibrary ? '扫描中…' : '扫描' }}
          </button>
          <button
            v-if="scanningThisLibrary"
            type="button"
            class="flex h-9 items-center justify-center gap-1.5 plate-btn text-[var(--text-secondary)]"
            data-testid="cancel-scan"
            @click="emit('cancelScan')"
          >
            <Square class="size-3" aria-hidden="true" />
            取消
          </button>
          <button
            v-else
            type="button"
            class="flex h-9 items-center justify-center plate-btn text-[var(--text-muted)]"
            data-testid="full-rescan-button"
            :disabled="scanningThisLibrary"
            @click="emit('scan', 'full')"
          >
            完整重扫
          </button>
        </div>

        <button
          v-else
          type="button"
          class="flex h-10 w-full items-center justify-center plate-btn text-[var(--text-secondary)]"
          data-testid="full-rescan-button"
          :disabled="scanningThisLibrary"
          @click="emit('scan', 'full')"
        >
          完整重扫
        </button>
      </div>
    </section>

    <!-- Band 2: Intake pipeline numbered plate + 3-column KPI readout -->
    <section>
      <div class="plate">
        <div class="strip">
          <span class="strip-name lbl">AUTOMATION</span>
          <span class="lbl lbl-xs" data-testid="pipeline-status">{{ pipelineStatus }}</span>
        </div>

        <div
          v-if="!canEnableIntake(library)"
          class="plate-note"
          data-testid="intake-locked-note"
        >
          最近一次扫描未成功（或从未扫描），暂不能开启识别和重命名；请先成功扫描一次。
        </div>

        <div class="grid grid-cols-[36px_minmax(0,1fr)] gap-px bg-[var(--wire-fine)]">
          <span class="flex items-center justify-center bg-background font-mono text-xs text-[var(--text-muted)]">00</span>
          <div class="bg-background px-3">
            <SwitchRow
              label="扫描"
              testid="cabin-auto-scan"
              :checked="library.auto_scan"
              :disabled="switchUpdating"
              @change="emit('toggleAutomation', 'scan')"
            />
          </div>

          <span class="flex items-center justify-center bg-background font-mono text-xs text-[var(--text-muted)]">01</span>
          <div class="bg-background px-3">
            <SwitchRow
              label="识别"
              testid="cabin-intake-metadata"
              :checked="library.intake_metadata_refresh"
              :disabled="switchUpdating || (!library.intake_metadata_refresh && !canEnableIntake(library))"
              :title="switchTitle(library.intake_metadata_refresh, '识别')"
              @change="emit('toggleAutomation', 'metadata')"
            />
          </div>

          <span class="flex items-center justify-center bg-background font-mono text-xs text-[var(--text-muted)]">02</span>
          <div class="bg-background px-3">
            <SwitchRow
              label="重命名"
              testid="cabin-intake-rename"
              :checked="library.intake_rename"
              :disabled="switchUpdating || (!library.intake_rename && !canEnableIntake(library))"
              :title="switchTitle(library.intake_rename, '重命名')"
              @change="emit('toggleAutomation', 'rename')"
            />
          </div>

          <span class="flex items-center justify-center bg-background font-mono text-xs text-[var(--text-muted)]">03</span>
          <div class="flex min-h-11 items-center justify-between bg-background px-3 text-[var(--text-muted)] rail:min-h-8">
            <span>转换</span>
            <span>后续</span>
          </div>
        </div>

        <div class="grid grid-cols-3 gap-px bg-[var(--wire-fine)] text-center">
          <div class="bg-background py-2.5">
            <span class="lbl lbl-xs block">上次通过</span>
            <span class="plate-value font-medium">
              {{ lastRun?.passed ?? 0 }}
            </span>
          </div>
          <button
            type="button"
            class="cursor-pointer py-2.5 transition-colors focus-visible:z-10 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :class="attention > 0 ? 'bg-[var(--warning-weak)] text-[var(--warning-ink)] hover:opacity-90' : 'bg-background hover:bg-muted/60'"
            title="查看需注意的文件夹"
            @click="emit('selectAttentionLens')"
          >
            <span class="lbl lbl-xs inline-flex items-center justify-center gap-0.5">
              <span>需注意</span>
              <ChevronRight class="size-3" aria-hidden="true" />
            </span>
            <span
              class="plate-value font-medium"
              :class="attention > 0 ? 'font-semibold text-[var(--warning-ink)]' : ''"
            >
              {{ attention }}
            </span>
          </button>
          <div class="bg-background py-2.5">
            <span class="lbl lbl-xs block">待处理</span>
            <span class="plate-value font-medium">{{ pending }}</span>
          </div>
        </div>

        <div
          v-if="(running && lastRun) || intakeError"
          class="space-y-1 bg-background px-3 py-2"
        >
          <p v-if="running && lastRun" class="text-[var(--text-secondary)]" data-testid="intake-running">
            入库整理进行中 · {{ intakeProgressText(lastRun) }}
          </p>
          <p v-if="intakeError" class="text-destructive" role="alert">
            读取入库整理状态失败
          </p>
        </div>

        <div v-if="canLoad || pending > 0" class="flex gap-px bg-[var(--wire-fine)]">
          <button
            v-if="canLoad"
            type="button"
            class="flex h-9 flex-1 items-center justify-center plate-btn-primary"
            data-testid="cabin-load-workset"
            :disabled="running || currentPending"
            @click="emit('askLoad')"
          >
            载入需注意 ({{ attention }})
          </button>
          <button
            v-if="pending > 0"
            type="button"
            class="flex h-9 flex-1 items-center justify-center plate-btn px-2 text-[var(--text-secondary)]"
            data-testid="intake-ignore-pending"
            :disabled="ignorePending"
            @click="emit('ignorePending')"
          >
            忽略全部待处理 ({{ pending }})
          </button>
        </div>
      </div>

      <span class="sr-only" data-testid="intake-counts">待处理 {{ pending }} · 需注意 {{ attention }}</span>
    </section>

    <!-- Band 3: Properties plate (name and delete live in the edit dialog) -->
    <section>
      <div class="plate">
        <div class="strip">
          <span class="strip-name lbl">PROPERTIES</span>
        </div>

        <button
          type="button"
          class="flex min-h-11 w-full items-center justify-between plate-btn px-3 text-xs text-[var(--text-secondary)] rail:min-h-8"
          data-testid="cabin-edit-library"
          :disabled="savingProps"
          @click="emit('editLibrary')"
        >
          <span>编辑媒体库…</span>
          <ChevronRight class="size-3.5 text-[var(--text-muted)]" aria-hidden="true" />
        </button>
      </div>
    </section>
  </div>
</template>

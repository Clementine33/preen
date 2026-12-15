<script setup lang="ts">
import type { ScanStatus, ScanTerminal } from '@/stores/scan'

defineProps<{
  status: ScanStatus
  terminal?: ScanTerminal | null
  filesScanned: number
  dirsScanned: number
  errorCode?: string | null
  errorMessage?: string | null
}>()
</script>

<template>
  <div
    v-if="status !== 'idle'"
    class="relative workbench-bar"
    :class="status === 'error' ? 'text-[var(--danger-ink)]' : ''"
    role="status"
    aria-live="polite"
  >
    <span class="font-medium">
      <template v-if="status === 'scanning'">正在扫描</template>
      <template v-else-if="status === 'completed'">扫描完成</template>
      <template v-else-if="status === 'cancelled'">{{ terminal === 'transport' ? '扫描停止已请求，结果尚未确认' : '已停止' }}</template>
      <template v-else>{{ terminal === 'transport' ? '扫描结果尚未确认' : '扫描失败' }}</template>
    </span>
    <span v-if="status === 'scanning' || status === 'completed'" class="font-mono text-muted-foreground">
      {{ filesScanned }} 个文件 · {{ dirsScanned }} 个目录
    </span>
    <span v-if="status === 'error'" class="min-w-0 truncate">
      {{ errorCode }}<template v-if="errorCode && errorMessage"> · </template>{{ errorMessage }}
    </span>
    <!-- On the bar's own bottom line, so a running scan is no taller than its result. -->
    <div v-if="status === 'scanning'" class="absolute inset-x-0 bottom-0 h-0.5 overflow-hidden bg-border" role="progressbar" aria-label="扫描进行中">
      <div class="scan-progress h-full w-1/3 bg-[var(--ring)]" />
    </div>
  </div>
</template>

<style scoped>
.scan-progress {
  animation: scan-traverse 1.25s ease-in-out infinite alternate;
}
@keyframes scan-traverse {
  from { transform: translateX(-100%); }
  to { transform: translateX(300%); }
}
@media (prefers-reduced-motion: reduce) {
  .scan-progress { animation: none; width: 100%; opacity: 0.65; }
}
:global(.reduce-motion) .scan-progress { animation: none; width: 100%; opacity: 0.65; }
</style>

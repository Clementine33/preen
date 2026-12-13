<script setup lang="ts">
import type { Library } from '@/lib/api/types'

defineProps<{ library: Library }>()

const reasons = {
  watch_limit: '监听数量已达上限',
  watch_overflow: '监听事件队列溢出',
  watch_unavailable: '文件监听不可用',
} satisfies Record<NonNullable<Library['watch_error']>, string>
</script>

<template>
  <span v-if="library.catch_up_pending || library.watch_error" class="text-xs text-[var(--text-secondary)]">
    <span v-if="library.catch_up_pending" class="block">待补扫</span>
    <span v-if="library.watch_error" class="block">{{ reasons[library.watch_error] }}</span>
  </span>
</template>

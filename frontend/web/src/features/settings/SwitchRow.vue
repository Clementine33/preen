<script setup lang="ts">
/**
 * One labelled on/off row of a cabin plate or a settings field. The whole row is the click
 * target (a label around a native checkbox exposed as a switch) and the state
 * is spelled out as 开/关 beside the track, so it never rests on shape alone.
 */
defineProps<{
  label: string
  checked: boolean
  disabled?: boolean
  title?: string
  testid: string
}>()
const emit = defineEmits<{ change: [] }>()
</script>

<template>
  <label
    class="switch flex min-h-11 w-full justify-between rail:min-h-8"
    :title="title"
  >
    <span class="min-w-0 truncate">{{ label }}</span>
    <span class="flex shrink-0 items-center gap-2">
      <span class="w-4 text-right text-xs text-[var(--text-secondary)]" aria-hidden="true">{{ checked ? '开' : '关' }}</span>
      <input
        type="checkbox"
        role="switch"
        :data-testid="testid"
        :checked="checked"
        :disabled="disabled"
        :aria-checked="checked"
        @change="emit('change')"
      >
      <span class="track" />
    </span>
  </label>
</template>

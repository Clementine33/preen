<script setup lang="ts">
/**
 * Filter tabs with counts for a results list, drawn like the overview's lens
 * tabs: the current one is marked by a 2px bottom line, never a fill.
 */
defineProps<{ tabs: { key: string, label: string, count: number }[], modelValue: string }>()
defineEmits<{ 'update:modelValue': [key: string] }>()
</script>

<template>
  <div role="tablist" class="flex flex-wrap" data-testid="result-tabs">
    <button
      v-for="tab in tabs"
      :key="tab.key"
      type="button"
      role="tab"
      :aria-selected="tab.key === modelValue"
      :data-testid="`tab-${tab.key}`"
      class="flex h-7 items-center gap-1.5 border-b-2 px-2 text-xs transition-colors focus-visible:outline-1 focus-visible:outline-offset-2 focus-visible:outline-[var(--wire-strong)]"
      :class="tab.key === modelValue
        ? 'border-[var(--invert-bg)] font-medium text-foreground'
        : 'border-transparent text-[var(--text-secondary)] hover:bg-muted/60'"
      @click="$emit('update:modelValue', tab.key)"
    >
      {{ tab.label }}<span class="font-mono tabular-nums">{{ tab.count }}</span>
    </button>
  </div>
</template>

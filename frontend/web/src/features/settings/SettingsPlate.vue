<script setup lang="ts">
/**
 * A Task's common settings drawn as a cabin plate: the SETTINGS strip carries
 * 恢复默认, the scope line says who shares the values, and the fields keep
 * their own hairline rows inside one cell.
 */
defineProps<{
  /** Who shares these values. */
  scope: string
  canRestore: boolean
  disabled?: boolean
}>()
defineEmits<{ restore: [] }>()
</script>

<template>
  <section class="plate" aria-label="设置" data-testid="settings-plate">
    <div class="strip">
      <span class="strip-name lbl">SETTINGS</span>
      <button
        type="button"
        class="lbl lbl-xs px-1 transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50"
        :disabled="disabled || !canRestore"
        data-testid="settings-restore-defaults"
        @click="$emit('restore')"
      >
        恢复默认
      </button>
    </div>
    <div class="bg-background px-3 pt-2.5">
      <span class="lbl lbl-xs block">{{ scope }}</span>
      <slot />
    </div>
  </section>
</template>

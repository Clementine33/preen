<script setup lang="ts">
/**
 * The frame of a Task's cabin: its settings plate and, after it, whatever the
 * host stacks below (the execution plates), in one column that scrolls with
 * its carrier — the wide tier's detail column or the mid/narrow sheet. The
 * apply bar sticks to the column's foot while there are unapplied edits, so
 * it stays in view when the reader has scrolled down to the plates.
 */
defineProps<{
  /** Mounted in a sheet, whose own padding is the gutter. */
  inDrawer?: boolean
}>()
</script>

<template>
  <div class="flex min-h-full flex-col" data-testid="task-settings">
    <div class="flex-1 space-y-4" :class="inDrawer ? '' : 'p-4'" data-testid="settings-body">
      <slot />
    </div>
    <div class="sticky bottom-0">
      <slot name="bar" />
    </div>
  </div>
</template>

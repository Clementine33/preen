<script setup lang="ts" generic="T">
/**
 * The list of the task pages, where a record can hold thousands of folders,
 * drawn like the overview's folder list: a precision column header (the
 * `head` slot, sticky at the top of the scroller), a fixed status column, a
 * name column that wraps long names and an action column, with a divider only
 * under the hovered row. It does not scroll: the results pane around it is
 * the page's one scroller. Every row is rendered, but `content-visibility:
 * auto` makes the browser skip layout and paint of the rows out of view; the
 * reserved size in `rowClass` stands in until a row has been drawn once, so
 * the scrollbar stays put. The rows are plain DOM, so find-in-page and
 * assistive tech still reach all of them.
 */
withDefaults(
  defineProps<{
    items: T[]
    itemKey: (item: T) => string
    testid: string
    rowClass?: string
  }>(),
  { rowClass: 'min-h-12 [contain-intrinsic-size:auto_48px]' },
)
defineSlots<{
  default: (props: { item: T }) => unknown
  head?: () => unknown
}>()
</script>

<template>
  <div class="text-xs">
    <div
      v-if="$slots.head"
      class="sticky top-0 z-[1] grid h-9 grid-cols-[6rem_minmax(0,1fr)_auto] items-center gap-2 border-b border-[var(--wire-strong)] bg-muted px-2 font-medium text-muted-foreground rail:px-4"
    >
      <slot name="head" />
    </div>
    <ul class="m-0 w-full list-none p-0" :data-testid="testid">
      <li
        v-for="item in items"
        :key="itemKey(item)"
        class="grid w-full grid-cols-[6rem_minmax(0,1fr)_auto] items-center gap-2 border-b border-transparent px-2 py-1.5 transition-colors [content-visibility:auto] hover:border-border hover:bg-accent/45 rail:px-4"
        :class="rowClass"
      >
        <slot :item="item" />
      </li>
    </ul>
  </div>
</template>

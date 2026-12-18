<script setup lang="ts">
import { computed } from 'vue'
import { useLibraryList } from '@/queries/libraries'
import { useWorkDetailStore } from '@/stores/work-detail'

// The FILES tab's path: breadcrumbs from the copy root, then (when the work has
// several copies) the library the tree is read from. Its host lays it out:
// WorkBay's bar holds it in line with the tabs (a line of its own when pinned),
// the phone sheet stacks it over the file list.

const store = useWorkDetailStore()
const { librariesData } = useLibraryList()
const copyLibrary = computed(() =>
  librariesData.value.find(library => library.id === store.activeCopy?.library_id)?.name ?? '—',
)
const crumbs = computed(() => (store.copy
  ? ['/', ...store.cwd]
  : []))
</script>

<template>
  <span class="crumbs">
    <template v-for="(crumb, i) in crumbs" :key="i">
      <span v-if="i > 0" class="crumb-sep" aria-hidden="true">›</span>
      <button
        class="crumb" type="button" lang="ja" :aria-current="i === crumbs.length - 1 ? 'true' : undefined"
        @click="store.selectDir(store.cwd.slice(0, i))"
      >{{ crumb }}</button>
    </template>
    <!-- Several copies are usually one work stored twice: no switching, only which library this tree is read from. -->
    <span v-if="(store.content?.copies.length ?? 0) > 1" class="lbl lbl-xs copy-pick">{{ copyLibrary }}</span>
  </span>
</template>

<style scoped>
.crumbs { display: flex; align-items: center; gap: 2px; min-width: 0; overflow-x: auto; scrollbar-width: none; }
.crumb { font-size: var(--text-xs); letter-spacing: var(--track-label); color: var(--fg-muted); padding: 0 4px; height: 18px; white-space: nowrap; background: none; border: none; cursor: pointer; }
.crumb:hover { color: var(--fg-base); background: var(--bg-subtle); }
.crumb[aria-current='true'] { color: var(--fg-base); font-weight: 600; }
.crumb-sep { color: var(--fg-meta); font-family: var(--font-mono); font-size: var(--text-2xs); }
.copy-pick { margin-left: auto; padding-left: var(--sp-3); flex-shrink: 0; }
</style>

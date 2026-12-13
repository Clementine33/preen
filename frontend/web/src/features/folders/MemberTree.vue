<script setup lang="ts">
import type { Component } from 'vue'
import type { TreeModel, TreeModelNode } from './tree-model'
import type { TreeFileKind } from './tree-stats'
import type { TreeNode } from '@/lib/api/types'
import { Captions, ChevronDown, ChevronRight, ChevronsDownUp, ChevronsUpDown, File, FileAudio, FileImage, FileText, FileVideo, Folder, Music } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { createTreeModel } from './tree-model'
import { classifyTreeFile } from './tree-stats'

/**
 * The shared member tree: the same renderer for the workbench overview's file
 * page and a conversion member's file page. It reads and selects the files and
 * folders of ONE member directory; it knows nothing about plans, drafts or
 * revisions — the plan's own review view is a separate component fed by the
 * frozen plan (ADR 0001). Actions on the selection live in the page's
 * toolbar, not on the rows (ADR 0002).
 *
 * Selection is by member-relative path, which is also how every file
 * operation addresses its items; a selected folder stands for what is below
 * it. A symlinked path never appears as a manageable file: links are not
 * recursed into, and the backend refuses them.
 */
const props = withDefaults(
  defineProps<{
    root: TreeNode
    /** File modification is unavailable: refreshing, or the app is busy. */
    frozen?: boolean
    /** A refresh failed: the tree below is the cached one, and says so. */
    stale?: boolean
    /** Optional substring filter on file/folder names and relative paths. */
    filterQuery?: string
    /** Whether to render the tree's own expand/collapse toolbar. */
    showExpandControls?: boolean
    /** Aligns the column header with the 48px WorkbenchNav overview band at @[641px]:. */
    alignHeader?: boolean
  }>(),
  {
    frozen: false,
    stale: false,
    filterQuery: '',
    showExpandControls: true,
    alignHeader: false,
  },
)

const emit = defineEmits<{
  selectionChange: [paths: string[]]
  clearFilter: []
}>()

const model = ref<TreeModel>(createTreeModel(props.root))

// A re-read of the same member (refresh, media facts, a finished operation)
// keeps what the user opened and marked; only vanished entries drop.
watch(
  () => props.root,
  (root) => {
    const before = model.value.selectedPaths()
    model.value = createTreeModel(root, model.value)
    const after = model.value.selectedPaths()
    if (after.length !== before.length)
      emit('selectionChange', after)
  },
)

const hasDirs = computed(() => model.value.root.children.some(node => node.type === 'dir'))
const trimmedFilter = computed(() => props.filterQuery.trim().toLowerCase())
const isFiltering = computed(() => trimmedFilter.value.length > 0)

defineExpose({
  expandAll: () => model.value.setAllExpanded(true),
  collapseAll: () => model.value.setAllExpanded(false),
  clearSelection: () => {
    model.value.selected.clear()
    emit('selectionChange', [])
  },
  hasDirs,
})

function filterTreeNodes(root: TreeModelNode, query: string): TreeModelNode[] {
  const out: TreeModelNode[] = []
  const matches = (node: TreeModelNode): boolean =>
    node.name.toLowerCase().includes(query) || node.relPath.toLowerCase().includes(query)

  const visit = (node: TreeModelNode): boolean => {
    const start = out.length
    if (node !== root)
      out.push(node)
    let descendantMatched = false
    for (const child of node.children) {
      if (child.type === 'dir') {
        if (visit(child))
          descendantMatched = true
      }
      else if (matches(child)) {
        out.push(child)
        descendantMatched = true
      }
    }
    const selfMatched = node !== root && matches(node)
    if (node !== root && !selfMatched && !descendantMatched) {
      out.length = start
      return false
    }
    return selfMatched || descendantMatched
  }

  visit(root)
  return out
}

const rows = computed(() =>
  isFiltering.value
    ? filterTreeNodes(model.value.root, trimmedFilter.value)
    : model.value.getVisibleNodes(),
)

function checked(node: TreeModelNode): boolean {
  return model.value.dirSelection(node.relPath) === 'checked'
}

function setSelected(node: TreeModelNode, on: boolean): void {
  model.value.select(node.relPath, on)
  emit('selectionChange', model.value.selectedPaths())
}

function onToggle(node: TreeModelNode, event: Event): void {
  setSelected(node, (event.target as HTMLInputElement).checked)
}

function onNameClick(node: TreeModelNode): void {
  if (props.frozen || model.value.isCovered(node.relPath) || (node.type === 'dir' && isFiltering.value))
    return
  setSelected(node, !model.value.selected.has(node.relPath))
}

const FILE_ICONS: Record<TreeFileKind, Component> = {
  audio: FileAudio,
  image: FileImage,
  video: FileVideo,
  lyrics: Captions,
  text: FileText,
  other: File,
}

function fileKind(node: TreeModelNode): TreeFileKind {
  return classifyTreeFile(node.name, node.format).kind
}

function fileIcon(node: TreeModelNode): Component {
  return FILE_ICONS[fileKind(node)]
}

function formatSpec(node: TreeModelNode): string {
  if (node.type !== 'file')
    return ''
  const info = classifyTreeFile(node.name, node.format)
  if (info.kind !== 'audio')
    return info.label
  const parts: string[] = []
  if (info.label)
    parts.push(info.label)
  if (node.bitrate && node.bitrate > 0)
    parts.push(`${Math.round(node.bitrate / 1000)}k`)
  return parts.join(' · ')
}

function formatBytes(size: number | null): string {
  if (size === null || size < 0)
    return ''
  if (size >= 1024 * 1024)
    return `${(size / (1024 * 1024)).toFixed(1)} MB`
  if (size >= 1024)
    return `${Math.round(size / 1024)} KB`
  return `${size} B`
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col bg-card" data-testid="member-tree">
    <p
      v-if="stale"
      class="border-b border-border bg-muted px-3 py-1.5 text-xs text-[var(--warning-ink,var(--text-secondary))]"
      data-testid="tree-stale"
    >
      未能刷新：下面是上次扫描的内容，可能已过期。
    </p>
    <div v-if="showExpandControls && hasDirs && !isFiltering" class="flex shrink-0 items-center justify-end gap-1 border-b border-border px-2 py-1">
      <Button size="xs" variant="ghost" data-testid="expand-all" @click="model.setAllExpanded(true)">
        <ChevronsUpDown class="size-3.5" />全部展开
      </Button>
      <Button size="xs" variant="ghost" data-testid="collapse-all" @click="model.setAllExpanded(false)">
        <ChevronsDownUp class="size-3.5" />全部折叠
      </Button>
    </div>

    <div
      v-if="rows.length > 0"
      data-testid="member-tree-header"
      class="grid h-9 shrink-0 grid-cols-[minmax(0,1fr)_76px] items-center gap-2 border-b border-[var(--wire-strong)] bg-muted/35 px-2 text-xs font-medium text-muted-foreground @[641px]:grid-cols-[minmax(0,1fr)_128px_84px] @[641px]:px-4"
      :class="alignHeader && '@[641px]:h-12'"
    >
      <span class="truncate">名称</span>
      <span class="hidden text-right @[641px]:block">格式 / 码率</span>
      <span class="text-right">大小</span>
    </div>

    <div class="min-h-0 flex-1 overflow-auto">
      <div v-if="rows.length > 0" role="tree" aria-label="文件夹内容" class="pb-2">
        <div
          v-for="node in rows"
          :key="node.id"
          :data-testid="`tree-row-${node.relPath}`"
          :data-rel-path="node.relPath"
          :data-indent="node.depth - 1"
          role="treeitem"
          :aria-level="node.depth"
          :aria-expanded="node.type === 'dir' ? (isFiltering || model.isExpanded(node.relPath)) : undefined"
          :aria-selected="checked(node)"
          class="grid min-h-11 grid-cols-[minmax(0,1fr)_76px] items-center gap-2 py-1 pr-2 [--indent:12px] [--tree-pad:8px] transition-colors hover:bg-accent/45 @[641px]:min-h-9 @[641px]:grid-cols-[minmax(0,1fr)_128px_84px] @[641px]:pr-4 @[641px]:[--indent:18px] @[641px]:[--tree-pad:16px]"
          :class="{ 'bg-accent/30': model.selected.has(node.relPath) }"
        >
          <div
            class="flex min-w-0 items-center gap-2"
            :style="{ paddingLeft: `calc(var(--tree-pad) + ${node.depth - 1} * var(--indent))` }"
          >
            <button
              v-if="node.type === 'dir'"
              type="button"
              :disabled="isFiltering"
              class="grid size-6 shrink-0 place-items-center rounded text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none disabled:cursor-default disabled:opacity-60"
              :aria-label="`${model.isExpanded(node.relPath) ? '折叠' : '展开'} ${node.name}`"
              @click="model.toggleDir(node.relPath)"
            >
              <ChevronDown v-if="isFiltering || model.isExpanded(node.relPath)" class="size-3.5" />
              <ChevronRight v-else class="size-3.5" />
            </button>
            <span v-else class="size-6 shrink-0" aria-hidden="true" />

            <input
              :data-testid="`${node.type === 'file' ? 'file' : 'dir'}-checkbox-${node.relPath}`"
              type="checkbox"
              :checked="checked(node)"
              :indeterminate="node.type === 'dir' && model.dirSelection(node.relPath) === 'indeterminate'"
              :aria-label="`选择 ${node.name}`"
              :title="node.type === 'dir' && isFiltering ? '筛选中不能勾选整个文件夹，请直接勾选文件或清空筛选' : undefined"
              :disabled="frozen || model.isCovered(node.relPath) || (node.type === 'dir' && isFiltering)"
              class="size-4 shrink-0 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              @change="onToggle(node, $event)"
            >

            <span
              v-if="node.type === 'dir'"
              class="grid size-4 shrink-0 place-items-center"
              :class="isFiltering || model.isExpanded(node.relPath) ? 'text-[var(--brand)]' : 'text-muted-foreground'"
              aria-hidden="true"
            >
              <Folder class="size-4" />
            </span>
            <span
              v-else
              class="grid size-4 shrink-0 place-items-center text-muted-foreground"
              :data-file-kind="fileKind(node)"
              aria-hidden="true"
            >
              <component :is="fileIcon(node)" class="size-4" />
            </span>

            <span
              class="min-w-0 flex-1"
              :class="frozen || model.isCovered(node.relPath) || (node.type === 'dir' && isFiltering) ? 'cursor-default' : 'cursor-pointer'"
              @click="onNameClick(node)"
            >
              <span
                class="line-clamp-2 font-heading text-sm [overflow-wrap:anywhere] @[641px]:block @[641px]:truncate"
                :class="node.type === 'dir' ? 'font-semibold' : 'font-normal'"
                :title="node.name"
              >
                {{ node.name }}
              </span>
              <span
                v-if="node.type === 'file' && formatSpec(node)"
                class="block font-mono text-2xs tracking-[var(--track-data)] text-[var(--text-muted)] tabular-nums @[641px]:hidden"
              >
                {{ formatSpec(node) }}
              </span>
            </span>
          </div>

          <span
            class="hidden truncate text-right font-mono text-2xs tracking-[var(--track-data)] text-[var(--text-muted)] tabular-nums @[641px]:block"
          >
            {{ formatSpec(node) }}
          </span>

          <span class="text-right whitespace-nowrap tabular-nums">
            <span
              v-if="node.type === 'file'"
              class="font-mono text-2xs tracking-[var(--track-data)] text-[var(--text-muted)]"
            >
              {{ formatBytes(node.size) }}
            </span>
            <span v-else class="font-sans text-xs text-[var(--text-muted)]">
              {{ node.children.length }} 项
            </span>
          </span>
        </div>
      </div>

      <div v-else-if="isFiltering" class="grid min-h-40 place-items-center px-4 text-center" data-testid="tree-filter-empty">
        <div class="max-w-xs space-y-2">
          <p class="text-xs text-[var(--text-muted)]">没有匹配「{{ filterQuery.trim() }}」的文件。</p>
          <Button size="xs" variant="outline" data-testid="tree-filter-clear" @click="emit('clearFilter')">
            清空筛选
          </Button>
        </div>
      </div>

      <div v-else class="grid min-h-40 place-items-center px-4 text-center">
        <div class="max-w-xs">
          <Music class="mx-auto size-6 text-muted-foreground" />
          <h3 class="mt-2 font-heading text-sm font-semibold">这个文件夹是空的</h3>
          <p class="mt-1 text-xs leading-5 text-muted-foreground">
            扫描后这里会显示目录内容。
          </p>
        </div>
      </div>
    </div>
  </div>
</template>

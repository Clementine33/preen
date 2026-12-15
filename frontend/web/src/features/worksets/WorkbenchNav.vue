<script setup lang="ts">
import type { QueryClient } from '@tanstack/vue-query'
import type { Library } from '@/lib/api/types'
import {
  ArrowLeft,
  ChevronsUpDown,
  Folder,
  PanelLeftClose,
  PanelLeftOpen,
  SquareLibrary,
} from '@lucide/vue'
import { VUE_QUERY_CLIENT } from '@tanstack/vue-query'
import { computed, inject, onScopeDispose, shallowRef } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { queryKeys } from '@/queries/query-keys'
import { useWorksetEditorStore } from '@/stores/workset-editor'
import { workbenchNav, workbenchNavPosition, workbenchSectionRoute } from './workbench-nav'

/**
 * The workbench's contextual navigation (Hairline + 48px compact rail).
 *
 * One list, two carriers: desktop renders either the full 200px labelled sidebar or
 * the collapsed 48px rail (Folder icon for overview + mechanical 01/02/03 steps);
 * narrow mobile screens render the fullscreen architectural Index.
 */
const props = withDefaults(
  defineProps<{
    libraryId: string
    libraryName?: string
    compact?: boolean
    canCollapse?: boolean
    indexMode?: boolean
  }>(),
  {
    libraryName: '',
    compact: false,
    canCollapse: false,
    indexMode: false,
  },
)

const emit = defineEmits<{
  toggleCompact: []
  closeIndex: []
}>()

const route = useRoute()
const router = useRouter()
const editor = useWorksetEditorStore()

const items = computed(() => workbenchNav(props.libraryId))
const overviewItem = computed(() => items.value.find(item => item.id === 'overview'))
const pipelineItems = computed(() => items.value.filter(item => item.id !== 'overview'))
const position = computed(() => workbenchNavPosition(route.name))

// Read already-fetched library list cache for the switcher without issuing
// requests or subscribing to unrelated query caches.
const queryClient = inject(VUE_QUERY_CLIENT, null) as QueryClient | null
const librariesData = shallowRef<Library[] | undefined>(
  queryClient?.getQueryData<Library[]>(queryKeys.libraries.list()),
)
if (queryClient) {
  const unsubscribe = queryClient.getQueryCache().subscribe((event) => {
    const key = event.query.queryKey
    if (key[0] === 'libraries' && key[1] === 'list')
      librariesData.value = queryClient.getQueryData<Library[]>(queryKeys.libraries.list())
  })
  onScopeDispose(unsubscribe)
}

const libraries = computed(() => librariesData.value ?? [])
const activeLibrary = computed(() =>
  libraries.value.find(library => library.id === props.libraryId) ?? null,
)
const resolvedLibraryName = computed(() =>
  activeLibrary.value?.name || props.libraryName || '工作集',
)

function rowClass(isCurrent: boolean): string {
  return [
    'flex w-full items-center gap-2.5 px-3 text-sm transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
    'h-8 pointer-coarse:min-h-11',
    isCurrent
      ? 'bg-primary font-medium text-primary-foreground'
      : 'text-foreground hover:bg-sidebar-accent',
  ].join(' ')
}

function switchLibrary(nextLibraryId: string): void {
  if (!nextLibraryId || nextLibraryId === props.libraryId) {
    emit('closeIndex')
    return
  }
  void router.push(workbenchSectionRoute(position.value?.current, nextLibraryId))
}
</script>

<template>
  <!-- Fullscreen mobile architectural index -->
  <div v-if="indexMode" class="space-y-6">
    <section aria-label="工作台页面">
      <p class="mb-2 font-mono text-2xs uppercase tracking-[var(--track-caps)] text-[var(--text-muted)]">
        WORKBENCH
      </p>
      <ul class="border-t border-[var(--wire-fine)]">
        <li v-if="overviewItem" class="border-b border-[var(--wire-fine)]">
          <RouterLink
            :to="overviewItem.to"
            :aria-current="position?.current === 'overview' ? 'page' : undefined"
            class="flex min-h-12 items-center gap-3 px-2.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :class="position?.current === 'overview'
              ? 'bg-primary text-primary-foreground'
              : 'text-foreground hover:bg-muted'"
            data-testid="nav-overview"
          >
            <span
              class="w-6 shrink-0 font-mono text-2xs tabular-nums"
              :class="position?.current === 'overview' ? 'text-[var(--invert-fg)]/80' : 'text-[var(--text-muted)]'"
            >
              00
            </span>
            <span class="min-w-0 flex-1 truncate">{{ overviewItem.label }}</span>
          </RouterLink>
        </li>
        <li v-for="item in pipelineItems" :key="item.id" class="border-b border-[var(--wire-fine)]">
          <RouterLink
            :to="item.to"
            :aria-current="position?.current === item.id ? 'page' : undefined"
            class="flex min-h-12 items-center gap-3 px-2.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :class="position?.current === item.id
              ? 'bg-primary text-primary-foreground'
              : 'text-foreground hover:bg-muted'"
            :data-testid="`nav-${item.id}`"
          >
            <span
              v-if="item.code"
              class="w-6 shrink-0 font-mono text-2xs tabular-nums"
              :class="position?.current === item.id ? 'text-[var(--invert-fg)]/80' : 'text-[var(--text-muted)]'"
            >
              {{ item.code }}
            </span>
            <span class="min-w-0 flex-1 truncate">{{ item.label }}</span>
            <span
              v-if="item.id === 'conversion' && editor.isDirty"
              class="size-1.5 shrink-0 bg-[var(--warning-ink)]"
              :class="position?.current === item.id && 'outline outline-1 outline-[var(--invert-fg)]'"
              title="有未应用的修改"
              data-testid="nav-dirty"
            />
          </RouterLink>
        </li>
      </ul>
    </section>

    <slot name="index-context" />

    <section aria-label="媒体库切换">
      <p class="mb-2 font-mono text-2xs uppercase tracking-[var(--track-caps)] text-[var(--text-muted)]">
        LIBRARY
      </p>
      <ul v-if="libraries.length > 0" class="border-t border-[var(--wire-fine)]" data-testid="nav-library-list">
        <li v-for="lib in libraries" :key="lib.id" class="border-b border-[var(--wire-fine)]">
          <button
            type="button"
            :aria-current="lib.id === libraryId ? 'true' : undefined"
            class="flex min-h-11 w-full items-center justify-between gap-2 px-2.5 text-left text-sm transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            :class="lib.id === libraryId
              ? 'bg-primary font-medium text-primary-foreground'
              : 'text-[var(--text-secondary)] hover:bg-muted hover:text-foreground'"
            :data-testid="`nav-library-${lib.id}`"
            @click="switchLibrary(lib.id)"
          >
            <span class="min-w-0 flex-1 truncate">{{ lib.name }}</span>
            <span
              v-if="lib.id === libraryId"
              class="shrink-0 font-mono text-2xs uppercase tracking-[var(--track-label)] text-[var(--invert-fg)]/80"
            >
              ACTIVE
            </span>
          </button>
        </li>
      </ul>
      <div class="mt-3">
        <RouterLink
          to="/worksets"
          class="flex min-h-11 w-full items-center gap-2 border border-[var(--wire-control)] px-3 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          data-testid="nav-all-worksets"
        >
          <ArrowLeft class="size-3.5 shrink-0" aria-hidden="true" />
          <span>全部工作集</span>
        </RouterLink>
      </div>
    </section>
  </div>

  <div v-else class="flex h-full min-h-0 flex-col">
    <!-- Aligned 40px top bar: hosts library switcher + merged collapse toggle -->
    <div
      class="flex h-10 shrink-0 items-center border-b border-[var(--wire-fine)]"
      :class="compact ? 'justify-center px-1' : 'gap-1 px-2'"
    >
      <template v-if="!compact">
        <DropdownMenu v-if="libraries.length > 0">
          <DropdownMenuTrigger as-child>
            <button
              type="button"
              class="flex h-8 min-w-0 flex-1 items-center justify-between gap-2 px-2 text-sm font-medium text-foreground transition-colors hover:bg-sidebar-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              data-testid="workbench-library-switcher"
            >
              <span class="min-w-0 truncate">{{ resolvedLibraryName }}</span>
              <ChevronsUpDown class="size-3.5 shrink-0 text-[var(--text-muted)]" aria-hidden="true" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent side="bottom" align="start" :side-offset="4" class="w-48 p-1">
            <p class="px-2 py-1 text-xs text-[var(--text-muted)]">切换媒体库</p>
            <DropdownMenuRadioGroup
              :model-value="libraryId"
              @update:model-value="v => switchLibrary(String(v))"
            >
              <DropdownMenuRadioItem
                v-for="lib in libraries"
                :key="lib.id"
                :value="lib.id"
                class="cursor-pointer text-xs"
              >
                <span class="min-w-0 flex-1 truncate">{{ lib.name }}</span>
              </DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>
        <span v-else class="min-w-0 flex-1 truncate px-2 text-sm font-medium text-foreground">
          {{ resolvedLibraryName }}
        </span>
      </template>

      <button
        v-if="canCollapse"
        type="button"
        :aria-expanded="!compact"
        aria-controls="workbench-nav"
        :aria-label="compact ? '展开导航' : '收起导航'"
        :title="compact ? '展开导航' : '收起导航'"
        class="grid size-7 shrink-0 place-items-center text-[var(--text-secondary)] transition-colors hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11 pointer-coarse:min-w-11"
        data-testid="workbench-nav-collapse"
        @click="emit('toggleCompact')"
      >
        <PanelLeftOpen v-if="compact" class="size-4" aria-hidden="true" />
        <PanelLeftClose v-else class="size-4" aria-hidden="true" />
      </button>
    </div>

    <!-- Compact 48px rail: Folder for overview, crisp 01/02/03 numerals for pipeline -->
    <div v-if="compact" class="flex min-h-0 flex-1 flex-col items-center gap-1 overflow-y-auto py-2.5">
      <DropdownMenu v-if="libraries.length > 0">
        <DropdownMenuTrigger as-child>
          <button
            type="button"
            :title="`切换媒体库（当前：${resolvedLibraryName}）`"
            :aria-label="`切换媒体库（当前：${resolvedLibraryName}）`"
            class="grid size-9 shrink-0 place-items-center text-foreground transition-colors hover:bg-sidebar-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            data-testid="workbench-library-switcher"
          >
            <SquareLibrary class="size-4" aria-hidden="true" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent side="right" align="start" :side-offset="6" class="w-48 p-1">
          <p class="px-2 py-1 text-xs text-[var(--text-muted)]">切换媒体库</p>
          <DropdownMenuRadioGroup
            :model-value="libraryId"
            @update:model-value="v => switchLibrary(String(v))"
          >
            <DropdownMenuRadioItem
              v-for="lib in libraries"
              :key="lib.id"
              :value="lib.id"
              class="cursor-pointer text-xs"
            >
              <span class="min-w-0 flex-1 truncate">{{ lib.name }}</span>
            </DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>

      <div v-if="libraries.length > 0" class="my-1 w-6 border-t border-[var(--wire-fine)]" />

      <RouterLink
        v-if="overviewItem"
        :to="overviewItem.to"
        :title="overviewItem.label"
        :aria-label="overviewItem.label"
        :aria-current="position?.current === 'overview' ? 'page' : undefined"
        class="grid size-9 shrink-0 place-items-center transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        :class="position?.current === 'overview' ? 'bg-primary text-primary-foreground' : 'text-foreground hover:bg-sidebar-accent'"
        data-testid="nav-overview"
      >
        <Folder class="size-4" aria-hidden="true" />
      </RouterLink>

      <div class="my-1.5 w-6 border-t border-[var(--wire-fine)]" />

      <RouterLink
        v-for="item in pipelineItems"
        :key="item.id"
        :to="item.to"
        :title="item.label"
        :aria-label="item.label"
        :aria-current="position?.current === item.id ? 'page' : undefined"
        class="relative grid size-9 shrink-0 place-items-center font-mono text-xs font-medium tabular-nums transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        :class="position?.current === item.id ? 'bg-primary text-primary-foreground' : 'text-foreground hover:bg-sidebar-accent'"
        :data-testid="`nav-${item.id}`"
      >
        <span>{{ item.code }}</span>
        <span
          v-if="item.id === 'conversion' && editor.isDirty"
          class="absolute top-1.5 right-1.5 size-1.5 bg-[var(--warning-ink)]"
          :class="position?.current === item.id && 'outline outline-1 outline-[var(--invert-fg)]'"
          title="有未应用的修改"
          data-testid="nav-dirty"
        />
      </RouterLink>

      <div class="mt-auto border-t border-[var(--wire-fine)] pt-2">
        <RouterLink
          to="/worksets"
          title="全部工作集"
          aria-label="全部工作集"
          class="grid size-9 shrink-0 place-items-center text-[var(--text-secondary)] transition-colors hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          data-testid="nav-all-worksets"
        >
          <ArrowLeft class="size-4" aria-hidden="true" />
        </RouterLink>
      </div>
    </div>

    <!-- Expanded 200px Hairline list -->
    <div v-else class="flex min-h-0 flex-1 flex-col overflow-y-auto px-2 py-2.5">
      <!-- A 48px band whose line meets the pages' 48px toolbar line. -->
      <div class="-mx-2 -mt-2.5 mb-2.5 flex h-12 shrink-0 items-center border-b border-[var(--wire-fine)] px-2">
        <RouterLink
          v-if="overviewItem"
          :to="overviewItem.to"
          :aria-current="position?.current === 'overview' ? 'page' : undefined"
          :class="rowClass(position?.current === 'overview')"
          data-testid="nav-overview"
        >
          <span class="min-w-0 flex-1 truncate">{{ overviewItem.label }}</span>
        </RouterLink>
      </div>

      <ul class="space-y-0.5">
        <li v-for="item in pipelineItems" :key="item.id">
          <RouterLink
            :to="item.to"
            :aria-current="position?.current === item.id ? 'page' : undefined"
            :class="rowClass(position?.current === item.id)"
            :data-testid="`nav-${item.id}`"
          >
            <span
              v-if="item.code"
              class="w-4 shrink-0 text-center font-mono text-2xs tabular-nums"
              :class="position?.current === item.id ? 'text-[var(--invert-fg)]/80' : 'text-[var(--text-muted)]'"
            >
              {{ item.code }}
            </span>
            <span class="min-w-0 flex-1 truncate">{{ item.label }}</span>
            <!-- An unapplied edit is never hidden behind the section switch. -->
            <span
              v-if="item.id === 'conversion' && editor.isDirty"
              class="size-1.5 shrink-0 bg-[var(--warning-ink)]"
              :class="position?.current === item.id && 'outline outline-1 outline-[var(--invert-fg)]'"
              title="有未应用的修改"
              data-testid="nav-dirty"
            />
          </RouterLink>
        </li>
      </ul>

      <div class="mt-auto border-t border-[var(--wire-fine)] pt-2">
        <RouterLink
          to="/worksets"
          class="flex h-8 w-full items-center gap-2 px-3 text-xs text-[var(--text-secondary)] transition-colors hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11"
          data-testid="nav-all-worksets"
        >
          <ArrowLeft class="size-3.5 shrink-0" aria-hidden="true" />
          <span>全部工作集</span>
        </RouterLink>
      </div>
    </div>
  </div>
</template>

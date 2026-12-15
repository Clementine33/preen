<script setup lang="ts">
import type { RouteLocationRaw } from 'vue-router'
import { ChevronLeft, Equal, X } from '@lucide/vue'
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import GlobalMenu from '@/components/layout/GlobalMenu.vue'
import { useContainerTier } from '@/composables/use-container-tier'
import { useLibraryUiStore } from '@/stores/library-ui'

/**
 * Container-adaptive workbench shell.
 *
 * One named container decides every size in CSS at the shared breakpoints; the
 * composable observes the same element only to pick the interaction model
 * (inline sidebar vs fullscreen Index). Widths: <=640 moves workspace
 * navigation and the inline Control Cabin toggle into a fixed bottom thumb
 * dock so every workbench endpoint shares one thumb-reachable chrome; above
 * that it switches between the 200px labelled sidebar and a 48px icon rail.
 *
 * The narrow Index is a Reka Dialog: modal semantics, focus containment over
 * the whole application, Esc on the topmost layer and focus restoration back to
 * the bottom dock toggle come from the primitive.
 */
const props = withDefaults(
  defineProps<{
    navTitle?: string
    detailColumn?: boolean
    /** Narrow header context: the subject and the page in view. */
    contextTitle?: string
    contextPage?: string
    /** Fixed parent of the current page, for the narrow header's back control
     * ; it is a route, never a guess from history. */
    contextBackTo?: RouteLocationRaw
    contextBackLabel?: string
    /** Narrow Control Cabin toggle state reflected in the bottom thumb dock. */
    cabinOpen?: boolean
    cabinLabel?: string
    cabinBadge?: number
    cabinDirty?: boolean
    hasCabin?: boolean
    /** Compact technical context rendered on the narrow bottom dock. */
    dockTag?: string
    dockLabel?: string
    dockCount?: number | null
  }>(),
  {
    navTitle: '工作集',
    detailColumn: true,
    contextTitle: '',
    contextPage: '',
    contextBackTo: undefined,
    contextBackLabel: '',
    cabinOpen: false,
    cabinLabel: '控制舱',
    cabinBadge: 0,
    cabinDirty: false,
    hasCabin: true,
    dockTag: '',
    dockLabel: '',
    dockCount: null,
  },
)

const emit = defineEmits<{
  toggleCabin: []
}>()

const route = useRoute()
const ui = useLibraryUiStore()
const shell = ref<HTMLElement | null>(null)
const toggle = ref<HTMLElement | null>(null)
const { tier } = useContainerTier(shell)
// Persisted per non-narrow tier in library-ui store so navigating between
// workbench pages or reloading keeps the sidebar's collapsed/expanded state.
const expanded = computed(() => {
  const layoutTier = tier.value === 'mid'
    ? 'mid'
    : 'wide'
  return ui.isNavExpanded(layoutTier)
})
const drawerOpen = ref(false)
const narrow = computed(() => tier.value === 'narrow')

watch(tier, (value) => {
  if (value !== 'narrow')
    drawerOpen.value = false
})

// The drawer closes once a page selection succeeded. A navigation the
// unapplied-edit guard refused never changes the path, so the drawer, the form
// and the route all stay as they were.
watch(
  () => route.path,
  () => {
    drawerOpen.value = false
  },
)

function toggleNav() {
  if (narrow.value) {
    drawerOpen.value = !drawerOpen.value
  }
  else {
    const activeTier = tier.value === 'mid'
      ? 'mid'
      : 'wide'
    ui.setNavExpanded(activeTier, !expanded.value)
  }
}

/** Closing returns focus to the control that opened the drawer. */
function restoreNavFocus(event: Event) {
  event.preventDefault()
  if (toggle.value instanceof HTMLElement)
    toggle.value.focus()
}

/** A tap on the page you are already on is a selection too, and a
 *  duplicated navigation runs no guards, so closing here cannot hide a refused
 *  leave. If an inline cabin was open on that page, toggle it back down. */
function onDrawerClick(event: MouseEvent) {
  const link = (event.target as HTMLElement | null)?.closest('a[href]')
  if (link && link.getAttribute('href') === route.path) {
    drawerOpen.value = false
    if (props.cabinOpen)
      emit('toggleCabin')
  }
}
</script>

<template>
  <DialogRoot :open="narrow && drawerOpen" @update:open="(value: boolean) => (drawerOpen = value)">
    <div class="flex h-full min-h-0 flex-col overflow-hidden substrate text-foreground">
      <header
        class="page-head"
        data-testid="workbench-header"
      >
        <GlobalMenu />

        <!-- Narrow: fixed parent back link, compact subject context, and quiet
             page-owned actions on the right. Navigation lives in the bottom dock. -->
        <div
          v-if="narrow && (contextTitle || contextPage)"
          class="flex min-w-0 flex-1 items-center gap-1"
          data-testid="workbench-context"
        >
          <RouterLink
            v-if="contextBackTo"
            :to="contextBackTo"
            :aria-label="`返回${contextBackLabel}`"
            class="-ml-1 flex size-11 shrink-0 items-center justify-center text-[var(--text-secondary)] hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            data-testid="workbench-back"
          >
            <ChevronLeft class="size-4" />
          </RouterLink>
          <div class="min-w-0 flex-1">
            <h1 class="truncate font-heading text-sm font-semibold leading-tight" :title="contextTitle">{{ contextTitle }}</h1>
            <p v-if="contextPage" class="truncate text-xs leading-tight text-[var(--text-muted)]" :title="contextPage">
              {{ contextPage }}
            </p>
          </div>
          <div v-if="$slots['header-actions']" class="flex shrink-0 items-center gap-1">
            <slot name="header-actions" :tier="tier" />
          </div>
        </div>
        <slot v-else name="header">
          <RouterLink
            to="/worksets"
            class="inline-flex items-center gap-1 px-1.5 py-1 text-xs font-medium text-[var(--text-secondary)] hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            <ChevronLeft class="size-3.5" />
            工作集
          </RouterLink>
        </slot>
      </header>

      <!-- The named container for every layout rule and for the tier this shell
           reports: one measurement source, and no containment on the drawer's
           ancestor. -->
      <div ref="shell" class="@container flex min-h-0 flex-1">
        <!-- Mid/wide: the inline contextual navigation toggles between the 200px
             labelled sidebar and the 48px icon-only rail from inside the nav header. -->
        <nav
          v-if="!narrow"
          id="workbench-nav"
          :aria-label="navTitle"
          class="min-h-0 shrink-0 overflow-y-auto border-r border-border substrate-panel transition-[width] duration-200 ease-out"
          :class="expanded ? 'w-[200px]' : 'w-[48px]'"
          data-testid="workbench-nav"
        >
          <slot
            name="nav"
            :tier="tier"
            :compact="!expanded"
            :can-collapse="true"
            :index-mode="false"
            :toggle-compact="toggleNav"
          />
        </nav>

        <main class="flex min-h-0 min-w-0 flex-1" data-testid="workbench-main">
          <!-- v-show preserves scroll, search, and selection state while toggling the
               inline Control Cabin on narrow viewports. -->
          <div
            v-show="!narrow || !cabinOpen"
            class="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto"
          >
            <slot name="main" :tier="tier" />
          </div>
          <!-- Narrow: inline Control Cabin replaces the modal Sheet drawer. -->
          <div
            v-if="narrow && cabinOpen"
            role="region"
            :aria-label="cabinLabel"
            class="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto substrate"
            data-testid="workbench-cabin-inline"
          >
            <slot name="narrow-detail" />
          </div>
          <!-- Wide tier keeps a non-modal, sibling detail: no focus lock, no
               duplicate mount with the modal carrier. -->
          <aside
            v-if="tier === 'wide' && detailColumn"
            class="hidden w-[380px] shrink-0 overflow-y-auto border-l border-border substrate-panel @[641px]:block"
            aria-label="详情"
            data-testid="workbench-detail-inline"
          >
            <slot name="detail" />
          </aside>
        </main>
      </div>

      <!-- The page's own bottom bar (a selection's actions): it sits above the
           unified narrow thumb dock so selections remain actionable without losing dock access. -->
      <slot name="bottom" :tier="tier" />

      <!-- Narrow unified thumb dock: Index trigger + current context indicator + inline cabin toggle.
           The outer safe area lives on AppShell's main column (DESIGN.md §8). -->
      <footer
        v-if="narrow"
        class="flex min-h-[52px] shrink-0 items-center gap-2 edge-top bg-background px-2.5 py-1.5"
        data-testid="workbench-bottom-dock"
      >
        <button
          ref="toggle"
          type="button"
          :aria-expanded="drawerOpen"
          aria-controls="workbench-nav"
          :aria-label="drawerOpen ? '关闭索引' : '打开导航'"
          data-testid="workbench-nav-toggle"
          class="flex size-10 shrink-0 items-center justify-center border border-[var(--wire-control)] bg-card text-foreground transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11 pointer-coarse:min-w-11"
          @click="toggleNav"
        >
          <Equal class="size-4" aria-hidden="true" />
        </button>

        <button
          type="button"
          :aria-expanded="drawerOpen"
          data-testid="workbench-dock-indicator"
          class="flex min-h-10 min-w-0 flex-1 items-center gap-1.5 px-2 py-1 text-left transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11"
          @click="toggleNav"
        >
          <span
            v-if="dockTag"
            class="shrink-0 font-mono text-2xs uppercase tracking-[var(--track-label)] text-[var(--text-muted)]"
          >
            {{ dockTag }}
          </span>
          <span class="min-w-0 truncate text-xs font-medium text-foreground">
            {{ dockLabel || contextPage || '概览' }}
          </span>
          <span
            v-if="dockCount !== null && dockCount !== undefined"
            class="shrink-0 font-mono text-xs tabular-nums text-[var(--text-muted)]"
          >
            ({{ dockCount }})
          </span>
        </button>

        <button
          v-if="hasCabin"
          type="button"
          :aria-pressed="cabinOpen"
          data-testid="open-cabin"
          class="flex h-10 shrink-0 items-center gap-1.5 border px-3 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:min-h-11"
          :class="cabinOpen
            ? 'border-[var(--wire-strong)] bg-primary text-primary-foreground'
            : 'border-[var(--wire-control)] bg-card text-foreground hover:bg-muted'"
          @click="emit('toggleCabin')"
        >
          <span>{{ cabinLabel }}</span>
          <span
            v-if="cabinBadge > 0"
            class="font-mono text-2xs tabular-nums"
            :class="cabinOpen ? 'text-[var(--invert-fg)]/90' : 'text-[var(--warning-ink)]'"
          >
            {{ cabinBadge }}
          </span>
          <span
            v-if="cabinDirty"
            class="size-1.5 shrink-0 bg-[var(--warning-ink)]"
            :class="cabinOpen && 'outline outline-1 outline-[var(--invert-fg)]'"
            title="有未应用的修改"
          />
        </button>
      </footer>

      <!-- Mid tier: the same detail content in a modal drawer. -->
      <slot v-if="tier === 'mid'" name="detail-modal" />
    </div>

    <!-- Narrow: fullscreen architectural Index triggered from the bottom dock. -->
    <DialogPortal v-if="narrow" disabled>
      <DialogOverlay class="fixed inset-0 z-40 bg-black/40" data-testid="workbench-nav-scrim" />
      <DialogContent
        id="workbench-nav"
        class="fixed inset-0 z-50 flex flex-col bg-background text-foreground"
        data-testid="workbench-nav-drawer"
        @close-auto-focus="restoreNavFocus"
        @click="onDrawerClick"
      >
        <DialogTitle class="sr-only">{{ navTitle }}</DialogTitle>
        <DialogDescription class="sr-only">工作台内的页面入口，一次展示一层</DialogDescription>
        <div class="flex h-12 shrink-0 items-center justify-between border-b border-[var(--wire-fine)] px-5">
          <span class="font-mono text-2xs uppercase tracking-[var(--track-caps)] text-[var(--text-muted)]">
            INDEX
          </span>
          <button
            type="button"
            aria-label="关闭索引"
            data-testid="workbench-nav-close"
            class="-mr-2 flex size-11 items-center justify-center text-[var(--text-secondary)] hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            @click="drawerOpen = false"
          >
            <X class="size-4" aria-hidden="true" />
          </button>
        </div>
        <div class="flex-1 overflow-y-auto px-5 pt-4 pb-[max(2rem,env(safe-area-inset-bottom))]">
          <slot
            name="nav"
            :tier="tier"
            :compact="false"
            :can-collapse="false"
            :index-mode="true"
            :toggle-compact="toggleNav"
            :close-index="() => (drawerOpen = false)"
          />
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

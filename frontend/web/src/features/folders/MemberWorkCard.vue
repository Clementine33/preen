<script setup lang="ts">
import { ArrowUpRight, FolderOpen, HardDrive } from '@lucide/vue'
import { computed, inject, ref } from 'vue'
import { routerKey, RouterLink } from 'vue-router'
import { Button } from '@/components/ui/button'
import { useToast } from '@/composables/use-toast'
import { fmtSize } from '@/features/work-detail/derive'
import { remoteThumb, useCoverSrc } from '@/features/works/use-cover-src'
import { useDesktopAdapter } from '@/lib/desktop/desktop-adapter'
import { useWorkDetail } from '@/queries/works'
import { useLibraryUiStore } from '@/stores/library-ui'

// The work a member directory holds: either inline above its files (conversion
// entry) or as a precision-grid `.plate` card inside the 380px right dossier
// sidebar (overview-files). It answers nothing while the work is loading or
// gone — the file list is the page, this only says what it belongs to.
/** `size`: the bytes of the copy being browsed, summed from its tree by the page. */
const props = withDefaults(
  defineProps<{
    rj: string
    size?: number | null
    path?: string | null
    variant?: 'inline' | 'plate'
  }>(),
  {
    size: null,
    path: null,
    variant: 'inline',
  },
)

const hasRouter = Boolean(inject(routerKey, null))

const libraryUi = useLibraryUiStore()
const adapter = useDesktopAdapter()
const toast = useToast()
const { work } = useWorkDetail(() => props.rj)
const { src: realCover, failed } = useCoverSrc(() =>
  work.value
    ? {
        rj: work.value.rj,
        local: work.value.local_cover,
        remote: remoteThumb(work.value.cover_url),
      }
    : null,
)

/** An R18 work's cover stays hatched while the veil is on, as on the wall. */
const veiled = computed(() => libraryUi.veil && work.value?.nsfw === true)
const cover = computed(() => (veiled.value ? null : realCover.value))
async function openFolder() {
  try {
    await adapter.openFolder!(props.path!)
  }
  catch (e) {
    toast.error(e, '无法打开文件夹')
  }
}
const voiceActors = computed(() => work.value?.voice_actors.map(va => va.name).join(' / ') || '—')
const canOpenFolder = computed(() => Boolean(adapter.openFolder && props.path))
/** The plate keeps the disk path folded away until asked for. */
const showPath = ref(false)
</script>

<template>
  <template v-if="work">
    <div v-if="variant === 'plate'" class="plate" data-testid="member-work-card">
      <div class="strip">
        <span class="strip-name lbl">WORK</span>
        <span class="lbl">{{ rj }}</span>
      </div>

      <div class="cover" :class="[cover ? '' : 'hatch', { veiled }]">
        <img v-if="cover" :src="cover" alt="" loading="lazy" decoding="async" @error="failed(cover)">
      </div>

      <div class="bg-background px-3 py-2.5">
        <div
          class="line-clamp-3 font-heading text-sm font-semibold leading-5 text-foreground [overflow-wrap:anywhere]"
          :title="work.title ?? undefined"
          data-testid="work-title"
        >
          {{ work.title ?? '—' }}
        </div>
      </div>

      <div class="grid grid-cols-2 gap-px bg-[var(--wire-fine)]">
        <div class="min-w-0 bg-background px-3 py-2">
          <span class="lbl lbl-xs block">社团</span>
          <span class="mt-0.5 block truncate text-xs font-medium" :title="work.circle ?? undefined" data-testid="work-circle">
            {{ work.circle ?? '—' }}
          </span>
        </div>
        <div class="min-w-0 bg-background px-3 py-2">
          <span class="lbl lbl-xs block">声优</span>
          <span class="mt-0.5 block text-xs font-medium [overflow-wrap:anywhere]" data-testid="work-voice">
            {{ voiceActors }}
          </span>
        </div>
      </div>

      <div v-if="path && showPath" class="flex items-center gap-2 bg-background px-3 py-2">
        <span class="lbl lbl-xs flex-none">路径</span>
        <span class="min-w-0 flex-1 font-mono text-xs text-[var(--text-secondary)] [overflow-wrap:anywhere]" data-testid="work-path">{{ path }}</span>
        <Button v-if="canOpenFolder" type="button" variant="ghost" size="icon-xs" aria-label="在文件管理器中打开" title="在文件管理器中打开" data-testid="work-path-open" @click="openFolder">
          <FolderOpen />
        </Button>
      </div>

      <div v-if="hasRouter || path" class="flex gap-px bg-[var(--wire-fine)]">
        <RouterLink
          v-if="hasRouter"
          :to="{ name: 'work-detail', params: { rj } }"
          class="flex h-9 flex-1 items-center justify-center gap-1.5 plate-btn text-xs text-[var(--text-secondary)]"
          data-testid="work-detail-link"
        >
          <span>作品详情</span>
          <ArrowUpRight class="size-3.5" aria-hidden="true" />
        </RouterLink>
        <button
          v-if="path"
          type="button"
          class="flex h-9 flex-1 items-center justify-center gap-1.5 plate-btn text-xs text-[var(--text-secondary)]"
          :aria-pressed="showPath"
          data-testid="work-path-toggle"
          @click="showPath = !showPath"
        >
          <HardDrive class="size-3.5" aria-hidden="true" />
          <span>{{ showPath ? '隐藏路径' : '磁盘路径' }}</span>
        </button>
      </div>
    </div>

    <div v-else class="work-card" data-testid="member-work-card">
      <div class="cover" :class="[cover ? '' : 'hatch', { veiled }]">
        <img v-if="cover" :src="cover" alt="" loading="lazy" decoding="async" @error="failed(cover)">
      </div>
      <div class="info">
        <div class="title" data-testid="work-title">{{ work.title ?? '—' }}</div>
        <div class="row">
          <span class="cell"><span class="lbl lbl-xs">社团</span><span data-testid="work-circle">{{ work.circle ?? '—' }}</span></span>
          <span class="cell"><span class="lbl lbl-xs">声优</span><span data-testid="work-voice">{{ voiceActors }}</span></span>
        </div>
        <div v-if="path" class="row"><span class="lbl lbl-xs">路径</span><span class="meta" data-testid="work-path" :title="path">{{ path }}</span><Button v-if="adapter.openFolder" type="button" variant="ghost" size="icon-xs" aria-label="在文件管理器中打开" title="在文件管理器中打开" data-testid="work-path-open" @click="openFolder"><FolderOpen /></Button></div>
        <div v-if="size != null" class="row"><span class="lbl lbl-xs">大小</span><span class="meta" data-testid="work-size">{{ fmtSize(size) }}B</span></div>
      </div>
    </div>
  </template>
</template>

<style scoped>
/* The card sizes to the space it is given, not the viewport: the files page
   sits beside other panes. Wide: cover beside text; narrow: cover on top. */
.work-card {
  container-type: inline-size;
  display: grid; grid-template-columns: clamp(72px, 28%, 160px) 1fr;
  gap: var(--sp-3, 12px); padding: var(--sp-2, 8px) var(--sp-3, 12px);
}
.cover {
  width: 100%; aspect-ratio: var(--cover-ratio); position: relative; overflow: hidden;
  box-shadow: inset 0 0 0 1px var(--wire-fine);
}
.cover img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
/* The veil is a mask, not a missing cover: it stays hatched without the NO COVER label, as on the wall. */
.cover.veiled::before { content: none; }
.info {
  min-width: 0; display: flex; flex-direction: column; justify-content: center; gap: 6px;
  font-size: var(--text-xs); line-height: var(--text-xs--line-height);
}
.lbl { flex: none; }
.title {
  font-weight: 700; font-size: var(--text-xl); line-height: var(--text-xl--line-height);
  display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden;
}
/* Baseline-aligned: the label is a smaller face than its value. The first label
   of every line shares one width, so the values of 社团 / 路径 / 大小 start on one edge. */
.row { display: flex; align-items: baseline; gap: var(--sp-2, 8px); min-width: 0; }
.row > :first-child, .cell:first-child > .lbl { min-width: 3em; }
.row > span:last-child, .row > .meta, .cell > span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* Circle and voice actors share a line: each takes what it needs, both shrink. */
.cell { display: flex; align-items: baseline; gap: var(--sp-2, 8px); min-width: 0; }
.cell + .cell { margin-left: var(--sp-4, 16px); }
.cell > span:last-child { font-weight: 500; }
/* Path and size are reference, not content: smaller, quieter, ellipsised with the full text on hover. */
.meta { font-size: var(--text-xs); color: var(--fg-muted); }
/* Mobile keeps the compact caption sizing and drops the path. */
@media (max-width: 768px) {
  .info { justify-content: flex-start; gap: 2px; }
  .title { font-size: inherit; line-height: inherit; }
  .row:has(> [data-testid="work-path"]) { display: none; }
  /* Too little width for both on one line: circle, then voice actors. */
  .row:has(> .cell) { flex-direction: column; align-items: stretch; gap: 2px; }
  .cell + .cell { margin-left: 0; }
  .cell > .lbl { min-width: 3em; }
}
@container (max-width: 360px) {
  .work-card { grid-template-columns: 1fr; }
}
</style>

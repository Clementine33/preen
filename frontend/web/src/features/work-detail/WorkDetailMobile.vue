<script setup lang="ts">
import type { WorkContentFile, WorkDetail } from '@/lib/api/types'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import GlobalMenu from '@/components/layout/GlobalMenu.vue'
import { useToast } from '@/composables/use-toast'
import BayCrumbs from '@/features/work-detail/BayCrumbs.vue'
import BayFiles from '@/features/work-detail/BayFiles.vue'
import BayTracks from '@/features/work-detail/BayTracks.vue'
import { firstTextFile } from '@/features/work-detail/derive'
import LeafLyrics from '@/features/work-detail/LeafLyrics.vue'
import LeafScript from '@/features/work-detail/LeafScript.vue'
import WorkColophon from '@/features/work-detail/WorkColophon.vue'
import WorkDeck from '@/features/work-detail/WorkDeck.vue'
import PlayerBar from '@/features/works/PlayerBar.vue'
import { useApiClient } from '@/lib/api/client'
import { useLibraryUiStore } from '@/stores/library-ui'
import { usePlayerStore } from '@/stores/player'
import { useWorkDetailStore } from '@/stores/work-detail'

type StageKey = 'plate' | 'listen' | 'read'
type SheetTab = 'tracks' | 'files' | 'info'

const props = defineProps<{
  work: WorkDetail | null | undefined
  rj: string | null
}>()

const emit = defineEmits<{
  back: []
}>()

const store = useWorkDetailStore()
const player = usePlayerStore()
const api = useApiClient()
const libraryUi = useLibraryUiStore()
const toastHost = useToast().host

function stageFromLeaf(leaf: typeof store.leaf): StageKey {
  if (leaf === 'lrc')
    return 'listen'
  if (leaf === 'script')
    return 'read'
  return 'plate'
}

const stage = ref<StageKey>(stageFromLeaf(store.leaf))
const sheetOpen = ref(false)
const sheetTab = ref<SheetTab>('tracks')
const sheetEl = ref<HTMLDialogElement | null>(null)
// The format chips sit above the list; the list takes their jump to the format's first track.
const trackList = ref<InstanceType<typeof BayTracks> | null>(null)
const stageSwitchEl = ref<HTMLElement | null>(null)
const artworkCollapsed = ref(false)
const readGauge = ref('0%')

// jsdom has no showModal, so tests render the same DOM via the plain open attribute.
watch(sheetOpen, (open) => {
  const el = sheetEl.value
  if (!el)
    return
  if (open && !el.open) {
    if (typeof el.showModal === 'function')
      el.showModal()
    else el.setAttribute('open', '')
  }
  else if (!open && el.open) {
    if (typeof el.close === 'function')
      el.close()
    else el.removeAttribute('open')
  }
  // The modal sheet covers the page's toasts; it hosts them while open.
  toastHost.value = open ? el : null
}, { flush: 'post' })

onBeforeUnmount(() => {
  if (toastHost.value === sheetEl.value)
    toastHost.value = null
})

const firstTextRel = computed(() => firstTextFile(store.copy))
const canRead = computed(() => store.activeTxt !== null || firstTextRel.value !== null)
const pairedLrc = computed(() => store.lrcFor(store.track))
const currentTrackObj = computed(() => store.tracks[store.track] ?? null)
const isCurrentTrackPlaying = computed(() =>
  player.rj === store.rj && player.trackKey === currentTrackObj.value?.key && !player.paused,
)

const displayImage = computed<WorkContentFile | null>(() =>
  store.currentFile ?? store.sets[0]?.files[0] ?? null,
)
const veiled = computed(() => libraryUi.veil && !store.unveiled && props.work?.nsfw === true)
const artworkUrl = computed(() => {
  const img = displayImage.value
  if (!img || !store.rj || !store.activeCopy || veiled.value)
    return ''
  return api.workFileUrl({ rj: store.rj, copyId: store.activeCopy.copy_id, relPath: img.rel_path }, img.thumb_v ?? undefined)
})

const stageTabs = computed(() => {
  const out: Array<{ key: StageKey, label: string, live?: boolean }> = [
    { key: 'plate', label: '画册' },
  ]
  if (pairedLrc.value || store.lrcFiles.length > 0) {
    out.push({
      key: 'listen',
      label: '歌词',
      live: Boolean(pairedLrc.value) && isCurrentTrackPlaying.value,
    })
  }
  if (canRead.value)
    out.push({ key: 'read', label: '台本' })
  return out
})

watch(() => store.leaf, (leaf) => {
  if (leaf === 'lrc')
    stage.value = 'listen'
  else if (leaf === 'script')
    stage.value = 'read'
})

watch(() => props.rj, () => {
  closeSheet()
  artworkCollapsed.value = false
  readGauge.value = '0%'
  stage.value = stageFromLeaf(store.leaf)
})

watch(() => store.activeTxt, () => {
  readGauge.value = '0%'
})

function resetLrcMode(): void {
  if (store.lrcMode)
    store.setFmt(store.fmt || store.formats[0] || '')
}

function openStage(target: StageKey): void {
  if (target === 'read') {
    if (store.activeTxt !== null)
      store.setLeaf('script')
    else if (firstTextRel.value !== null)
      store.openScript(firstTextRel.value)
  }
  else if (target === 'listen') {
    store.setLeaf('lrc')
  }
  else {
    store.setLeaf('colophon')
  }
  stage.value = target
}

function closeSheet(): void {
  sheetOpen.value = false
  resetLrcMode()
}

function onSheetClick(event: MouseEvent): void {
  if (event.target === sheetEl.value)
    closeSheet()
}

function openSheet(tab: SheetTab): void {
  if (sheetOpen.value && sheetTab.value === tab) {
    if (tab === 'tracks' && store.lrcMode) {
      resetLrcMode()
      return
    }
    closeSheet()
    return
  }
  if (tab === 'tracks')
    resetLrcMode()
  sheetTab.value = tab
  sheetOpen.value = true
}

function openLrcSheet(): void {
  sheetTab.value = 'tracks'
  sheetOpen.value = true
  store.showLrc()
}

function selectSheetTab(tab: SheetTab): void {
  if (tab === 'tracks')
    resetLrcMode()
  sheetTab.value = tab
}

async function onSheetTracksClick(event: MouseEvent): Promise<void> {
  if (!store.lrcMode || !(event.target as HTMLElement).closest('.trk'))
    return
  await nextTick()
  if (store.leaf === 'lrc') {
    closeSheet()
    stage.value = 'listen'
  }
}

async function onSheetFilesClick(event: MouseEvent): Promise<void> {
  if (!(event.target as HTMLElement).closest('.row:not(.dir)'))
    return
  await nextTick()
  const sel = store.sel
  if (!sel)
    return
  if (store.leaf === 'script' && store.activeTxt === sel) {
    closeSheet()
    stage.value = 'read'
    return
  }
  if (store.sets.some(set => set.files.some(file => file.rel_path === sel))) {
    store.setLeaf('colophon')
    closeSheet()
    stage.value = 'plate'
    // The sheet's opener left with READ, so the browser returns focus to body; keep the place on the stage tab.
    await nextTick()
    if (document.activeElement === document.body)
      stageSwitchEl.value?.querySelector<HTMLElement>('[aria-pressed="true"]')?.focus()
  }
}
</script>

<template>
  <section class="m-detail substrate" aria-label="作品详情">
    <header class="page-head">
      <div class="header-left">
        <GlobalMenu />
        <button class="btn btn-s m-back" type="button" aria-label="BACK" @click="emit('back')">
          <svg viewBox="0 0 10 10" aria-hidden="true" style="transform: scaleX(-1)"><path d="M0 4.5h7.2L4.6 1.9l.7-.7L9.1 5 5.3 8.8l-.7-.7 2.6-2.6H0z" /></svg><span class="word">BACK</span>
        </button>
        <span class="lbl lbl-xs m-rj">{{ rj ?? '—' }}</span>
      </div>

      <div v-if="stageTabs.length > 1" class="header-meta">
        <div ref="stageSwitchEl" class="stage-switch" role="group" aria-label="舞台模式">
          <button
            v-for="item in stageTabs"
            :key="item.key"
            type="button"
            class="stage-tab"
            :aria-pressed="stage === item.key"
            @click="openStage(item.key)"
          >
            <span v-if="item.live" class="m-dot" aria-hidden="true" />
            <span>{{ item.label }}</span>
          </button>
        </div>
      </div>
    </header>

    <main class="m-main">
      <div v-if="stage === 'plate'" class="pane deck-pane">
        <WorkDeck />
      </div>

      <div v-else-if="stage === 'listen'" class="pane lrc-pane">
        <div class="listen-art">
          <div v-if="displayImage && !artworkCollapsed" class="art-frame">
            <button
              type="button"
              class="art-img"
              :aria-label="veiled ? '显示插画' : '全屏查看插画'"
              @click="veiled ? store.unveil() : store.openViewer()"
            >
              <img v-if="artworkUrl" :src="artworkUrl" alt="">
              <span v-else class="m-hatch">SHOW</span>
            </button>
            <button
              v-if="store.idx > 0"
              type="button"
              class="art-step prev"
              aria-label="上一张"
              @click="store.step(-1)"
            >
              ◀
            </button>
            <button
              v-if="store.currentSet && store.idx < store.currentSet.files.length - 1"
              type="button"
              class="art-step next"
              aria-label="下一张"
              @click="store.step(1)"
            >
              ▶
            </button>
          </div>

          <div class="art-bar">
            <button
              v-if="displayImage"
              type="button"
              class="m-mini-btn"
              @click="artworkCollapsed = !artworkCollapsed"
            >
              {{ artworkCollapsed ? '展开画册 ▾' : '收起画册 ▴' }}
            </button>
            <span class="art-track">{{ String(store.track + 1).padStart(2, '0') }} · {{ currentTrackObj?.stem ?? '未选音轨' }}</span>
            <button
              v-if="store.lrcFiles.length > 0"
              type="button"
              class="m-mini-btn"
              @click="openLrcSheet"
            >
              切换 LRC
            </button>
          </div>
        </div>

        <div v-if="pairedLrc" class="lrc-host">
          <LeafLyrics />
        </div>
        <div v-else class="empty-lrc">
          <p>当前音轨未配对歌词</p>
          <button
            v-if="store.lrcFiles.length > 0"
            type="button"
            class="btn btn-s"
            @click="openLrcSheet"
          >
            选择 LRC 文件
          </button>
        </div>
      </div>

      <div v-else class="pane read-pane">
        <div class="subbar">
          <span class="read-name" lang="ja">{{ store.activeTxt?.slice(store.activeTxt.lastIndexOf('/') + 1) ?? '' }}</span>
          <span class="read-gauge">{{ readGauge }}</span>
          <button type="button" class="m-mini-btn" @click="openSheet('files')">
            目录切换
          </button>
        </div>
        <div class="read-host">
          <LeafScript @progress="readGauge = $event" />
        </div>
      </div>
    </main>

    <PlayerBar mobile :current-rj="rj">
      <template #actions>
        <button
          type="button"
          class="m-sheet-btn"
          :aria-pressed="sheetOpen && sheetTab === 'tracks'"
          @click="openSheet('tracks')"
        >
          音轨 {{ store.tracks.length }}
        </button>
        <button
          type="button"
          class="m-sheet-btn"
          :aria-pressed="sheetOpen && sheetTab === 'files'"
          @click="openSheet('files')"
        >
          文件
        </button>
        <button
          type="button"
          class="m-sheet-btn"
          :aria-pressed="sheetOpen && sheetTab === 'info'"
          @click="openSheet('info')"
        >
          信息
        </button>
      </template>
    </PlayerBar>

    <dialog
      ref="sheetEl"
      class="m-sheet substrate"
      aria-label="作品目录与信息"
      @click="onSheetClick"
      @close="closeSheet"
    >
      <div v-if="sheetOpen" class="sheet-shell">
        <div v-if="sheetTab === 'tracks'" class="sheet-pane tracks-pane" @click="onSheetTracksClick">
          <div class="subbar">
            <div class="subbar-scroll" role="group" aria-label="音频格式与 LRC 配对">
              <button
                v-for="format in store.formats"
                :key="format"
                type="button"
                class="m-mini-btn"
                :aria-pressed="!store.lrcMode && store.fmt === format"
                @click="trackList?.pickFmt(format)"
              >
                {{ format }}
              </button>
              <button
                v-if="store.lrcFiles.length > 0"
                type="button"
                class="m-mini-btn"
                :aria-pressed="store.lrcMode"
                @click="store.lrcMode ? resetLrcMode() : store.showLrc()"
              >
                LRC 配对
              </button>
            </div>
            <span v-if="store.lrcMode" class="lrc-hint">音轨 {{ String(store.track + 1).padStart(2, '0') }} 配对</span>
          </div>
          <div class="tracks-body">
            <BayTracks ref="trackList" />
          </div>
        </div>

        <div v-else-if="sheetTab === 'files'" class="sheet-pane files-pane" @click="onSheetFilesClick">
          <BayCrumbs class="files-crumbs" />
          <BayFiles />
        </div>

        <div v-else class="sheet-pane info-pane">
          <WorkColophon />
        </div>

        <div class="sheet-bar">
          <div class="sheet-tabs" role="group" aria-label="抽屉目录">
            <button
              type="button"
              class="sheet-tab"
              :aria-pressed="sheetTab === 'tracks'"
              @click="selectSheetTab('tracks')"
            >
              音轨 {{ store.tracks.length }}
            </button>
            <button
              type="button"
              class="sheet-tab"
              :aria-pressed="sheetTab === 'files'"
              @click="selectSheetTab('files')"
            >
              文件
            </button>
            <button
              type="button"
              class="sheet-tab"
              :aria-pressed="sheetTab === 'info'"
              @click="selectSheetTab('info')"
            >
              信息
            </button>
          </div>
          <button type="button" class="sheet-close" aria-label="关闭抽屉" @click="closeSheet">
            关闭 ×
          </button>
        </div>
      </div>
    </dialog>
  </section>
</template>

<style scoped>
.m-detail {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: 48px minmax(0, 1fr) auto;
  width: 100%;
  height: 100%;
  overflow: hidden;
  font-variant-numeric: tabular-nums;
}

.header-left {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  min-width: 0;
}

.header-meta {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-shrink: 0;
}

.m-back {
  flex-shrink: 0;
}

.m-rj {
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.stage-switch {
  display: inline-flex;
  border: 1px solid var(--wire-control);
  flex-shrink: 0;
}

.stage-tab {
  min-height: 28px;
  padding: 0 var(--sp-3);
  border: 0;
  background: var(--bg-canvas);
  color: var(--fg-muted);
  font-size: var(--text-xs);
  display: inline-flex;
  align-items: center;
  gap: var(--sp-1);
  cursor: pointer;
}

.stage-tab + .stage-tab {
  border-left: 1px solid var(--wire-fine);
}

.stage-tab[aria-pressed='true'] {
  background: var(--invert-bg);
  color: var(--invert-fg);
  font-weight: 700;
}

.m-dot {
  width: 6px;
  height: 6px;
  background: var(--now);
  flex-shrink: 0;
}

.m-main {
  min-height: 0;
  min-width: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.pane {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.deck-pane {
  padding: var(--sp-3) var(--sp-4);
}

.deck-pane :deep(.deck) {
  height: 100%;
  min-height: 0;
}

.deck-pane :deep(.slot) {
  flex: 1;
  height: auto;
  min-height: 0;
  margin: var(--sp-2) 0;
}

.listen-art {
  display: flex;
  flex-direction: column;
  border-bottom: 1px solid var(--wire-fine);
  background: var(--bg-panel);
  flex-shrink: 0;
}

.art-frame {
  position: relative;
  height: clamp(192px, 26dvh, 240px);
  padding: var(--sp-1) var(--sp-6);
  background: var(--bg-canvas);
  border-bottom: 1px solid var(--wire-fine);
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  place-items: center;
  overflow: hidden;
}

.art-img {
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  padding: 0;
  border: 0;
  background: transparent;
  overflow: hidden;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.art-img:focus-visible {
  outline: 1px solid var(--wire-strong);
  outline-offset: -1px;
}

.art-img img {
  width: auto;
  height: auto;
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  display: block;
}

.m-hatch {
  width: 100%;
  height: 100%;
  display: grid;
  place-items: center;
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  letter-spacing: var(--track-caps);
  color: var(--fg-muted);
  background: linear-gradient(-45deg, transparent calc(50% - 0.5px), var(--wire-mid) calc(50% - 0.5px) calc(50% + 0.5px), transparent calc(50% + 0.5px)) 0 0 / 8px 8px;
}

.art-step {
  position: absolute;
  top: 50%;
  transform: translateY(-50%);
  width: 28px;
  height: 44px;
  border: 1px solid var(--wire-mid);
  background: var(--bg-panel);
  color: var(--fg-base);
  font-size: var(--text-xs);
  cursor: pointer;
}

.art-step.prev {
  left: var(--sp-1);
}

.art-step.next {
  right: var(--sp-1);
}

.art-bar {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  padding: var(--sp-1) var(--sp-3);
  min-height: 36px;
}

.art-track {
  flex: 1;
  min-width: 0;
  font-size: var(--text-xs);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.m-mini-btn {
  min-height: 28px;
  padding: 0 var(--sp-2);
  border: 1px solid var(--wire-control);
  background: var(--bg-canvas);
  color: var(--fg-base);
  font-size: var(--text-xs);
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
}

.m-mini-btn[aria-pressed='true'] {
  background: var(--invert-bg);
  color: var(--invert-fg);
  border-color: var(--invert-bg);
  font-weight: 700;
}

.lrc-host,
.read-host,
.tracks-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.lrc-pane :deep(.lrc) {
  padding: var(--sp-2) var(--sp-3) 60cqh var(--sp-4);
}

.empty-lrc {
  flex: 1;
  padding: var(--sp-5);
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--sp-3);
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.subbar {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  min-height: 40px;
  padding: var(--sp-1) var(--sp-3);
  border-bottom: 1px solid var(--wire-fine);
  background: var(--bg-panel);
  flex-shrink: 0;
}

.subbar-scroll {
  display: flex;
  align-items: center;
  gap: var(--sp-1);
  overflow-x: auto;
  scrollbar-width: none;
  flex: 1;
  min-width: 0;
}

.subbar-scroll::-webkit-scrollbar {
  display: none;
}

.lrc-hint {
  font-size: var(--text-xs);
  color: var(--fg-muted);
  white-space: nowrap;
  flex-shrink: 0;
}

.read-name {
  flex: 1;
  min-width: 0;
  font-size: var(--text-xs);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.read-gauge {
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  flex-shrink: 0;
}

.m-sheet-btn {
  min-height: 28px;
  padding: 0 var(--sp-2);
  border: 1px solid var(--wire-control);
  background: var(--bg-canvas);
  color: var(--fg-base);
  font-size: var(--text-xs);
  white-space: nowrap;
  cursor: pointer;
}

.m-sheet-btn[aria-pressed='true'] {
  background: var(--invert-bg);
  color: var(--invert-fg);
  border-color: var(--invert-bg);
  font-weight: 700;
}

/* Thumb-reachable native modal <dialog> sheet */
dialog.m-sheet {
  position: fixed;
  inset: auto 0 0 0;
  margin: 0;
  padding: 0;
  width: 100%;
  max-width: 100%;
  height: clamp(320px, 56dvh, 460px);
  max-height: 62dvh;
  border: 0;
  border-top: 2px solid var(--wire-strong);
  color: var(--fg-base);
  display: none;
  overflow: hidden;
}

dialog.m-sheet[open] {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
}

dialog.m-sheet::backdrop {
  background: color-mix(in srgb, var(--bg-canvas) 75%, transparent);
}

.sheet-shell {
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr) auto;
  overflow: hidden;
}

.sheet-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  min-height: 48px;
  padding: var(--sp-1) var(--sp-3) calc(var(--sp-1) + env(safe-area-inset-bottom, 0px));
  border-top: 1px solid var(--wire-mid);
  background: var(--bg-panel);
}

.sheet-tabs {
  display: inline-flex;
  gap: var(--sp-1);
}

.sheet-tab,
.sheet-close {
  min-height: 36px;
  padding: 0 var(--sp-3);
  border: 1px solid var(--wire-control);
  background: var(--bg-canvas);
  color: var(--fg-base);
  font-size: var(--text-xs);
  white-space: nowrap;
  cursor: pointer;
}

.sheet-tab[aria-pressed='true'] {
  background: var(--invert-bg);
  color: var(--invert-fg);
  border-color: var(--invert-bg);
  font-weight: 700;
}

.sheet-pane {
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.tracks-pane :deep(.list) {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.tracks-pane :deep(.trk) {
  grid-template-columns: 28px minmax(0, 1fr) 48px;
  min-height: 44px;
  height: auto;
  padding: var(--sp-1) var(--sp-4);
}

.tracks-pane :deep(.trk .meter) {
  display: none;
}

.files-crumbs {
  flex-shrink: 0;
  padding: var(--sp-2) var(--sp-4);
  border-bottom: 1px solid var(--wire-fine);
}

.files-pane :deep(.files) {
  flex: 1;
}

.files-pane :deep(.list-head),
.files-pane :deep(.row) {
  grid-template-columns: 14px 18px minmax(0, 1fr) 64px;
}

.files-pane :deep(.row) {
  min-height: 44px;
  height: auto;
  padding-top: var(--sp-1);
  padding-bottom: var(--sp-1);
}

.files-pane :deep(.list-head .lbl:nth-child(4)),
.files-pane :deep(.row .info) {
  display: none;
}

.info-pane {
  overflow-y: auto;
}

.info-pane :deep(.colo) {
  padding: var(--sp-4) var(--sp-4) var(--sp-6);
}

.info-pane :deep(.rating) {
  gap: 3px;
}

.info-pane :deep(.rating i) {
  width: 12px;
  height: 12px;
}

@media (max-width: 520px) {
  .m-back .word {
    display: none;
  }
}

@media (max-width: 360px) {
  .page-head {
    gap: var(--sp-1);
  }

  .header-left {
    gap: var(--sp-1);
  }

  .m-rj {
    font-size: var(--text-2xs);
    line-height: var(--text-2xs--line-height);
  }

  .stage-tab {
    padding: 0 var(--sp-2);
  }

  .m-sheet-btn {
    padding: 0 var(--sp-1);
  }

  .sheet-tab,
  .sheet-close {
    padding: 0 var(--sp-2);
  }
}
</style>

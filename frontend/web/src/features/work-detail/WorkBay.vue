<script setup lang="ts">
import { computed, ref } from 'vue'
import BayCrumbs from '@/features/work-detail/BayCrumbs.vue'
import BayFiles from '@/features/work-detail/BayFiles.vue'
import BayTracks from '@/features/work-detail/BayTracks.vue'
import { dirCounts, fileCount, fmtLong } from '@/features/work-detail/derive'
import { useWorkDetailStore } from '@/stores/work-detail'

// The bay (v3): one file chamber, two dockings. Bottom = a lifting drawer
// (32px tab strip; a tab click lifts, the open tab's click closes). Right =
// a pinned column beside a stage re-stacked deck-over-leaf. Both dockings
// are the same two tabs: the track list and the OpenList browser. Each tab
// brings its own control to the bar: TRACKS its chips (MP3 / WAV / LRC, one
// level: LRC swaps the list for lyric files), FILES its path. A bottom drawer
// keeps it in its one-line bar; the pinned column, narrower, wraps it onto a
// line of its own under the tabs. The stats close the bar, by the pin.

const store = useWorkDetailStore()
// A chip is shown only on the TRACKS tab, so the list is mounted to take the jump.
const trackList = ref<InstanceType<typeof BayTracks> | null>(null)

const trackCount = computed(() => store.tracks.length)
const fileTotal = computed(() => (store.copy
  ? fileCount(store.copy)
  : 0))

/** `8 TRACKS · 2H45M · ♪15 ▢31 ¶9 ▶2`: the work at a glance (hidden pinned/mobile); ▶ only when it ships videos. */
const summary = computed(() => {
  const counts = store.copy
    ? dirCounts(store.copy)
    : { aud: 0, img: 0, txt: 0, vid: 0 }
  const browsed = store.tracks.filter(track => track.files[store.fmt])
  const total = browsed.reduce((sum, track) => sum + (track.files[store.fmt]?.duration_sec ?? 0), 0)
  const vid = counts.vid
    ? ` ▶${counts.vid}`
    : ''
  return `${trackCount.value} TRACKS · ${total > 0
    ? fmtLong(total)
    : '—'} · ♪${counts.aud} ▢${counts.img} ¶${counts.txt}${vid}`
})

function pin(): void {
  store.setDock(store.dock === 'right'
    ? 'bottom'
    : 'right')
}
</script>

<template>
  <aside class="bay substrate-panel" :class="{ open: store.bayOpen }" aria-label="File bay">
    <div class="bay-tabs">
      <button
        class="tab" type="button" :aria-pressed="store.tab === 'tracks' && (store.bayOpen || store.dock === 'right')"
        @click="store.openBayTab('tracks')"
      ><span class="lbl lbl-xs">TRACKS</span><span class="lbl lbl-xs">{{ trackCount }}</span></button>
      <button
        class="tab" type="button" :aria-pressed="store.tab === 'files' && (store.bayOpen || store.dock === 'right')"
        @click="store.openBayTab('files')"
      ><span class="lbl lbl-xs">FILES</span><span class="lbl lbl-xs">{{ fileTotal }}</span></button>
      <span v-show="store.tab === 'tracks'" class="sub chips">
        <button
          v-for="format in store.formats" :key="format" class="chip chip-s" type="button"
          :aria-pressed="!store.lrcMode && store.fmt === format" @click="trackList?.pickFmt(format)"
        >{{ format }}</button>
        <button
          v-if="store.lrcFiles.length" class="chip chip-s" type="button" :aria-pressed="store.lrcMode" title="歌词文件：选择当前音轨的 LRC / VTT / SRT"
          @click="store.showLrc()"
        >LRC</button>
      </span>
      <BayCrumbs v-show="store.tab === 'files'" class="sub" />
      <span class="grow" />
      <span class="bay-sum lbl">{{ summary }}</span>
      <button
        class="btn btn-s pin" type="button" :title="store.dock === 'right' ? '停靠底部' : '钉在右侧'"
        @click="pin"
      >{{ store.dock === 'right' ? 'DOCK' : 'PIN' }}</button>
      <!-- A phone has no Esc and no pin: the open drawer says how to put it away. -->
      <button v-if="store.bayOpen && store.dock === 'bottom'" class="btn btn-s shut" type="button" @click="store.closeBay()">CLOSE</button>
    </div>
    <div class="bay-body">
      <div class="bay-inner">
        <BayTracks v-if="store.tab === 'tracks'" ref="trackList" />
        <BayFiles v-else />
      </div>
    </div>
  </aside>
</template>

<style scoped>
.bay { display: flex; flex-direction: column; min-height: 0; min-width: 0; position: relative; }
[data-dock='bottom'] .bay { border-top: 1px solid var(--wire-mid); }
[data-dock='right'] .bay { border-left: 1px solid var(--wire-mid); }

.bay-tabs { height: 32px; display: flex; align-items: center; gap: var(--sp-1); padding: 0 var(--sp-6) 0 var(--sp-4); flex-shrink: 0; }
[data-dock='right'] .bay-tabs { padding: 0 var(--sp-4); border-bottom: 1px solid var(--wire-fine); }

/* One wiping layer carries both the hover tint and the open tab's inversion: an
   inversion painted on the tab itself sat under the hover wipe, so hovering the
   open tab to close it flipped it dark before it closed. Now the fill only
   changes colour under the pointer and wipes out when the drawer shuts. */
.tab { position: relative; isolation: isolate; height: 20px; padding: 0 var(--sp-3); white-space: nowrap; color: var(--fg-muted); display: inline-flex; align-items: center; gap: var(--sp-2); background: none; border: none; cursor: pointer; transition: color var(--dur-out) var(--ease-out); }
.tab::before { content: ''; position: absolute; inset: 0; z-index: -1; background: var(--bg-subtle); clip-path: inset(0 100% 0 0); transition: clip-path var(--dur-out) var(--ease-out), background-color var(--dur-out) var(--ease-out); }
@media (hover: hover) and (pointer: fine) {
  .tab:hover::before { clip-path: inset(0 0 0 0); transition: clip-path var(--dur-in) var(--ease-out), background-color var(--dur-out) var(--ease-out); }
}
.tab .lbl { color: inherit; }
.tab[aria-pressed='true'] { color: var(--invert-fg); font-weight: 700; transition: color var(--dur-in) var(--ease-out); }
.tab[aria-pressed='true']::before { background: var(--invert-bg); clip-path: inset(0 0 0 0); transition: clip-path var(--dur-in) var(--ease-out), background-color var(--dur-in) var(--ease-out); }

.bay-sum { margin: 0 var(--sp-3) 0 var(--sp-2); flex: 0 100 auto; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
[data-dock='right'] .bay-sum { display: none; }
.bay-tabs .grow { flex: 1; }

.bay-body { max-height: 0; overflow: hidden; transition: max-height 220ms var(--ease-out); min-height: 0; display: flex; flex-direction: column; }
.bay-inner { min-height: 0; display: flex; flex-direction: column; }
[data-dock='bottom'] .bay.open .bay-body { max-height: min(300px, 38vh); }
[data-dock='bottom'] .bay-inner { height: min(300px, 38vh); }
[data-dock='right'] .bay-body { max-height: none; flex: 1; }

/* Every control of the bar sits on one centre line: tab, chip, crumb, button. A tab's
   own control (`.sub`: the chips, the path) belongs to that tab, so a wire separates
   it from the two tabs; a long path scrolls inside it before the stats give way.
   Pinned, it wraps to a full-width line below, one height for either tab. */
.sub { flex: 0 1 auto; min-width: 0; margin-left: var(--sp-2); padding-left: var(--sp-3); border-left: 1px solid var(--wire-fine); }
.chips { display: inline-flex; gap: var(--sp-1); }
.chips .chip-s { height: 20px; padding: 0 var(--sp-2); }
[data-dock='right'] .bay-tabs { flex-wrap: wrap; height: auto; padding-top: 4px; }
[data-dock='right'] .bay-tabs > :not(.sub) { margin-bottom: 4px; }
[data-dock='right'] .sub { order: 1; flex: 0 0 calc(100% + 2 * var(--sp-4)); height: 35px; margin: 0 calc(-1 * var(--sp-4)); padding: 0 var(--sp-4); border-left: none; border-top: 1px solid var(--wire-fine); align-items: center; }
[data-dock='right'] .chips .chip-s { height: 18px; }
[data-dock='right'] .bay-inner { height: 100%; }

@media (min-width: 769px) {
  .shut { display: none; }
}
/* dvh, as the shell is: 60vh of the large viewport outgrew a phone's visible page and left the stage no height. */
@media (max-width: 768px) {
  .bay-tabs { padding: 0 var(--sp-4); }
  .pin, .bay-sum { display: none; }
  [data-dock='bottom'] .bay-inner { height: 50dvh; }
  [data-dock='bottom'] .bay.open .bay-body { max-height: 50dvh; }
}
</style>

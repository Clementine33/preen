<script setup lang="ts">
import type { LrcLine } from '@/features/work-detail/derive'
import { computed, ref, watch } from 'vue'
import { useReducedMotion } from '@/composables/use-motion'
import { useTimedLyrics } from '@/composables/use-timed-lyrics'
import { fmtT } from '@/features/work-detail/derive'
import { usePlayerStore } from '@/stores/player'
import { useWorkDetailStore } from '@/stores/work-detail'

// LISTEN (v3): the paired lyric, starting right under the strip, the current
// line inverted with its ■ marker and scrolled to 38% of the pane,
// past lines dimmed, sound-effect lines smaller. Clicking a line seeks the
// playing track.

const store = useWorkDetailStore()
const player = usePlayerStore()
const reducedMotion = useReducedMotion()

const lrcRel = computed(() => store.lrcFor(store.track))
const source = computed(() => {
  const copyId = store.activeCopy?.copy_id
  return store.rj && copyId && lrcRel.value
    ? { rj: store.rj, copyId, relPath: lrcRel.value }
    : null
})
const { lines, status, nowIndex: clockIndex } = useTimedLyrics(source, () => player.elapsed)
const bodyEl = ref<HTMLElement | null>(null)
const currentTrack = computed(() => player.rj === store.rj && player.trackKey === store.tracks[store.track]?.key)
const nowIndex = computed(() => (currentTrack.value
  ? clockIndex.value
  : -1))

function sync(jump: boolean): void {
  const body = bodyEl.value
  const now = body?.querySelector<HTMLElement>('.lrc-line.now')
  if (!body || !now)
    return
  body.scrollTo({
    top: now.offsetTop - body.clientHeight * 0.38,
    behavior: jump || reducedMotion.value
      ? 'auto'
      : 'smooth',
  })
}
watch([lines, nowIndex], (_, previous) => sync(previous[0] !== lines.value), { flush: 'post' })

function seek(line: LrcLine): void {
  if (currentTrack.value)
    player.seek(line.time)
}

const lineTime = (line: LrcLine): string => fmtT(line.time)
</script>

<template>
  <div ref="bodyEl" class="lrc-scroll">
    <p v-if="status" role="status">{{ status }}</p>
    <div class="lrc" lang="ja">
      <button
        v-for="(line, i) in lines" :key="`${i}-${line.time}`" class="lrc-line" type="button"
        :disabled="!currentTrack" :class="{ now: i === nowIndex, past: currentTrack && i !== nowIndex && player.elapsed >= (line.endTime ?? line.time), sfx: line.sfx }" @click="seek(line)"
      >
        <span class="t">{{ lineTime(line) }}</span>
        <span>{{ line.text }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
/* The bottom padding lets the last line scroll up to 38%; in cqh, as a plain % follows the pane's width. */
.lrc-scroll { container-type: size; height: 100%; overflow-y: auto; }
.lrc { padding: var(--sp-2) var(--sp-2) 60cqh; display: flex; flex-direction: column; gap: 2px; }
.lrc-line { display: grid; grid-template-columns: 44px 1fr; gap: var(--sp-3); padding: 6px var(--sp-2); font-size: var(--text-sm); line-height: 22px; color: var(--fg-meta); transition: color var(--dur-out) linear; position: relative; background: none; border: none; cursor: pointer; text-align: left; font-family: inherit; white-space: pre-line; }
.lrc-line:disabled { cursor: default; }
.lrc-scroll > p { padding: var(--sp-3); color: var(--fg-meta); }
.lrc-line .t { font-family: var(--font-mono); font-size: var(--text-2xs); letter-spacing: var(--track-data); position: relative; top: 1px; /* optical: centres the digits on the CJK glyphs of the same 22px line */ }
.lrc-line.past { color: var(--fg-muted); }
.lrc-line.now { background: var(--invert-bg); color: var(--invert-fg); font-weight: 700; }
.lrc-line.now::before { content: ''; position: absolute; left: -14px; top: 14px; width: 6px; height: 6px; background: var(--invert-bg); }
.lrc-line.sfx { font-size: var(--text-xs); }

@media (max-width: 768px) {
  .lrc-scroll { container-type: normal; } /* as tall as its lines here; size containment would collapse it */
  .lrc { padding: var(--sp-2) var(--sp-2) var(--sp-4); }
}
</style>

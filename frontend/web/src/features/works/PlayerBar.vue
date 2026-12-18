<script lang="ts">
const activeBars = new Set<HTMLElement>()

function syncPlayerBarHeight(): void {
  let height = 0
  for (const el of activeBars)
    height = Math.max(height, Math.ceil(el.getBoundingClientRect().height))
  if (height > 0)
    document.documentElement.style.setProperty('--player-bar-h', `${height}px`)
  else document.documentElement.style.removeProperty('--player-bar-h')
}
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useLyricsWindow } from '@/composables/use-lyrics-window'
import { useMediaQuery, WALL_MOBILE_QUERY } from '@/composables/use-media-query'
import { usePlayerStore } from '@/stores/player'
import {
  NEXT_ICON,
  PAUSE_ICON,
  PLAY_ICON,
  PREV_ICON,
  SKIP_BACK_CHEVRONS,
  SKIP_FWD_CHEVRONS,
} from './player-icons'

// Desktop renders a 44px bottom rail: a full-width top-edge laser track
// (double-bar edge with an inward 11px desktop scrub hit zone so list rows and
// bay tabs above never misfire; tablet touch widens to a 60px bar with a 22px
// scrub zone and 44px+ buttons). Below WALL_MOBILE_QUERY (or when `mobile` is
// forced), the bar switches to a unified 3-tier mobile layout: track identity +
// optional page `#actions`, shielded internal scrub bar, and a 5-cell plate.

const props = defineProps<{
  /** Force the mobile 3-tier layout (for tests or hosts already gated on WALL_MOBILE_QUERY). */
  mobile?: boolean
  /** When rendered on a work detail page, suppress the redundant RJ link for the active work. */
  currentRj?: string | null
}>()

const barEl = ref<HTMLElement | null>(null)
watch(barEl, (el, _prev, onCleanup) => {
  if (!el)
    return
  activeBars.add(el)
  syncPlayerBarHeight()
  const observer = typeof ResizeObserver === 'function'
    ? new ResizeObserver(() => syncPlayerBarHeight())
    : null
  observer?.observe(el)
  onCleanup(() => {
    observer?.disconnect()
    activeBars.delete(el)
    syncPlayerBarHeight()
  })
}, { flush: 'post' })

const player = usePlayerStore()
const lyrics = useLyricsWindow()
const mediaMobile = useMediaQuery(WALL_MOBILE_QUERY)
const isMobile = computed(() => props.mobile || mediaMobile.value)
const showWorkLink = computed(() => Boolean(player.rj) && player.rj !== (props.currentRj ?? null))

const active = computed(() => player.rj !== null)
const playingTitle = computed(() => (active.value
  ? `${player.title}`
  : ''))

function mmss(raw: number): string {
  const seconds = Number.isFinite(raw)
    ? Math.max(0, Math.floor(raw))
    : 0
  const m = Math.floor(seconds / 60)
  const s = seconds % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}

const hoverRatio = ref<number | null>(null)
const stepBadge = ref<string | null>(null)
let badgeTimer: number | null = null

function stopBadgeTimer(): void {
  if (badgeTimer !== null)
    window.clearTimeout(badgeTimer)
}

onBeforeUnmount(stopBadgeTimer)

const elapsed = computed(() => (active.value
  ? mmss(player.elapsed)
  : '--:--'))
const seekable = computed(() => active.value && player.duration !== null)
const total = computed(() => {
  if (!seekable.value || player.duration === null)
    return '—'
  if (player.showRemaining)
    return `-${mmss(Math.max(0, player.duration - player.elapsed))}`
  return mmss(player.duration)
})
const trackIndexLabel = computed(() => {
  if (!active.value || player.queue.length === 0)
    return ''
  const width = Math.max(2, String(player.queue.length).length)
  return `${String(player.trackIndex + 1).padStart(width, '0')}/${String(player.queue.length).padStart(width, '0')}`
})
const progress = computed(() =>
  active.value && player.duration
    ? `${Math.min(100, Math.max(0, (player.elapsed / player.duration) * 100))}%`
    : '0%',
)

function onSeek(event: Event): void {
  player.seek(Number((event.target as HTMLInputElement).value))
}

function stepBy(delta: number): void {
  player.seekBy(delta)
  stepBadge.value = delta >= 0
    ? `+${delta}s`
    : `${delta}s`
  stopBadgeTimer()
  badgeTimer = window.setTimeout(() => {
    badgeTimer = null
    stepBadge.value = null
  }, 1500)
}

function onLaserMove(event: PointerEvent): void {
  if (event.pointerType === 'touch')
    return
  if (!seekable.value || !player.duration) {
    hoverRatio.value = null
    return
  }
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  if (rect.width <= 0)
    return
  hoverRatio.value = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
}

function onLaserLeave(): void {
  hoverRatio.value = null
}

const hoverTime = computed(() => {
  if (hoverRatio.value === null || !player.duration)
    return ''
  return mmss(hoverRatio.value * player.duration)
})
const hoverLeft = computed(() => {
  if (hoverRatio.value === null)
    return '0%'
  // Half the width of a six-character time: the centred tooltip stays on screen.
  return `clamp(26px, ${hoverRatio.value * 100}%, calc(100% - 26px))`
})

function onVolume(event: Event): void {
  player.setVolume(Number((event.target as HTMLInputElement).value))
}
const silent = computed(() => player.muted || player.volume === 0)
const volumeFill = computed(() => `${(silent.value ? 0 : player.volume) * 100}%`)

const LYRICS_ICON = 'M0 1h10v1H0zM0 4.5h7v1H0zM0 8h10v1H0z'
const SPEAKER_ICON = 'M0 3.5h2.2L5 1v8L2.2 6.5H0z'
const WAVES_ICON = 'M6.3 3.6h1v2.8h-1zM8.3 2.2h1v5.6h-1z'
const MUTED_ICON = 'M6 3.7l.7-.7L8 4.3 9.3 3l.7.7L8.7 5 10 6.3l-.7.7L8 5.7 6.7 7 6 6.3 7.3 5z'
</script>

<template>
  <footer
    v-if="isMobile"
    ref="barEl"
    class="baseline baseline-mobile substrate-panel edge-top"
    :class="{ paused: player.paused || !active, hovering: hoverRatio !== null && seekable }"
  >
    <div class="bl-m-top">
      <div class="bl-left">
        <span class="bl-dot" aria-hidden="true" />
        <RouterLink
          v-if="showWorkLink && player.rj"
          class="bl-rj"
          :to="`/works/${player.rj}`"
          :title="`打开 ${player.rj}`"
        >
          {{ player.rj }}
        </RouterLink>
        <span v-if="trackIndexLabel" class="bl-count">{{ trackIndexLabel }}</span>
        <span class="bl-title" :title="playingTitle">{{ playingTitle }}</span>
        <span v-if="stepBadge" class="bl-step-badge" role="status">{{ stepBadge }}</span>
      </div>
      <div v-if="$slots.actions" class="bl-m-actions">
        <slot name="actions" />
      </div>
    </div>

    <div class="bl-m-scrub">
      <span class="bl-m-clock t pos">{{ elapsed }}</span>
      <div
        class="bl-scrub bl-m-scrub-wrap"
        @pointermove="onLaserMove"
        @pointerleave="onLaserLeave"
      >
        <div class="bl-m-rail" aria-hidden="true">
          <span class="bl-m-fill" :style="{ width: progress }" />
        </div>
        <div
          v-if="hoverRatio !== null && seekable"
          class="bl-tip"
          :style="{ left: hoverLeft }"
          aria-hidden="true"
        >
          {{ hoverTime }}
        </div>
        <input
          class="bl-seek bl-m-range"
          type="range"
          aria-label="Seek"
          min="0"
          step="any"
          :max="player.duration ?? 0"
          :value="player.elapsed"
          :disabled="!seekable"
          @input="onSeek"
        >
      </div>
      <button
        type="button"
        class="bl-m-clock t total"
        :title="player.showRemaining ? 'Switch to total duration' : 'Switch to remaining time'"
        :disabled="!seekable"
        @click="player.showRemaining = !player.showRemaining"
      >
        {{ total }}
      </button>
    </div>

    <div class="bl-plate bl-m-plate" role="group" aria-label="Playback and seek">
      <button
        class="bl-cell bl-m-icon-cell"
        type="button"
        aria-label="Previous track"
        title="Previous track (,)"
        :disabled="!player.hasPrev"
        @click="player.step(-1)"
      >
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="PREV_ICON" /></svg>
      </button>
      <button
        class="bl-cell bl-m-step-cell"
        type="button"
        aria-label="Rewind 10 seconds"
        title="Rewind 10 seconds (Shift+←)"
        :disabled="!active"
        @click="stepBy(-10)"
      >
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="SKIP_BACK_CHEVRONS" /></svg>
        <span>10</span>
      </button>
      <button
        class="bl-cell bl-play-cell bl-m-play-cell"
        type="button"
        :aria-label="player.paused ? 'Resume' : 'Pause'"
        :title="player.paused ? 'Resume (Space)' : 'Pause (Space)'"
        :disabled="!active"
        @click="player.togglePause()"
      >
        <svg viewBox="0 0 10 10" aria-hidden="true">
          <path :d="player.paused ? PLAY_ICON : PAUSE_ICON" />
        </svg>
      </button>
      <button
        class="bl-cell bl-m-step-cell"
        type="button"
        aria-label="Forward 10 seconds"
        title="Forward 10 seconds (Shift+→)"
        :disabled="!active"
        @click="stepBy(10)"
      >
        <span>10</span>
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="SKIP_FWD_CHEVRONS" /></svg>
      </button>
      <button
        class="bl-cell bl-m-icon-cell"
        type="button"
        aria-label="Next track"
        title="Next track (.)"
        :disabled="!player.hasNext"
        @click="player.step(1)"
      >
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="NEXT_ICON" /></svg>
      </button>
    </div>
  </footer>

  <footer
    v-else
    ref="barEl"
    class="baseline substrate-panel"
    :class="{ paused: player.paused || !active, hovering: hoverRatio !== null && seekable }"
  >
    <div
      class="bl-scrub"
      @pointermove="onLaserMove"
      @pointerleave="onLaserLeave"
    >
      <div class="bl-ticks" aria-hidden="true">
        <span style="left: 25%" />
        <span style="left: 50%" />
        <span style="left: 75%" />
      </div>
      <i class="bl-laser" :style="{ width: progress }" aria-hidden="true" />
      <div
        v-if="hoverRatio !== null && seekable"
        class="bl-tip"
        :style="{ left: hoverLeft }"
        aria-hidden="true"
      >
        {{ hoverTime }}
      </div>
      <input
        class="bl-seek"
        type="range"
        aria-label="Seek"
        min="0"
        step="any"
        :max="player.duration ?? 0"
        :value="player.elapsed"
        :disabled="!seekable"
        @input="onSeek"
      >
    </div>

    <div class="bl-left">
      <span class="bl-dot" aria-hidden="true" />
      <RouterLink
        v-if="player.rj"
        class="bl-rj"
        :to="`/works/${player.rj}`"
        :title="`打开 ${player.rj}`"
      >
        {{ player.rj }}
      </RouterLink>
      <span v-if="trackIndexLabel" class="bl-count">{{ trackIndexLabel }}</span>
      <span class="bl-title" :title="playingTitle">{{ playingTitle }}</span>
      <span v-if="stepBadge" class="bl-step-badge" role="status">{{ stepBadge }}</span>
    </div>

    <div class="bl-transport">
      <div class="bl-clock">
        <span class="t pos">{{ elapsed }}</span>
        <span class="bl-slash" aria-hidden="true">/</span>
        <button
          class="t total"
          type="button"
          :title="player.showRemaining ? 'Switch to total duration' : 'Switch to remaining time'"
          :disabled="!seekable"
          @click="player.showRemaining = !player.showRemaining"
        >
          {{ total }}
        </button>
      </div>

      <div class="bl-modules">
        <div class="bl-plate" role="group" aria-label="Track navigation">
          <button
            class="bl-cell bl-icon-cell"
            type="button"
            aria-label="Previous track"
            title="Previous track (,)"
            :disabled="!player.hasPrev"
            @click="player.step(-1)"
          >
            <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="PREV_ICON" /></svg>
          </button>
          <button
            class="bl-cell bl-icon-cell"
            type="button"
            aria-label="Next track"
            title="Next track (.)"
            :disabled="!player.hasNext"
            @click="player.step(1)"
          >
            <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="NEXT_ICON" /></svg>
          </button>
        </div>

        <div class="bl-plate" role="group" aria-label="Playback and seek">
          <button
            class="bl-cell bl-step-cell"
            type="button"
            aria-label="Rewind 10 seconds"
            title="Rewind 10 seconds (Shift+←)"
            :disabled="!active"
            @click="stepBy(-10)"
          >
            <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="SKIP_BACK_CHEVRONS" /></svg>
            <span>10</span>
          </button>

          <button
            class="bl-cell bl-play-cell"
            type="button"
            :aria-label="player.paused ? 'Resume' : 'Pause'"
            :title="player.paused ? 'Resume (Space)' : 'Pause (Space)'"
            :disabled="!active"
            @click="player.togglePause()"
          >
            <svg viewBox="0 0 10 10" aria-hidden="true">
              <path :d="player.paused ? PLAY_ICON : PAUSE_ICON" />
            </svg>
          </button>

          <button
            class="bl-cell bl-step-cell"
            type="button"
            aria-label="Forward 10 seconds"
            title="Forward 10 seconds (Shift+→)"
            :disabled="!active"
            @click="stepBy(10)"
          >
            <span>10</span>
            <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="SKIP_FWD_CHEVRONS" /></svg>
          </button>
        </div>
      </div>
    </div>

    <div class="bl-right">
      <span class="bl-sep" aria-hidden="true" />
      <span class="lbl bl-fmt">{{ (active && player.format) || '—' }}</span>
      <button
        v-if="lyrics?.supported"
        class="btn btn-icon bl-lyrics"
        type="button"
        :aria-pressed="lyrics.open.value"
        aria-label="Lyrics window"
        title="Lyrics window (L)"
        :disabled="!lyrics.available.value"
        @click="lyrics.toggle()"
      >
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="LYRICS_ICON" /></svg>
      </button>
      <div class="bl-vol">
        <button
          class="btn btn-icon bl-mute"
          type="button"
          :aria-pressed="player.muted"
          aria-label="Mute"
          title="Mute (M)"
          @click="player.toggleMute()"
        >
          <svg viewBox="0 0 10 10" aria-hidden="true">
            <path :d="SPEAKER_ICON" /><path :d="silent ? MUTED_ICON : WAVES_ICON" />
          </svg>
        </button>
        <input
          class="bl-volume"
          type="range"
          aria-label="Volume"
          min="0"
          max="1"
          step="0.05"
          :value="player.muted ? 0 : player.volume"
          :style="{ '--fill': volumeFill }"
          @input="onVolume"
        >
      </div>
    </div>
  </footer>
</template>

<style scoped>
.baseline {
  position: relative;
  height: 44px;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto auto;
  align-items: center;
  gap: var(--sp-4);
  padding: 4px var(--sp-6) 0;
}

/* The second double-bar edge: the thick line doubles as the laser's track. */
.baseline:not(.baseline-mobile)::before {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: 0;
  height: 4px;
  border-top: 2px solid var(--laser-track);
  border-bottom: 1px solid var(--wire-fine);
  pointer-events: none;
}

/* 44px bar with 4px top padding yields a 40px content box (y = 4..44, midpoint 24).
   26px wired plates span y = 11..37, so an 11px scrub strip (y = 0..11) stays inside the bar
   without overlapping controls or protruding above the bar. */
.bl-scrub {
  position: absolute;
  left: 0;
  right: 0;
  top: 0;
  height: 11px;
  z-index: 3;
}

.bl-ticks {
  position: absolute;
  left: 0;
  right: 0;
  top: 0;
  height: 4px;
  opacity: 0;
  pointer-events: none;
  transition: opacity var(--dur-out) var(--ease-out);
}

.baseline.hovering .bl-ticks {
  opacity: 1;
}

.bl-ticks span {
  position: absolute;
  top: 0;
  width: 1px;
  height: 4px;
  background: var(--wire-control);
}

.bl-laser {
  position: absolute;
  left: 0;
  top: 0;
  height: 2px;
  background: var(--laser);
  box-shadow: 0 0 6px var(--laser-glow);
  pointer-events: none;
  transition: height var(--dur-out) var(--ease-out);
}

.baseline.hovering .bl-laser {
  height: 4px;
}

.bl-tip {
  position: absolute;
  bottom: 100%;
  margin-bottom: 2px;
  transform: translateX(-50%);
  padding: 1px 5px;
  background: var(--invert-bg);
  color: var(--invert-fg);
  border: 1px solid var(--wire-strong);
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: var(--text-2xs--line-height);
  letter-spacing: var(--track-data);
  white-space: nowrap;
  pointer-events: none;
}

.bl-seek {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  margin: 0;
  appearance: none;
  background: transparent;
  cursor: pointer;
}

.bl-seek:disabled {
  pointer-events: none;
}

.bl-seek:focus-visible {
  outline: 1px solid var(--wire-strong);
  outline-offset: -1px;
}

.bl-seek::-webkit-slider-runnable-track,
.bl-seek::-webkit-slider-thumb {
  appearance: none;
  width: 2px;
  height: 11px;
  background: transparent;
}

.bl-seek::-moz-range-track,
.bl-seek::-moz-range-thumb {
  width: 2px;
  height: 11px;
  border: 0;
  background: transparent;
}

/* Baseline, not centre: Plex Mono's 400 and 600 files differ in ascent. */
.bl-left {
  display: flex;
  align-items: baseline;
  gap: var(--sp-2);
  min-width: 0;
}

.bl-dot {
  align-self: center;
  width: 6px;
  height: 6px;
  background: var(--now);
  flex-shrink: 0;
}

.paused .bl-dot {
  background: var(--fg-meta);
}

.bl-rj {
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: var(--text-2xs--line-height);
  font-weight: 600;
  letter-spacing: var(--track-label);
  color: var(--fg-base);
  flex-shrink: 0;
  text-decoration: none;
}

.bl-rj:hover {
  text-decoration: underline;
  text-underline-offset: 4px;
}

.bl-count {
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: var(--text-2xs--line-height);
  letter-spacing: var(--track-data);
  color: var(--fg-meta);
  flex-shrink: 0;
}

.bl-title {
  min-width: 0;
  font-family: var(--font-ui);
  font-size: var(--text-xs);
  line-height: var(--text-xs--line-height);
  letter-spacing: 0;
  color: var(--fg-base);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.paused .bl-title {
  color: var(--fg-muted);
}

.bl-step-badge {
  padding: 1px 5px;
  border: 1px solid var(--wire-control);
  color: var(--fg-base);
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: var(--text-2xs--line-height);
  letter-spacing: var(--track-data);
  flex-shrink: 0;
}

.bl-transport {
  display: flex;
  align-items: center;
  gap: var(--sp-3);
  flex-shrink: 0;
}

.bl-clock {
  display: inline-flex;
  align-items: baseline;
  gap: 4px;
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: var(--text-2xs--line-height);
  letter-spacing: var(--track-data);
  white-space: nowrap;
}

.bl-clock .t.pos {
  color: var(--fg-base);
  font-weight: 600;
}

.bl-slash {
  color: var(--fg-meta);
}

.bl-clock .t.total {
  background: none;
  border: 0;
  padding: 0;
  color: var(--fg-muted);
  cursor: pointer;
}

.bl-clock .t.total:hover:not(:disabled) {
  color: var(--fg-base);
  text-decoration: underline;
  text-underline-offset: 2px;
}

.bl-clock .t.total:disabled {
  cursor: default;
}

.bl-clock .t.total:focus-visible {
  outline: 1px solid var(--wire-strong);
  outline-offset: 2px;
}

.bl-modules {
  display: flex;
  align-items: center;
  gap: 6px;
}

.bl-plate {
  position: relative;
  z-index: 4;
  display: inline-flex;
  align-items: stretch;
  height: 26px;
  background: var(--bg-canvas);
}

.bl-cell {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  padding: 0 var(--sp-2);
  background: transparent;
  color: var(--fg-base);
  border: 0;
  border-top: 1px solid var(--wire-control);
  border-bottom: 1px solid var(--wire-control);
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: 1;
  letter-spacing: var(--track-data);
  cursor: pointer;
  white-space: nowrap;
  transition: background var(--dur-out) linear, color var(--dur-out) linear;
}

.bl-cell:first-child {
  border-left: 1px solid var(--wire-control);
}

.bl-cell:last-child {
  border-right: 1px solid var(--wire-control);
}

.bl-cell + .bl-cell {
  border-left: 1px solid var(--wire-fine);
}

@media (hover: hover) and (pointer: fine) {
  .bl-cell:hover:not(:disabled, .bl-play-cell) {
    background: var(--bg-subtle);
  }

  .bl-play-cell:hover:not(:disabled) {
    opacity: 0.9;
  }
}

.bl-cell:focus-visible {
  z-index: 1;
  outline: 1px solid var(--wire-strong);
  outline-offset: -1px;
}

.bl-cell:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

.bl-icon-cell {
  width: 26px;
  padding: 0;
}

.bl-icon-cell svg {
  width: 9px;
  height: 9px;
  fill: currentColor;
}

.bl-step-cell {
  min-width: 40px;
}

.bl-step-cell svg {
  width: 8px;
  height: 8px;
  fill: currentColor;
}

.bl-play-cell {
  width: 34px;
  padding: 0;
  background: var(--invert-bg);
  color: var(--invert-fg);
}

/* --wire-strong is this cell's own colour: its focus line is the inverse one. */
.bl-play-cell:focus-visible {
  outline-color: var(--invert-fg);
  outline-offset: -3px;
}

.bl-play-cell svg {
  width: 10px;
  height: 10px;
  fill: currentColor;
}

.bl-right {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--sp-3);
  flex-shrink: 0;
}

.bl-sep {
  width: 1px;
  height: 14px;
  background: var(--wire-fine);
}

.bl-fmt {
  flex-shrink: 0;
}

/* Volume: the mute toggle and a 64px fader, its fill drawn like the laser. */
.bl-vol {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}

.bl-mute,
.bl-lyrics {
  width: 22px;
  height: 22px;
  border-color: transparent;
}

.bl-mute svg,
.bl-lyrics svg {
  width: 10px;
  height: 10px;
}

.bl-lyrics:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

.bl-lyrics[aria-pressed='true'] {
  background: var(--invert-bg);
  color: var(--invert-fg);
}

.bl-volume {
  width: 64px;
  height: 18px;
  margin: 0;
  appearance: none;
  background: transparent;
  cursor: pointer;
}

.bl-volume:focus-visible {
  outline: 1px solid var(--wire-strong);
  outline-offset: 2px;
}

.bl-volume::-webkit-slider-runnable-track {
  height: 2px;
  background: linear-gradient(to right, var(--fg-base) var(--fill), var(--wire-mid) var(--fill));
}

.bl-volume::-webkit-slider-thumb {
  appearance: none;
  width: 4px;
  height: 10px;
  margin-top: -4px;
  background: var(--fg-base);
}

.bl-volume::-moz-range-track {
  height: 2px;
  background: var(--wire-mid);
}

.bl-volume::-moz-range-progress {
  height: 2px;
  background: var(--fg-base);
}

.bl-volume::-moz-range-thumb {
  width: 4px;
  height: 10px;
  border: 0;
  border-radius: 0;
  background: var(--fg-base);
}

/* A finger needs room: a taller bar, 44px+ buttons and a seek strip the height of a fingertip.
   Touch volume is the device's own (iOS ignores an element's volume anyway). */
@media (pointer: coarse) {
  .baseline:not(.baseline-mobile) {
    height: 60px;
  }

  .baseline:not(.baseline-mobile) .bl-vol {
    display: none;
  }

  .baseline:not(.baseline-mobile) .bl-scrub {
    top: -8px;
    height: 22px;
  }

  .baseline:not(.baseline-mobile) .bl-laser,
  .baseline:not(.baseline-mobile) .bl-ticks {
    top: 8px;
  }

  .baseline:not(.baseline-mobile) .bl-seek::-webkit-slider-runnable-track,
  .baseline:not(.baseline-mobile) .bl-seek::-webkit-slider-thumb {
    height: 22px;
  }

  .baseline:not(.baseline-mobile) .bl-seek::-moz-range-track,
  .baseline:not(.baseline-mobile) .bl-seek::-moz-range-thumb {
    height: 22px;
  }

  .baseline:not(.baseline-mobile) .bl-plate {
    height: 46px;
  }

  .baseline:not(.baseline-mobile) .bl-icon-cell {
    width: 44px;
  }

  .baseline:not(.baseline-mobile) .bl-step-cell,
  .baseline:not(.baseline-mobile) .bl-play-cell {
    min-width: 44px;
  }

  .baseline:not(.baseline-mobile) .bl-lyrics {
    width: 44px;
    height: 44px;
  }
}

.baseline-mobile {
  height: auto;
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--sp-1);
  padding: calc(var(--sp-1) + 4px) var(--sp-4) var(--sp-2);
  min-width: 0;
}

.bl-m-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  min-height: 28px;
  min-width: 0;
}

.baseline-mobile .bl-left {
  flex: 1;
  gap: var(--sp-1);
}

.bl-m-actions {
  display: inline-flex;
  align-items: center;
  gap: var(--sp-1);
  flex-shrink: 0;
}

.bl-m-scrub {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: var(--sp-2);
  height: 28px;
}

.bl-m-clock {
  font-family: var(--font-mono);
  font-size: var(--text-2xs);
  line-height: var(--text-2xs--line-height);
  letter-spacing: var(--track-data);
  white-space: nowrap;
}

.bl-m-clock.t.pos {
  color: var(--fg-base);
  font-weight: 600;
}

.bl-m-clock.t.total {
  background: none;
  border: 0;
  padding: 2px 0;
  color: var(--fg-muted);
  cursor: pointer;
}

.bl-m-clock.t.total:disabled {
  cursor: default;
}

.bl-m-clock.t.total:focus-visible {
  outline: 1px solid var(--wire-strong);
  outline-offset: 2px;
}

@media (hover: hover) and (pointer: fine) {
  .bl-m-clock.t.total:hover:not(:disabled) {
    color: var(--fg-base);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
}

.bl-m-scrub-wrap {
  position: relative;
  left: auto;
  right: auto;
  top: auto;
  flex: 1;
  height: 28px;
  display: flex;
  align-items: center;
}

.bl-m-rail {
  width: 100%;
  height: 3px;
  background: var(--wire-mid);
  pointer-events: none;
}

.bl-m-fill {
  display: block;
  height: 100%;
  background: var(--laser);
}

.bl-m-range::-webkit-slider-runnable-track {
  width: 100%;
  height: 28px;
  background: transparent;
}

.bl-m-range::-webkit-slider-thumb {
  appearance: none;
  width: 10px;
  height: 16px;
  margin-top: 6px;
  background: var(--invert-bg);
  border: 1px solid var(--wire-strong);
}

.bl-m-range::-moz-range-track {
  width: 100%;
  height: 28px;
  border: 0;
  background: transparent;
}

.bl-m-range::-moz-range-thumb {
  width: 10px;
  height: 16px;
  border-radius: 0;
  background: var(--invert-bg);
  border: 1px solid var(--wire-strong);
}

.bl-m-plate {
  display: grid;
  grid-template-columns: 44px 1fr 1.15fr 1fr 44px;
  height: 44px;
  width: 100%;
}

.bl-m-icon-cell,
.bl-m-step-cell,
.bl-m-play-cell {
  width: auto;
  min-width: 0;
  padding: 0;
}

.bl-m-icon-cell svg,
.bl-m-step-cell svg {
  width: 9px;
  height: 9px;
  fill: currentColor;
}

@media (pointer: coarse) {
  .bl-m-plate {
    height: 46px;
  }
}

@media (max-width: 360px) {
  .baseline-mobile {
    padding-left: var(--sp-3);
    padding-right: var(--sp-3);
  }
}
</style>

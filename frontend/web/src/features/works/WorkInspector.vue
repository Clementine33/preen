<script setup lang="ts">
import type { WorkDetail } from '@/lib/api/types'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useReducedMotion, useSwitchBurst } from '@/composables/use-motion'
import { useCoverSrc } from '@/features/works/use-cover-src'
import { usePlayWork } from '@/features/works/use-play-work'
import WorkTracklist from '@/features/works/WorkTracklist.vue'
import { useWorkDetail } from '@/queries/works'
import { useLibraryUiStore } from '@/stores/library-ui'

// The inspector: the detail of the selected work, rendered to fit 1440x900
// without scrolling. While cruising the wall the text follows
// immediately, but the cover/specs/TRACKLIST dim to 30% and are swapped only
// after a 70ms pause, so fast browsing merges updates instead of flickering.
// The first fill (nothing shown yet, e.g. a restored `?rj=`) has nothing to
// merge or wipe over: it skips the pause, the title scramble and the wipe,
// and its cover is fetched at high priority.

const props = defineProps<{
  rj: string | null
  /** The wall cannot name a random pick now (loading, empty, or one already asked). */
  randomDisabled?: boolean
}>()
const emit = defineEmits<{ random: [] }>()

const router = useRouter()
const { work } = useWorkDetail(() => props.rj)

/** The detail of the work actually being displayed, or null while loading. */
const workNow = computed(() => (work.value && props.rj !== null && work.value.rj === props.rj
  ? work.value
  : null))

// ── Deferred body: cover + specs + TRACKLIST swap after a 70ms pause. ──
// Seeded from the cache: a remount (the wall leaving and re-entering the
// desktop layout) finds the work already loaded, and no change would fill it.
const deferredWork = ref<WorkDetail | null>(workNow.value)
const dim = ref(false)
let detailTimer: number | null = null
const reducedMotion = useReducedMotion()
const { rapid: switching, note } = useSwitchBurst()

// Counted pre-flush, so the post-flush watcher below already sees the burst.
watch(() => props.rj, note)
// Post-flush so the scramble runs after Vue has patched the title's text node:
// the animation writes textContent frame by frame, and a pre-flush watcher
// would have its first frame overwritten by the patch.
watch(
  workNow,
  (current) => {
    if (!current) {
      // Still loading the next work: keep the last body, dimmed, so browsing
      // faster than the detail arrives never flashes an empty plate. Only an
      // empty selection clears it.
      if (props.rj === null) {
        deferredWork.value = null
        dim.value = false
      }
      else if (deferredWork.value !== null) {
        dim.value = true
      }
      return
    }
    // A refetch of the work on show (a saved position, a rating) is not a switch: swap quietly.
    if (current.rj === deferredWork.value?.rj) {
      if (detailTimer !== null)
        window.clearTimeout(detailTimer)
      deferredWork.value = current
      dim.value = false
      return
    }
    const first = deferredWork.value === null
    if (reducedMotion.value || switching.value || first) {
      if (detailTimer !== null)
        window.clearTimeout(detailTimer)
      deferredWork.value = current
      dim.value = false
      scramble(current.title ?? '', first)
      return
    }
    dim.value = true
    if (detailTimer !== null)
      window.clearTimeout(detailTimer)
    detailTimer = window.setTimeout(() => {
      deferredWork.value = current
      dim.value = false
    }, 70)
    scramble(current.title ?? '')
  },
  { flush: 'post' },
)
onBeforeUnmount(() => {
  if (detailTimer !== null)
    window.clearTimeout(detailTimer)
  cancelAnimationFrame(scrambleFrame)
})

// ── Title: resolves left to right like typing, with a scrambled leading edge
// 3 characters wide. Duration min(260, 120 + n*5) ms. ──
const GLYPHS = 'アイウエオカキクケコサシスセソタチツテトナニヌネノ'
const titleEl = ref<HTMLElement | null>(null)
let scrambleFrame = 0
function scramble(text: string, instant = false) {
  cancelAnimationFrame(scrambleFrame)
  if (!titleEl.value)
    return
  if (instant || reducedMotion.value || switching.value || text === '') {
    titleEl.value.textContent = text
    return
  }
  const chars = [...text]
  const head = 3
  const duration = Math.min(260, 120 + chars.length * 5)
  const started = performance.now()
  const tick = (now: number) => {
    if (!titleEl.value)
      return
    const progress = Math.min(1, (now - started) / duration)
    const done = Math.floor(chars.length * progress)
    const noise = chars
      .slice(done, done + head)
      .map(() => GLYPHS[(Math.random() * GLYPHS.length) | 0])
      .join('')
    titleEl.value.textContent = chars.slice(0, done).join('') + (progress < 1
      ? noise
      : '')
    if (progress < 1)
      scrambleFrame = requestAnimationFrame(tick)
  }
  scrambleFrame = requestAnimationFrame(tick)
}

// ── Cover plate: two layers, each an <img>; the new cover wipes in over the
// old one in 240ms once it has loaded, and four corner ticks frame the
// specimen. ──
const coverBack = ref<HTMLElement | null>(null)
const coverFront = ref<HTMLElement | null>(null)
const backCover = ref<string | null>(null)
const frontCover = ref<string | null>(null)
let shownCover: string | null = null
/** Whether `shownCover` has loaded: only a loaded picture is worth keeping on the back plate. */
let shownLoaded = false
/** The cover whose load starts the wipe, if one is due. */
let wipeFor: string | null = null
/** Whether a cover has been shown: the first one has nothing to wipe over. */
let painted = false
/** Only the first cover is fetched at high priority. */
const firstCover = ref(true)
const libraryUi = useLibraryUiStore()
/** The work whose veiled cover was shown by a click; any other work is hatched again. */
const shownRj = ref<string | null>(null)
const veiled = computed(() => libraryUi.veil && deferredWork.value?.nsfw === true && shownRj.value !== deferredWork.value.rj)
const { src: realCover, failed: coverFailed } = useCoverSrc(() => {
  const detail = deferredWork.value
  return detail
    ? { rj: detail.rj, local: detail.local_cover, remote: detail.cover_url }
    : null
})
const coverSrc = computed(() => (veiled.value ? null : realCover.value))
// The plates are watched too: a body filled during setup is painted once
// they mount.
watch(
  () => [coverSrc.value, coverFront.value] as const,
  ([url]) => showCover(url),
)
function showCover(url: string | null) {
  if (url === shownCover || !coverBack.value || !coverFront.value)
    return
  const first = !painted
  painted = true
  firstCover.value = first
  // A cover that never loaded (a pending one, a failed local file) leaves the plate behind it as it is.
  const old = shownLoaded
    ? shownCover
    : backCover.value
  shownCover = url
  shownLoaded = false
  if (reducedMotion.value || switching.value || first) {
    // No wipe, but the cover still has to be painted.
    wipeFor = null
    frontCover.value = url
    return
  }
  // The front <img> keeps the old picture until the new one is ready.
  backCover.value = old
  frontCover.value = url
  wipeFor = url
  if (url === null)
    void nextTick(() => frontLoaded(null))
}
/** The front picture is ready (or there is none): replay the wipe if one is due for it. */
function frontLoaded(url: string | null) {
  if (url !== shownCover)
    return
  shownLoaded = url !== null
  if (wipeFor !== url || !coverFront.value)
    return
  wipeFor = null
  // Replay the wipe: clip to fully-open, force a reflow, then run.
  coverFront.value.classList.remove('run')
  coverFront.value.classList.add('enter')
  void coverFront.value.offsetWidth
  coverFront.value.classList.add('run')
  coverFront.value.classList.remove('enter')
}
const srcOf = (e: Event) => (e.currentTarget as HTMLImageElement).getAttribute('src')

/** `YYYY.MM.DD` from the catalog's `YYYY-MM-DD`. */
function dottedDate(value: string | null): string {
  return value
    ? value.replaceAll('-', '.')
    : '—'
}

const voice = computed(() =>
  deferredWork.value && deferredWork.value.voice_actors.length > 0
    ? deferredWork.value.voice_actors.map(actor => actor.name).join(' / ')
    : '—',
)

const tags = computed(() =>
  deferredWork.value && deferredWork.value.source_tags.length > 0
    ? deferredWork.value.source_tags.map(tag => tag.name).join(' / ')
    : '—',
)

const { playWork } = usePlayWork()

// PLAY needs the loaded work: it plays what the inspector shows from track 01.
const canPlay = computed(() => workNow.value !== null)
function playNowPlaying() {
  if (workNow.value)
    void playWork({ rj: workNow.value.rj, title: workNow.value.title ?? workNow.value.rj })
}
function openDetail() {
  if (props.rj !== null) {
    router.push({
      name: 'work-detail',
      params: { rj: props.rj },
    })
  }
}

const arrowIcon = 'M0 4.5h7.2L4.6 1.9l.7-.7L9.1 5 5.3 8.8l-.7-.7 2.6-2.6H0z'
const playIcon = 'M1 0l9 5-9 5z'
/** Two crossing rails (stroked) and their solid heads, cut like the PLAY triangle. */
const shuffleRails = 'M0 2.5h2.5l3.5 5H7.5M0 7.5h2.5l3.5-5H7.5'
const shuffleHeads = 'M7.5 0.5l2.5 2-2.5 2zM7.5 5.5l2.5 2-2.5 2z'
</script>

<template>
  <aside class="insp substrate-panel" aria-label="Inspector">
    <div class="strip">
      <span class="strip-name lbl">INSPECT</span>
      <span class="lbl">{{ rj ?? '—' }}</span>
    </div>

    <div class="specimen">
      <div class="specimen-frame" :class="{ veiled }">
        <div ref="coverBack" class="cover back" :class="{ hatch: !backCover }">
          <img v-if="backCover" :src="backCover" alt="">
        </div>
        <div ref="coverFront" class="cover front" :class="{ hatch: !frontCover }">
          <img
            v-if="frontCover" :src="frontCover" alt="" :fetchpriority="firstCover ? 'high' : undefined"
            @load="frontLoaded(srcOf($event))" @error="coverFailed(srcOf($event) ?? '')"
          >
        </div>
        <button v-if="veiled" class="btn btn-s reveal" type="button" @click="shownRj = deferredWork?.rj ?? null">SHOW</button>
        <i class="tick tl" /><i class="tick tr" /><i class="tick bl" /><i class="tick br" />
      </div>
    </div>

    <h2 ref="titleEl" class="insp-title">{{ workNow?.title ?? '' }}</h2>
    <dl class="spec-circle">
      <div class="spec-row"><dt class="lbl">CIRCLE</dt><dd>{{ workNow?.circle ?? '—' }}</dd></div>
    </dl>
    <dl class="spec" :class="{ dim }">
      <div class="spec-row"><dt class="lbl">VOICE</dt><dd>{{ voice }}</dd></div>
      <div class="spec-row"><dt class="lbl">RELEASE</dt><dd>{{ dottedDate(deferredWork?.release_date ?? null) }}</dd></div>
      <div class="spec-row"><dt class="lbl">TAG</dt><dd class="clamp" :title="tags">{{ tags }}</dd></div>
    </dl>

    <WorkTracklist class="tracklist-slot" :rj="deferredWork?.rj ?? null" :title="deferredWork?.title ?? deferredWork?.rj ?? ''" :dim="dim" />

    <div class="insp-foot">
      <div class="insp-foot-inner">
        <div class="insp-foot-group">
          <button class="btn btn-primary" type="button" :disabled="!canPlay" @click="playNowPlaying">
            <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="playIcon" /></svg>PLAY
          </button>
          <button class="btn" type="button" :disabled="randomDisabled" @click="emit('random')">
            <svg viewBox="0 0 10 10" aria-hidden="true"><path class="stroke" :d="shuffleRails" /><path :d="shuffleHeads" /></svg>RND
          </button>
        </div>
        <button class="btn" type="button" :disabled="rj === null" @click="openDetail">
          DETAIL<svg viewBox="0 0 10 10" aria-hidden="true"><path :d="arrowIcon" /></svg>
        </button>
      </div>
    </div>
  </aside>
</template>

<style scoped>
.insp {
  border-left: 1px solid var(--wire-mid);
  overflow-y: auto; min-height: 0;
  display: flex; flex-direction: column;
  padding: var(--sp-6) var(--sp-6) var(--sp-5);
  container-type: inline-size;
}

/* The specimen plate: a 4:3 cover never scaled above its native 560px.
   Not named `plate`: that global utility adds a grid, a border and a fill. */
.specimen {
  position: relative; width: 100%; max-width: var(--cover-native);
  margin: var(--sp-3) auto var(--sp-3);
}
/* On a short screen the plate is what gives way: it starts at its full-width
   4:3 height (0.75 = 1 / --cover-ratio) and shrinks until the rest fits, and
   the frame keeps 4:3 by narrowing, centred in the column. */
.insp > .specimen { flex: 0 1 calc(min(100cqi, var(--cover-native)) * 0.75); min-height: 160px; }
.specimen-frame { position: relative; height: 100%; max-width: 100%; aspect-ratio: var(--cover-ratio); margin: 0 auto; }
.cover {
  position: absolute; inset: 0; overflow: hidden;
  box-shadow: inset 0 0 0 1px var(--wire-fine);
}
.cover img {
  position: absolute; inset: 0; width: 100%; height: 100%;
  object-fit: cover; object-position: center;
}
/* The frame's inset rule draws over the picture, as it did over the old background image. */
.cover::after {
  content: ''; position: absolute; inset: 0; pointer-events: none;
  box-shadow: inherit;
}
.veiled .cover::before { content: none; }
.reveal { position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%); z-index: 1; }
.cover.front { clip-path: inset(0 0 0 0); }
.cover.front.enter { clip-path: inset(0 100% 0 0); }
.cover.front.run { transition: clip-path 240ms var(--ease-out); }
.tick { position: absolute; width: 8px; height: 8px; border-color: var(--wire-strong); border-style: solid; border-width: 0; }
.tick.tl { left: -4px; top: -4px; border-left-width: 1px; border-top-width: 1px; }
.tick.tr { right: -4px; top: -4px; border-right-width: 1px; border-top-width: 1px; }
.tick.bl { left: -4px; bottom: -4px; border-left-width: 1px; border-bottom-width: 1px; }
.tick.br { right: -4px; bottom: -4px; border-right-width: 1px; border-bottom-width: 1px; }

.insp-title {
  margin: 0 0 var(--sp-1);
  font-family: var(--font-mincho);
  font-size: var(--text-xl); line-height: var(--text-xl--line-height); font-weight: 600;
  /* Japanese never carries tracking. */
  letter-spacing: 0; min-height: calc(var(--text-xl) * var(--text-xl--line-height));
}

.spec { margin: 0 0 var(--sp-3); }
.spec-circle { margin: 0; }
/* One field per row: a fixed label column, and the value wraps rather than
   widening the panel — a cast or tag list is as long as the work says. */
.spec-row {
  display: grid; grid-template-columns: 64px minmax(0, 1fr); align-items: baseline; gap: var(--sp-2);
  min-height: 28px; padding: 8px 0 6px;
}
.spec-row dd { font-size: var(--text-xs); line-height: var(--text-xs--line-height); font-weight: 500; overflow-wrap: anywhere; }
/* A tag list is open-ended: two lines, the rest on hover. */
.spec-row dd.clamp { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; }
.spec { transition: opacity 80ms linear; }
.dim { opacity: .3; }

.insp > * { flex-shrink: 0; }
/* The tracklist takes the height the 1440x900 frame leaves and scrolls inside it;
   its wrapper dissolves so a short panel scrolls instead of the list spilling. */
.tracklist-slot { display: contents; }
.tracklist-slot :deep(.strip) { flex-shrink: 0; }
.tracklist-slot :deep(.tracks) { flex: 1 1 0; min-height: 168px; }

.insp-foot { margin-top: auto; padding-top: var(--sp-4); }
.insp-foot-inner {
  border-top: 2px solid var(--wire-strong);
  padding-top: var(--sp-4);
  display: flex; justify-content: space-between; align-items: center; gap: var(--sp-3);
}
.insp-foot-group { display: flex; align-items: center; gap: var(--sp-3); }
/* The hover square sits 14px left of a button: in the footer it would land on its neighbour. */
.insp-foot .btn::after { display: none; }
.insp-foot .stroke { fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linecap: butt; stroke-linejoin: miter; }
.insp-foot .btn:disabled { cursor: not-allowed; opacity: .5; }
</style>

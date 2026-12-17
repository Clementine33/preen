<script setup lang="ts">
import type { LyricsCommand, LyricsFrame } from '@/lib/desktop/desktop-adapter'
import { computed } from 'vue'
import { NEXT_ICON, PAUSE_ICON, PLAY_ICON, PREV_ICON } from '@/features/works/player-icons'

// The Lyrics Window's content (ADR 0016): the current line of the playing
// track's Timed Lyrics, scrolling in place, under a control bar that appears on hover. Pure
// display of a serializable frame; it runs in an app of its own (a Document
// Picture-in-Picture document, or a desktop window), so no Pinia, router or
// injection here, and no keyboard handling. The bar is also the desktop
// window's drag region, and its `host` slot carries the buttons only a host
// can act on (close and lock in the desktop window; Picture-in-Picture has the
// system close button and leaves it empty).

const props = withDefaults(defineProps<{ frame: LyricsFrame, locked?: boolean }>(), { locked: false })
defineEmits<{ command: [LyricsCommand] }>()

/** What the stage shows: the line, else the title; a second text line is the translation. */
const shown = computed(() => props.frame.line ?? { key: 'title', text: props.frame.title, dim: false })
const rows = computed(() => shown.value.text.split('\n').slice(0, 2))

// Both lines of a step travel half their combined height, so they stay edge to edge whatever their row counts.
// Vue starts the old line's leave before it inserts the new one.
let leaving: HTMLElement | null = null
function beforeLeave(el: Element): void {
  leaving = el as HTMLElement
}
function beforeEnter(el: Element): void {
  (el as HTMLElement).style.setProperty('--other-h', `${leaving?.offsetHeight ?? 0}px`)
}
function enter(el: Element): void {
  leaving?.style.setProperty('--other-h', `${(el as HTMLElement).offsetHeight}px`)
  leaving = null
}
</script>

<template>
  <div class="lw" lang="ja" :class="{ paused: frame.paused, locked }">
    <div class="bar">
      <button type="button" aria-label="Previous track" :disabled="!frame.hasPrev" @click="$emit('command', 'prev')">
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="PREV_ICON" /></svg>
      </button>
      <button type="button" :aria-label="frame.paused ? 'Resume' : 'Pause'" :disabled="frame.rj === null" @click="$emit('command', 'toggle')">
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="frame.paused ? PLAY_ICON : PAUSE_ICON" /></svg>
      </button>
      <button type="button" aria-label="Next track" :disabled="!frame.hasNext" @click="$emit('command', 'next')">
        <svg viewBox="0 0 10 10" aria-hidden="true"><path :d="NEXT_ICON" /></svg>
      </button>
      <slot name="host" />
    </div>
    <div class="stage">
      <Transition name="lw-line" :css="shown.advance === true" @before-leave="beforeLeave" @before-enter="beforeEnter" @enter="enter">
        <p :key="shown.key" class="line" :class="{ dim: shown.dim }">
          <span v-for="(row, i) in rows" :key="i" :class="i === 0 ? 'main' : 'sub'">{{ row }}</span>
        </p>
      </Transition>
      <p v-if="frame.noLyrics && !frame.line" class="none">无歌词</p>
    </div>
  </div>
</template>

<style scoped>
.lw {
  position: fixed; inset: 0; display: flex; flex-direction: column;
  overflow: hidden; color: var(--invert-fg); font-family: var(--font-ui);
  /* Depth instead of a flat block: light falls from the top, a hairline edge and a lit top rim. */
  background: linear-gradient(color-mix(in srgb, var(--invert-fg) 7%, var(--invert-bg)), var(--invert-bg) 70%);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--invert-fg) 9%, transparent), inset 0 1px 0 color-mix(in srgb, var(--invert-fg) 12%, transparent);
  /* Readable on whatever lies behind a transparent window. */
  text-shadow: 0 0 2px #000, 0 1px 6px #000a;
}
/* The desktop entry marks a transparent window: the page draws the backdrop's shape itself, or with lw-clear nothing at all. */
:global(html.lw-float), :global(html.lw-float body) { background: transparent; }
:global(html.lw-float .lw) { border-radius: 10px; }
:global(html.lw-clear .lw) { background: transparent; box-shadow: none; }
.stage { container-type: size; position: relative; flex: 1; min-height: 0; overflow: hidden; transition: opacity var(--dur-in) linear; }
.paused .stage { opacity: .7; }
.line, .none { position: absolute; left: 0; right: 0; margin: 0; padding: 0 var(--sp-4); text-align: center; }
.line { top: 50%; translate: 0 -50%; display: flex; flex-direction: column; gap: .25em; font-size: clamp(14px, min(6cqw, 30cqh), 36px); font-weight: 700; line-height: 1.3; overflow-wrap: anywhere; transition: opacity var(--dur-in) var(--ease-out); }
.line.dim { opacity: .45; }
.sub { font-size: .8em; font-weight: 400; }
.none { bottom: var(--sp-3); font-size: var(--text-xs); opacity: .6; }

/* A step to the next line scrolls both lines as one. `.line` in the end states outranks `.line.dim`, so a held cue fades out too. */
.lw-line-enter-active { transition: transform calc(var(--dur-in) * 2) var(--ease-move), opacity calc(var(--dur-in) * 2) var(--ease-move); }
.lw-line-leave-active { transition: transform calc(var(--dur-in) * 2) var(--ease-move), opacity calc(var(--dur-in) * 1.2) var(--ease-move); }
.line.lw-line-enter-from { transform: translateY(calc(50% + var(--other-h) / 2)); opacity: 0; }
.line.lw-line-leave-to { transform: translateY(calc(-50% - var(--other-h) / 2)); opacity: 0; }

/* Desktop-lyrics convention: the controls float over the top edge only while the pointer (or focus) is in the window. */
.bar { position: absolute; top: 0; left: 0; right: 0; z-index: 1; display: flex; justify-content: center; gap: var(--sp-2); padding: var(--sp-2); background: linear-gradient(color-mix(in srgb, var(--invert-bg) 80%, transparent) 60%, transparent); --wails-draggable: drag; opacity: 0; transition: opacity var(--dur-in) linear; }
.lw:not(.locked):hover .bar, .lw:not(.locked) .bar:has(:focus-visible) { opacity: 1; }
.bar button, .bar :slotted(button) { --wails-draggable: no-drag; width: 36px; height: 28px; display: grid; place-items: center; color: inherit; background: none; border: 1px solid color-mix(in srgb, currentColor 40%, transparent); }
.bar button:hover:not(:disabled), .bar :slotted(button:hover:not(:disabled)) { background: var(--invert-fg); color: var(--invert-bg); }
.bar button:focus-visible, .bar :slotted(button:focus-visible) { outline: 1px solid currentColor; outline-offset: 2px; }
.bar button:disabled { opacity: .35; cursor: not-allowed; }
.bar svg { width: 10px; height: 10px; fill: currentColor; }
</style>

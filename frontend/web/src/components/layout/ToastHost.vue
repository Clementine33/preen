<script setup lang="ts">
import { ToastAction, ToastDescription, ToastProvider, ToastRoot, ToastViewport } from 'reka-ui'
import { useToast } from '@/composables/use-toast'

// The app-level toast viewport, bottom-centre above the PlayerBar. Reka holds
// the timer while the toast is hovered or focused; a new message is a new key,
// so it replaces the old one outright.
const { current, host, dismiss } = useToast()
</script>

<template>
  <ToastProvider :duration="4000" swipe-direction="down">
    <ToastRoot
      v-if="current" :key="current.id" class="app-toast" data-testid="toast"
      @update:open="(open: boolean) => { if (!open) dismiss(current!.id) }"
    >
      <ToastDescription class="text">{{ current.text }}</ToastDescription>
      <ToastAction v-if="current.action" as-child :alt-text="current.action.label">
        <button class="btn btn-s" type="button" data-testid="toast-action" @click="current.action.run(); dismiss(current.id)">{{ current.action.label }}</button>
      </ToastAction>
    </ToastRoot>
    <Teleport :to="host" :disabled="!host">
      <ToastViewport class="app-toast-viewport" />
    </Teleport>
  </ToastProvider>
</template>

<!-- Unscoped: reka renders the viewport and the toast outside this component's scope. -->
<style>
/* `bottom` clears the PlayerBar: `--player-bar-h` while one is mounted, floored at 60px / 76px (44px / 60px desktop / touch bar + 16px). */
.app-toast-viewport { position: fixed; left: 50%; bottom: max(60px, calc(var(--player-bar-h, 0px) + var(--sp-4))); transform: translateX(-50%); z-index: 60; display: flex; max-width: calc(100vw - 2 * var(--sp-4)); outline: none; list-style: none; margin: 0; padding: 0; }
@media (pointer: coarse) { .app-toast-viewport { bottom: max(76px, calc(var(--player-bar-h, 0px) + var(--sp-4))); } }
.app-toast {
  display: flex; align-items: center; gap: var(--sp-4); padding: var(--sp-2) var(--sp-3);
  background: var(--invert-bg); color: var(--invert-fg); border: 1px solid var(--wire-strong);
  font-family: var(--font-mono); font-size: var(--text-xs); letter-spacing: var(--track-data);
}
.app-toast .btn { color: inherit; border-color: currentColor; flex-shrink: 0; }
.app-toast { transition: opacity var(--dur-in) var(--ease-out), transform var(--dur-in) var(--ease-out); }
@starting-style {
  .app-toast[data-state="open"] { opacity: 0; transform: translateY(6px); }
}
.app-toast[data-swipe="move"] { transform: translateY(var(--reka-toast-swipe-move-y)); transition: none; }
.app-toast[data-swipe="cancel"] { transform: none; transition: transform 200ms var(--ease-out); }
</style>

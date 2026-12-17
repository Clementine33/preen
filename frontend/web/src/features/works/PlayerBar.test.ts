import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { lyricsWindowKey } from '@/composables/use-lyrics-window'
import { usePlayerStore } from '@/stores/player'
import PlayerBar from './PlayerBar.vue'

function render(lyrics?: object) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const wrapper = mount(PlayerBar, {
    global: {
      plugins: [pinia],
      stubs: { RouterLink: true },
      provide: lyrics
        ? { [lyricsWindowKey as symbol]: lyrics }
        : {},
    },
  })
  return {
    wrapper,
    player: usePlayerStore(),
  }
}

afterEach(() => {
  vi.useRealTimers()
})

it('hides the Lyrics Window button when the host cannot show one', () => {
  expect(render().wrapper.find('.bl-lyrics').exists()).toBe(false)
  expect(render({
    supported: false,
    open: ref(false),
    available: ref(true),
    toggle: vi.fn(),
  }).wrapper.find('.bl-lyrics').exists()).toBe(false)
})

it('disables the button without Timed Lyrics and toggles otherwise', async () => {
  const toggle = vi.fn()
  const available = ref(false)
  const { wrapper } = render({
    supported: true,
    open: ref(false),
    available,
    toggle,
  })
  expect(wrapper.get('.bl-lyrics').attributes('disabled')).toBeDefined()
  available.value = true
  await wrapper.vm.$nextTick()
  await wrapper.get('.bl-lyrics').trigger('click')
  expect(toggle).toHaveBeenCalled()
})

it('disables ±10s when idle, clamps relative steps when playing, and clears the step badge', async () => {
  vi.useFakeTimers()
  const { wrapper, player } = render()
  const rewind = wrapper.get('button[aria-label="Rewind 10 seconds"]')
  const forward = wrapper.get('button[aria-label="Forward 10 seconds"]')
  expect(rewind.attributes('disabled')).toBeDefined()
  expect(forward.attributes('disabled')).toBeDefined()

  player.play('RJ01000001', [
    {
      title: '01',
      source: { src: '/a.mp3', durationSec: 25, format: 'MP3' },
    },
  ], 0, 5)
  await wrapper.vm.$nextTick()

  expect(rewind.attributes('disabled')).toBeUndefined()
  expect(forward.attributes('disabled')).toBeUndefined()

  await rewind.trigger('click')
  expect(player.elapsed).toBe(0)
  expect(wrapper.get('.bl-step-badge').text()).toBe('-10s')

  await forward.trigger('click')
  expect(player.elapsed).toBe(10)
  expect(wrapper.get('.bl-step-badge').text()).toBe('+10s')

  await forward.trigger('click')
  await forward.trigger('click')
  expect(player.elapsed).toBe(25)

  vi.advanceTimersByTime(1500)
  await wrapper.vm.$nextTick()
  expect(wrapper.find('.bl-step-badge').exists()).toBe(false)
})

it('toggles remaining time on total duration click and shows track counter while playing', async () => {
  const { wrapper, player } = render()
  expect(wrapper.find('.bl-count').exists()).toBe(false)
  const total = wrapper.get('.bl-clock .total')
  expect(total.attributes('disabled')).toBeDefined()
  expect(total.text()).toBe('—')

  player.play('RJ01000001', [
    {
      title: '01',
      source: { src: '/a.mp3', durationSec: 90, format: 'MP3' },
    },
    {
      title: '02',
      source: { src: '/b.mp3', durationSec: 120, format: 'MP3' },
    },
    {
      title: '03',
      source: { src: '/c.mp3', durationSec: 60, format: 'MP3' },
    },
  ], 1, 25)
  await wrapper.vm.$nextTick()

  expect(wrapper.get('.bl-count').text()).toBe('02/03')
  expect(wrapper.get('.baseline .t.pos').text()).toBe('00:25')
  expect(total.attributes('disabled')).toBeUndefined()
  expect(total.text()).toBe('02:00')

  await total.trigger('click')
  expect(total.text()).toBe('-01:35')

  await total.trigger('click')
  expect(total.text()).toBe('02:00')
})

it('keeps the remaining-time choice when another page mounts its own bar', async () => {
  const { wrapper, player } = render()
  player.play('RJ01000001', [
    {
      title: '01',
      source: { src: '/a.mp3', durationSec: 90, format: 'MP3' },
    },
  ], 0, 30)
  await wrapper.vm.$nextTick()
  await wrapper.get('.bl-clock .total').trigger('click')
  wrapper.unmount()

  const next = mount(PlayerBar, {
    global: {
      stubs: { RouterLink: true },
    },
  })
  expect(next.get('.bl-clock .total').text()).toBe('-01:00')
})

it('shows the time under the pointer, clamped to the track, until it leaves', async () => {
  const { wrapper, player } = render()
  const scrub = wrapper.get('.bl-scrub')
  scrub.element.getBoundingClientRect = () => new DOMRect(100, 0, 200, 11)
  const moveTo = (clientX: number) => scrub.trigger('pointermove', { clientX })

  player.play('RJ01000001', [
    { title: 'silent' },
  ])
  await moveTo(150)
  expect(wrapper.find('.bl-tip').exists()).toBe(false)

  player.duration = 100
  await moveTo(150)
  expect(wrapper.get('.bl-tip').text()).toBe('00:25')
  await moveTo(500)
  expect(wrapper.get('.bl-tip').text()).toBe('01:40')
  await moveTo(0)
  expect(wrapper.get('.bl-tip').text()).toBe('00:00')

  await scrub.trigger('pointerleave')
  expect(wrapper.find('.bl-tip').exists()).toBe(false)
  player.togglePause()
})

it('drops the step badge timer with the bar', async () => {
  vi.useFakeTimers()
  const { wrapper, player } = render()
  player.play('RJ01000001', [
    { title: 'silent' },
  ])
  player.togglePause()
  await wrapper.vm.$nextTick()
  await wrapper.get('button[aria-label="Forward 10 seconds"]').trigger('click')
  expect(vi.getTimerCount()).toBe(1)
  wrapper.unmount()
  expect(vi.getTimerCount()).toBe(0)
})

import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { lyricsWindowKey } from '@/composables/use-lyrics-window'
import { usePlayerStore } from '@/stores/player'
import PlayerBar from './PlayerBar.vue'

function render(
  lyrics?: object,
  opts?: {
    props?: { mobile?: boolean, currentRj?: string | null }
    slots?: Record<string, string>
  },
) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const wrapper = mount(PlayerBar, {
    props: opts?.props,
    slots: opts?.slots,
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
enableAutoUnmount(afterEach)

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

it('renders unified 3-tier mobile layout with symmetric 5-cell controls and #actions slot', async () => {
  vi.useFakeTimers()
  const { wrapper, player } = render(undefined, {
    props: { mobile: true },
    slots: { actions: '<button type="button" class="test-act">音轨 1</button>' },
  })

  expect(wrapper.find('.baseline-mobile').exists()).toBe(true)
  expect(wrapper.get('.bl-title').text()).toBe('')
  expect(wrapper.find('.bl-m-actions .test-act').text()).toBe('音轨 1')

  const labels = wrapper.findAll('.bl-m-plate .bl-cell').map(c => c.attributes('aria-label'))
  expect(labels).toEqual([
    'Previous track',
    'Rewind 10 seconds',
    'Resume',
    'Forward 10 seconds',
    'Next track',
  ])

  player.play('RJ01000001', [
    {
      title: '01_Track',
      source: { src: '/a.mp3', durationSec: 90, format: 'MP3' },
    },
  ], 0, 20)
  await wrapper.vm.$nextTick()

  expect(wrapper.find('.bl-rj').exists()).toBe(true)
  expect(wrapper.get('.bl-title').text()).toBe('01_Track')
  expect(wrapper.get('.bl-count').text()).toBe('01/01')
  expect(wrapper.get('.bl-m-clock.t.total').text()).toBe('01:30')

  await wrapper.get('.bl-m-clock.t.total').trigger('click')
  expect(wrapper.get('.bl-m-clock.t.total').text()).toBe('-01:10')

  await wrapper.get('button[aria-label="Rewind 10 seconds"]').trigger('click')
  expect(player.elapsed).toBe(10)
  expect(wrapper.get('.bl-step-badge').text()).toBe('-10s')

  wrapper.unmount()
  expect(vi.getTimerCount()).toBe(0)
})

it('suppresses mobile RJ link only when currentRj matches the playing work', async () => {
  const { wrapper, player } = render(undefined, {
    props: { mobile: true, currentRj: 'RJ01000001' },
  })
  player.play('RJ01000001', [
    { title: '01' },
  ])
  await wrapper.vm.$nextTick()
  expect(wrapper.find('.bl-rj').exists()).toBe(false)

  await wrapper.setProps({ currentRj: 'RJ01000002' })
  expect(wrapper.find('.bl-rj').exists()).toBe(true)
})

it('publishes --player-bar-h while mounted and clears it on unmount', async () => {
  const spy = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    return this.classList.contains('baseline')
      ? new DOMRect(0, 0, 390, 126)
      : new DOMRect(0, 0, 0, 0)
  })
  try {
    const { wrapper } = render(undefined, {
      props: { mobile: true },
    })
    await wrapper.vm.$nextTick()
    expect(document.documentElement.style.getPropertyValue('--player-bar-h')).toBe('126px')
    wrapper.unmount()
    expect(document.documentElement.style.getPropertyValue('--player-bar-h')).toBe('')
  }
  finally {
    spy.mockRestore()
  }
})

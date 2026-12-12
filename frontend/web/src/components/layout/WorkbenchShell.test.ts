import type { VueWrapper } from '@vue/test-utils'
import type { Router } from 'vue-router'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import WorkbenchShell from './WorkbenchShell.vue'

/**
 * The shell is the framework seam for the container tiers: the carrier that shows a
 * detail is chosen by the workbench container's own width, only one carrier
 * mounts, and the narrow drawer is a modal layer over the whole application.
 * jsdom has no layout, so the width is driven through a stub ResizeObserver —
 * the same hook the production code uses, not a test-only shortcut.
 */
class StubResizeObserver {
  static instances: StubResizeObserver[] = []
  readonly observe = vi.fn()
  readonly disconnect = vi.fn()
  private readonly callback: () => void

  constructor(callback: () => void) {
    this.callback = callback
    StubResizeObserver.instances.push(this)
  }

  trigger() {
    this.callback()
  }
}

const router: Router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/',
      name: 'home',
      component: { template: '<div />' },
    },
    {
      path: '/other',
      name: 'other',
      component: { template: '<div />' },
    },
    {
      path: '/worksets',
      name: 'worksets',
      component: { template: '<div />' },
    },
  ],
})

const shell = defineComponent({
  components: { WorkbenchShell },
  setup: () => () =>
    h(WorkbenchShell, {
      contextTitle: '工作集名',
      contextPage: '转换',
      contextBackTo: '/worksets',
      contextBackLabel: '工作集列表',
    }, {
      'nav': (slotProps?: { compact?: boolean, canCollapse?: boolean, toggleCompact?: () => void }) =>
        h(
          'div',
          {
            'data-testid': 'nav-content',
            'data-compact': String(Boolean(slotProps?.compact)),
          },
          [
            h('a', { href: '/' }, 'current page'),
            h('button', { 'type': 'button', 'data-testid': 'fold-action' }, 'fold'),
            slotProps?.canCollapse
              ? h('button', {
                  'type': 'button',
                  'data-testid': 'nav-collapse-btn',
                  'aria-expanded': String(!slotProps.compact),
                  'onClick': () => slotProps.toggleCompact?.(),
                }, slotProps.compact ? '展开导航' : '收起导航')
              : null,
          ],
        ),
      'main': () => h('div', { 'data-testid': 'main-content' }, 'list'),
      'detail': () => h('div', { 'data-testid': 'inline-detail' }, 'detail'),
      'detail-modal': () => h('div', { 'data-testid': 'modal-detail' }, 'detail'),
    }),
})

function mountShell(width: number): { wrapper: VueWrapper, elementWidth: ReturnType<typeof vi.spyOn> } {
  const elementWidth = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(width)
  const options = {
    global: {
      plugins: [
        createPinia(),
        router,
      ],
    },
  }
  const wrapper = mount(shell, { ...options, attachTo: document.body })
  return { wrapper, elementWidth }
}

enableAutoUnmount(afterEach)

afterEach(() => {
  vi.restoreAllMocks()
  StubResizeObserver.instances = []
  localStorage.removeItem('preen.workbench-nav-compact')
  localStorage.removeItem('preen.workbench-nav-compact-mid')
})

async function mountAt(width: number) {
  vi.stubGlobal('ResizeObserver', StubResizeObserver)
  const mounted = mountShell(width)
  await nextTick()
  // The observer fires once after mount, mirroring a real layout settle.
  if (StubResizeObserver.instances.length > 0) {
    StubResizeObserver.instances[0].trigger()
    await nextTick()
  }
  return mounted
}

async function openDrawer(wrapper: VueWrapper) {
  await wrapper.get('[data-testid="workbench-nav-toggle"]').trigger('click')
  await nextTick()
}

describe('workbench container tiers', () => {
  it('shows the inline detail and the full sidebar on a wide container', async () => {
    const { wrapper, elementWidth } = await mountAt(1280)
    expect(wrapper.find('[data-testid="inline-detail"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="modal-detail"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="workbench-nav"]').classes()).toContain('w-[200px]')
    elementWidth.mockRestore()
  })

  it('switches to the modal sheet and starts in the compact icon rail on a mid container', async () => {
    const { wrapper, elementWidth } = await mountAt(800)
    expect(wrapper.find('[data-testid="inline-detail"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="modal-detail"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="workbench-nav"]').classes()).toContain('w-[48px]')
    expect(wrapper.get('[data-testid="nav-content"]').attributes('data-compact')).toBe('true')
    elementWidth.mockRestore()
  })

  it('toggles between the 200px sidebar and 48px compact rail from inside the nav', async () => {
    const { wrapper, elementWidth } = await mountAt(1280)
    const nav = () => wrapper.find('[data-testid="workbench-nav"]')
    const toggle = () => wrapper.get('[data-testid="nav-collapse-btn"]')
    expect(wrapper.find('[data-testid="workbench-nav-toggle"]').exists()).toBe(false)
    expect(nav().classes()).toContain('w-[200px]')

    await toggle().trigger('click')

    expect(nav().classes()).toContain('w-[48px]')
    expect(toggle().attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('[data-testid="nav-content"]').attributes('data-compact')).toBe('true')

    await toggle().trigger('click')

    expect(nav().classes()).toContain('w-[200px]')
    expect(toggle().attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('[data-testid="nav-content"]').attributes('data-compact')).toBe('false')
    elementWidth.mockRestore()
  })

  it('remembers the collapsed sidebar state across route changes and reloads', async () => {
    const first = await mountAt(1280)
    await first.wrapper.get('[data-testid="nav-collapse-btn"]').trigger('click')
    expect(first.wrapper.get('[data-testid="workbench-nav"]').classes()).toContain('w-[48px]')

    // Navigating between workbench pages unmounts and remounts WorkbenchShell:
    // the collapsed compact rail must stay collapsed instead of popping back open.
    first.wrapper.unmount()
    first.elementWidth.mockRestore()

    const reloaded = await mountAt(1280)
    expect(reloaded.wrapper.get('[data-testid="workbench-nav"]').classes()).toContain('w-[48px]')
    expect(reloaded.wrapper.get('[data-testid="nav-content"]').attributes('data-compact')).toBe('true')
    reloaded.elementWidth.mockRestore()
  })

  it('keeps the desktop breadcrumb on the wide and mid tiers', async () => {
    const wide = await mountAt(1280)
    expect(wide.wrapper.find('[data-testid="workbench-context"]').exists()).toBe(false)
    wide.elementWidth.mockRestore()

    const mid = await mountAt(800)
    expect(mid.wrapper.find('[data-testid="workbench-context"]').exists()).toBe(false)
    mid.elementWidth.mockRestore()
  })

  it('never mounts the inline detail and the sheet together', async () => {
    const { wrapper, elementWidth } = await mountAt(1280)
    const inline = wrapper.findAll('[data-testid="inline-detail"]').length
    const modal = wrapper.findAll('[data-testid="modal-detail"]').length
    expect(inline + modal).toBe(1)
    elementWidth.mockRestore()
  })
})

describe('narrow workbench drawer', () => {
  it('replaces the sidebar with a closed drawer, one level at a time', async () => {
    const { wrapper, elementWidth } = await mountAt(420)

    expect(wrapper.find('[data-testid="workbench-nav"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="workbench-nav-drawer"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="modal-detail"]').exists()).toBe(false)

    await openDrawer(wrapper)

    expect(wrapper.find('[data-testid="workbench-nav-drawer"] [data-testid="nav-content"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="workbench-nav-scrim"]').exists()).toBe(true)
    const drawer = wrapper.get('[data-testid="workbench-nav-drawer"]')
    expect(document.getElementById(drawer.attributes('aria-labelledby') ?? '')?.textContent).toBeTruthy()
    expect(document.getElementById(drawer.attributes('aria-describedby') ?? '')?.textContent).toContain('一次展示一层')
    expect(wrapper.get('[data-testid="main-content"]').element.closest('[aria-hidden="true"]')).not.toBeNull()
    elementWidth.mockRestore()
  })

  it('shows the compact context with the fixed parent instead of the full path', async () => {
    const { wrapper, elementWidth } = await mountAt(420)

    const context = wrapper.get('[data-testid="workbench-context"]')
    expect(context.text()).toContain('工作集名')
    expect(context.text()).toContain('转换')
    expect(wrapper.get('[data-testid="workbench-back"]').attributes('href')).toBe('/worksets')
    elementWidth.mockRestore()
  })

  it('closes the drawer when a page selection succeeds', async () => {
    await router.push('/')
    const { wrapper, elementWidth } = await mountAt(420)
    await openDrawer(wrapper)
    expect(wrapper.find('[data-testid="workbench-nav-drawer"]').exists()).toBe(true)

    await router.push('/other')
    await nextTick()
    await nextTick()

    expect(wrapper.find('[data-testid="workbench-nav-drawer"]').exists()).toBe(false)
    elementWidth.mockRestore()
  })

  it('keeps the drawer, the route and the form when the navigation is refused', async () => {
    await router.push('/')
    const { wrapper, elementWidth } = await mountAt(420)
    await openDrawer(wrapper)
    const unblock = router.beforeEach(() => false)
    try {
      await router.push('/other')
      await nextTick()

      expect(router.currentRoute.value.path).toBe('/')
      expect(wrapper.find('[data-testid="workbench-nav-drawer"] [data-testid="nav-content"]').exists()).toBe(true)
    }
    finally {
      unblock()
      elementWidth.mockRestore()
    }
  })

  it('closes the drawer when the page in view is selected again, but not on a fold', async () => {
    await router.push('/')
    const { wrapper, elementWidth } = await mountAt(420)
    await openDrawer(wrapper)

    // A fold control is not a page selection.
    await wrapper.get('[data-testid="fold-action"]').trigger('click')
    await nextTick()
    expect(wrapper.find('[data-testid="workbench-nav-drawer"]').exists()).toBe(true)

    // Selecting the page already in view is still a selection: the route does
    // not change, so nothing else would ever close the drawer.
    await wrapper.get('a[href="/"]').trigger('click')
    await nextTick()
    expect(wrapper.find('[data-testid="workbench-nav-drawer"]').exists()).toBe(false)
    elementWidth.mockRestore()
  })

  it('returns focus to the toggle and closes on Esc', async () => {
    const { wrapper, elementWidth } = await mountAt(420)
    const toggle = wrapper.get('[data-testid="workbench-nav-toggle"]')
    await openDrawer(wrapper)

    await wrapper.get('[data-testid="workbench-nav-drawer"]').trigger('keydown', { key: 'Escape' })
    await nextTick()
    await nextTick()

    expect(wrapper.find('[data-testid="workbench-nav-drawer"]').exists()).toBe(false)
    expect(document.activeElement).toBe(toggle.element)
    elementWidth.mockRestore()
  })
})

import type { VueWrapper } from '@vue/test-utils'
import type { Router } from 'vue-router'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import WorkbenchNav from './WorkbenchNav.vue'

const router: Router = createRouter({
  history: createMemoryHistory(),
  routes: [
    {
      path: '/worksets',
      name: 'worksets',
      component: { template: '<div />' },
    },
    {
      path: '/worksets/:libraryId',
      name: 'workbench-overview',
      component: { template: '<div />' },
    },
    {
      path: '/worksets/:libraryId/conversion',
      name: 'conversion',
      component: { template: '<div />' },
    },
    {
      path: '/worksets/:libraryId/conversion/settings',
      name: 'conversion-settings',
      component: { template: '<div />' },
    },
    {
      path: '/worksets/:libraryId/rename',
      name: 'rename',
      component: { template: '<div />' },
    },
    {
      path: '/worksets/:libraryId/metadata',
      name: 'metadata-refresh',
      component: { template: '<div />' },
    },
  ],
})

interface NavProps {
  libraryName?: string
  compact?: boolean
  canCollapse?: boolean
}

enableAutoUnmount(afterEach)

async function mountNav(path: string, props: NavProps = {}): Promise<VueWrapper> {
  await router.push(path)
  await router.isReady()
  return mount(WorkbenchNav, {
    attachTo: document.body,
    props: {
      libraryId: 'lib-1',
      ...props,
    },
    global: {
      plugins: [
        createPinia(),
        router,
      ],
    },
  })
}

describe('workbench navigation', () => {
  it('renders overview and the numbered pipeline entries', async () => {
    const wrapper = await mountNav('/worksets/lib-1', { libraryName: '8' })

    expect(wrapper.text()).toContain('8')
    expect(wrapper.get('[data-testid="nav-overview"]').text()).toContain('概览')
    expect(wrapper.get('[data-testid="nav-metadata-refresh"]').text()).toContain('01')
    expect(wrapper.get('[data-testid="nav-rename"]').text()).toContain('02')
    expect(wrapper.get('[data-testid="nav-conversion"]').text()).toContain('03')
    expect(wrapper.find('[data-testid="nav-conversion-settings"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="nav-all-worksets"]').attributes('href')).toBe('/worksets')
  })

  it('marks the current page, and keeps conversion active for its carrier routes', async () => {
    const overview = await mountNav('/worksets/lib-1')
    expect(overview.get('[data-testid="nav-overview"]').attributes('aria-current')).toBe('page')
    expect(overview.get('[data-testid="nav-conversion"]').attributes('aria-current')).toBeUndefined()

    const settings = await mountNav('/worksets/lib-1/conversion/settings')
    expect(settings.get('[data-testid="nav-conversion"]').attributes('aria-current')).toBe('page')
  })

  it('navigates directly when pipeline entries are clicked', async () => {
    const wrapper = await mountNav('/worksets/lib-1')
    await wrapper.get('[data-testid="nav-conversion"]').trigger('click')
    await flushPromises()

    expect(router.currentRoute.value.path).toBe('/worksets/lib-1/conversion')
  })

  it('renders compact rail with Folder icon for overview and mechanical 01/02/03 numerals for pipeline', async () => {
    const wrapper = await mountNav('/worksets/lib-1/conversion', {
      compact: true,
      canCollapse: true,
    })

    expect(wrapper.get('[data-testid="nav-overview"]').text()).toBe('')
    expect(wrapper.get('[data-testid="nav-metadata-refresh"]').text()).toBe('01')
    expect(wrapper.get('[data-testid="nav-rename"]').text()).toBe('02')
    expect(wrapper.get('[data-testid="nav-conversion"]').text()).toBe('03')
    expect(wrapper.get('[data-testid="nav-conversion"]').attributes('aria-current')).toBe('page')
    expect(wrapper.get('[data-testid="nav-conversion"]').attributes('aria-label')).toBe('转换')
    expect(wrapper.get('[data-testid="workbench-nav-collapse"]').attributes('aria-expanded')).toBe('false')
  })

  it('emits toggleCompact from the merged collapse control in the nav header', async () => {
    const wrapper = await mountNav('/worksets/lib-1', { canCollapse: true })
    await wrapper.get('[data-testid="workbench-nav-collapse"]').trigger('click')
    expect(wrapper.emitted('toggleCompact')).toHaveLength(1)
  })

  it('asks for a 44px target whenever the pointer is coarse, at any width', async () => {
    const wrapper = await mountNav('/worksets/lib-1', { canCollapse: true })

    expect(wrapper.get('[data-testid="nav-overview"]').classes()).toContain('pointer-coarse:min-h-11')
    const collapse = wrapper.get('[data-testid="workbench-nav-collapse"]').classes().join(' ')
    expect(collapse).toContain('pointer-coarse:min-h-11')
    expect(collapse).toContain('pointer-coarse:min-w-11')
  })
})

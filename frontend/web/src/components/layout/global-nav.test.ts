import { describe, expect, it } from 'vitest'
import { router } from '@/app/router'
import { GLOBAL_NAV, globalNavOwner, navTarget } from './global-nav'

describe('global navigation ownership', () => {
  // The mapping is explicit on purpose: asserting it against the real
  // route table means a renamed or added route fails here instead of silently
  // losing its highlight.
  it('assigns every route inside the application shell to a global entry', () => {
    const named = router.getRoutes().filter(record => typeof record.name === 'string' && record.name !== 'login')
    expect(named.length).toBeGreaterThan(0)
    for (const record of named) {
      expect(globalNavOwner(record.name), String(record.name)).not.toBeNull()
    }
  })

  it('leaves the login page outside global navigation', () => {
    expect(router.resolve('/login').name).toBe('login')
    expect(globalNavOwner('login')).toBeNull()
  })

  it('keeps the work catalog routes under 作品库', () => {
    for (const name of ['works', 'work-detail'] as const) {
      expect(globalNavOwner(name), name).toBe('works')
    }
  })

  it('keeps every workbench route under 工作集', () => {
    for (const name of [
      'worksets',
      'workbench-overview',
      'overview-files',
      'conversion',
      'conversion-member-files',
      'conversion-settings',
      'conversion-member',
      'conversion-member-edit',
      'conversion-batch-edit',
      'conversion-execution',
    ]) {
      expect(globalNavOwner(name), name).toBe('worksets')
    }
  })

  it('has no owner for unknown or missing route names', () => {
    expect(globalNavOwner(undefined)).toBeNull()
    expect(globalNavOwner(Symbol('anonymous'))).toBeNull()
    expect(globalNavOwner('not-a-route')).toBeNull()
  })
})

describe('navTarget', () => {
  const entry = (id: string) => GLOBAL_NAV.find(item => item.id === id)!
  const remembered = '/worksets/lib-1/conversion/m-1/files?filter=warn'

  it('leads an entry to its page when nothing is remembered', () => {
    expect(navTarget(entry('worksets'), {}, 'works', undefined)).toBe('/worksets')
    expect(navTarget(entry('collections'), {}, 'works', undefined)).toBe('/collections')
  })

  it('leads an entry to its remembered address from outside it', () => {
    expect(navTarget(entry('worksets'), {}, 'works', remembered)).toBe(remembered)
    expect(navTarget(entry('worksets'), {}, 'settings', remembered)).toBe(remembered)
    expect(navTarget(entry('collections'), {}, 'worksets', '/collections/c1')).toBe('/collections/c1')
  })

  it('leads an entry to its page while already inside it', () => {
    for (const name of ['worksets', 'conversion-member-files', 'not-found'])
      expect(navTarget(entry('worksets'), {}, name, remembered), name).toBe('/worksets')
    expect(navTarget(entry('collections'), {}, 'collection-detail', '/collections/c1')).toBe('/collections')
  })

  it('still returns 作品库 to the Wall View', () => {
    expect(navTarget(entry('works'), { library: 'lib-b' }, 'worksets', undefined)).toEqual({
      name: 'works',
      query: { library: 'lib-b' },
    })
  })
})

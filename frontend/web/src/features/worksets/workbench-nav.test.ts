import { describe, expect, it } from 'vitest'
import { router } from '@/app/router'
import { workbenchNav, workbenchNavPosition } from './workbench-nav'

describe('workbench navigation definition', () => {
  it('lists overview and the three numbered pipeline operations', () => {
    const nav = workbenchNav('lib-1')

    expect(nav.map(item => item.label)).toEqual(['概览', '识别', '重命名', '转换'])
    expect(nav.map(item => item.code)).toEqual([undefined, '01', '02', '03'])
    expect(nav[2].to).toEqual({
      name: 'rename',
      params: { libraryId: 'lib-1' },
    })
    expect(nav[1].to).toEqual({
      name: 'metadata-refresh',
      params: { libraryId: 'lib-1' },
    })
    expect(nav[0].to).toEqual({
      name: 'workbench-overview',
      params: { libraryId: 'lib-1' },
    })
    expect(nav[3].to).toEqual({
      name: 'conversion',
      params: { libraryId: 'lib-1' },
    })
  })

  it('assigns every workbench route a local position', () => {
    const workbenchRoutes = router
      .getRoutes()
      .filter(record => typeof record.name === 'string' && record.path.startsWith('/worksets/'))
    expect(workbenchRoutes.length).toBeGreaterThan(0)
    for (const record of workbenchRoutes) {
      expect(workbenchNavPosition(record.name), String(record.name)).not.toBeNull()
    }
  })

  it('keeps carrier and settings routes on the conversion list', () => {
    expect(workbenchNavPosition('workbench-overview')).toEqual({ current: 'overview' })
    // A member's file page belongs to its section, never to a section of its own.
    expect(workbenchNavPosition('overview-files')).toEqual({ current: 'overview' })
    expect(workbenchNavPosition('conversion-member-files')).toEqual({ current: 'conversion' })
    expect(workbenchNavPosition('conversion')).toEqual({ current: 'conversion' })
    // Details, settings and the batch editor are carriers of the conversion list, not new pages.
    expect(workbenchNavPosition('conversion-settings')).toEqual({ current: 'conversion' })
    expect(workbenchNavPosition('conversion-member')).toEqual({ current: 'conversion' })
    expect(workbenchNavPosition('conversion-member-edit')).toEqual({ current: 'conversion' })
    expect(workbenchNavPosition('conversion-batch-edit')).toEqual({ current: 'conversion' })

    expect(workbenchNavPosition('rename')).toEqual({ current: 'rename' })
    expect(workbenchNavPosition('metadata-refresh')).toEqual({ current: 'metadata-refresh' })
  })

  it('has no position for routes outside the workbench', () => {
    expect(workbenchNavPosition('worksets')).toBeNull()
    expect(workbenchNavPosition(undefined)).toBeNull()
    expect(workbenchNavPosition(Symbol('anonymous'))).toBeNull()
  })
})

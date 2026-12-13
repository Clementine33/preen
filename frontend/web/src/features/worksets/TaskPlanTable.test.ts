import type { RenameComponent, WorksetMember } from '@/lib/api/types'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import TaskPlanTable from './TaskPlanTable.vue'

const component: RenameComponent = {
  member_id: 'm-1',
  source_name: 'RJ01 old',
  work_code: 'RJ01',
  raw_name: '',
  target_name: '[RJ01] new',
  action: 'rename',
}
const member: WorksetMember = {
  member_id: 'm-1',
  folder_path: '/lib/分类/RJ01 old',
  folder_name: 'RJ01 old',
  rel_path: '分类/RJ01 old',
  dir_id: 'd',
}

describe('taskPlanTable', () => {
  it('shows the shared parent on both lines so a nested rename visibly stays in place', () => {
    const rows = mount(TaskPlanTable, {
      props: {
        components: [component],
        members: [member],
      },
    }).findAll('li')
    expect(rows).toHaveLength(1)
    const oldLine = rows[0].get('[data-testid="plan-source"]')
    const newLine = rows[0].get('[data-testid="plan-target"]')
    expect(oldLine.text()).toContain('分类/RJ01 old')
    expect(newLine.text()).toBe('↘ 分类/[RJ01] new')
  })

  it('draws no parent for a top-level folder', () => {
    const top = { ...member, rel_path: 'RJ01 old' }
    const wrapper = mount(TaskPlanTable, {
      props: {
        components: [component],
        members: [top],
      },
    })
    expect(wrapper.get('[data-testid="plan-target"]').text()).toBe('↘ [RJ01] new')
  })

  it('lists only the proposals of the chosen tab', () => {
    const blocked: RenameComponent = {
      ...component,
      member_id: 'm-2',
      action: 'blocked',
      reason_code: 'TARGET_EXISTS',
    }
    const quiet: RenameComponent = { ...component, member_id: 'm-3', action: 'noop' }
    const followed: RenameComponent = {
      ...component,
      member_id: 'm-4',
      action: 'noop',
      observed_name: 'x',
    }
    const all = [component, blocked, quiet, followed]
    const ids = (tab: 'rename' | 'blocked' | 'noop') =>
      mount(TaskPlanTable, {
        props: { components: all, tab },
      }).findAll('li').length
    expect([
      ids('rename'),
      ids('blocked'),
      ids('noop'),
    ]).toEqual([1, 1, 1])
  })

  it('says so when the tab is empty', () => {
    const wrapper = mount(TaskPlanTable, {
      props: {
        components: [component],
        tab: 'blocked',
      },
    })
    expect(wrapper.find('li').exists()).toBe(false)
    expect(wrapper.find('[data-testid="plan-empty"]').exists()).toBe(true)
  })
})

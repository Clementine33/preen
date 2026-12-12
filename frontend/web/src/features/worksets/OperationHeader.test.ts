import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import OperationHeader from './OperationHeader.vue'

const base = {
  title: '8',
  libraryName: '8',
  operation: null,
  counts: null,
  validationState: null,
  revisionLabel: null,
  generating: false,
  canGenerate: false,
  executeBlocked: null,
  canceling: false,
  busy: false,
}

describe('operationHeader', () => {
  it('does not repeat the title as the library name', () => {
    expect(mount(OperationHeader, { props: base }).findAll('p.truncate')).toHaveLength(0)
    const other = mount(OperationHeader, {
      props: { ...base, libraryName: 'Lib' },
    })
    expect(other.get('p.truncate').text()).toBe('Lib')
  })

  it('exposes global settings next to the library title and reflects active state', async () => {
    const wrapper = mount(OperationHeader, {
      props: { ...base, settingsOpen: true },
    })
    const btn = wrapper.get('[data-testid="open-conversion-settings"]')
    expect(btn.text()).toContain('全局设置')
    expect(btn.attributes('aria-pressed')).toBe('true')
    await btn.trigger('click')
    expect(wrapper.emitted('open-settings')).toHaveLength(1)
  })
})

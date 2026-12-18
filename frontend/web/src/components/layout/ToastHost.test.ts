import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useToast } from '@/composables/use-toast'
import ToastHost from './ToastHost.vue'

enableAutoUnmount(afterEach)

describe('toastHost', () => {
  it('shows one toast at a time, a new one replacing the old', async () => {
    const wrapper = mount(ToastHost, { attachTo: document.body })
    const toast = useToast()
    toast.show({ text: '一' })
    await flushPromises()
    toast.show({ text: '二' })
    await flushPromises()
    const texts = [
      ...document.body.querySelectorAll('[data-testid="toast"]'),
    ].map(e => e.textContent)
    expect(texts).toHaveLength(1)
    expect(texts[0]).toBe('二')
    wrapper.unmount()
  })

  it('runs the action and closes', async () => {
    const wrapper = mount(ToastHost, { attachTo: document.body })
    const run = vi.fn()
    useToast().show({
      text: '已移除',
      action: { label: '撤销', run },
    })
    await flushPromises()
    document.body.querySelector<HTMLElement>('[data-testid="toast-action"]')!.click()
    await flushPromises()
    expect(run).toHaveBeenCalledOnce()
    expect(document.body.querySelector('[data-testid="toast"]')).toBeNull()
    wrapper.unmount()
  })

  it('moves the viewport into a lent host, then back to the body', async () => {
    const wrapper = mount(ToastHost, { attachTo: document.body })
    const toast = useToast()
    const dialog = document.body.appendChild(document.createElement('dialog'))
    toast.host.value = dialog
    toast.show({ text: '已添加到 收藏' })
    await flushPromises()
    expect(dialog.querySelector('[data-testid="toast"]')?.textContent).toBe('已添加到 收藏')

    toast.host.value = null
    await flushPromises()
    expect(dialog.querySelector('.app-toast-viewport')).toBeNull()
    expect(document.body.querySelector('[data-testid="toast"]')?.textContent).toBe('已添加到 收藏')
    wrapper.unmount()
    dialog.remove()
  })
})

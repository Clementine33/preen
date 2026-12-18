import type { UpdateCheck } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { useToast } from '@/composables/use-toast'
import { apiClientKey } from '@/lib/api/client'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import { saveUpdateNotice, useUpdateNotice } from './use-update-notice'

enableAutoUnmount(afterEach)

const AVAILABLE: UpdateCheck = { state: 'available', latest_version: 'v0.3.0', release_url: 'https://example.test/releases/v0.3.0' }

function mountNotice(getUpdateCheck: () => Promise<UpdateCheck>) {
  return mount(defineComponent({
    setup: () => useUpdateNotice(),
    template: '<div />',
  }), {
    global: {
      plugins: [
        installTestQueryPlugin(),
      ],
      provide: {
        [apiClientKey as symbol]: apiStub({
          getUpdateCheck: vi.fn(getUpdateCheck),
        }),
      },
    },
  })
}

beforeEach(() => {
  localStorage.clear()
  useToast().current.value = null
})
afterEach(() => vi.unstubAllGlobals())

describe('useUpdateNotice', () => {
  it('announces a new version on every launch, even after its action was taken', async () => {
    mountNotice(async () => AVAILABLE)
    await flushPromises()

    const toast = useToast().current.value
    expect(toast?.text).toBe('发现新版本 v0.3.0')
    expect(toast?.action?.label).toBe('查看')

    const open = vi.fn()
    vi.stubGlobal('open', open)
    toast!.action!.run()
    expect(open).toHaveBeenCalledWith('https://example.test/releases/v0.3.0', '_blank', 'noopener,noreferrer')

    useToast().current.value = null
    mountNotice(async () => AVAILABLE)
    await flushPromises()
    expect(useToast().current.value?.text).toBe('发现新版本 v0.3.0')
  })

  it('stays silent while turned off and speaks again once turned back on', async () => {
    saveUpdateNotice(false)
    mountNotice(async () => AVAILABLE)
    await flushPromises()
    expect(useToast().current.value).toBeNull()

    saveUpdateNotice(true)
    mountNotice(async () => AVAILABLE)
    await flushPromises()
    expect(useToast().current.value?.text).toBe('发现新版本 v0.3.0')
  })

  it.each<UpdateCheck>([
    { state: 'none' },
    { state: 'checking' },
  ])('shows nothing while the state is $state', async (state) => {
    mountNotice(async () => state)
    await flushPromises()
    expect(useToast().current.value).toBeNull()
  })

  it('polls while checking and announces once the check settles', async () => {
    vi.useFakeTimers()
    try {
      const getUpdateCheck = vi.fn<() => Promise<UpdateCheck>>()
        .mockResolvedValueOnce({ state: 'checking' })
        .mockResolvedValue(AVAILABLE)
      mountNotice(getUpdateCheck)
      await vi.advanceTimersByTimeAsync(0)
      expect(getUpdateCheck).toHaveBeenCalledTimes(1)
      expect(useToast().current.value).toBeNull()

      await vi.advanceTimersByTimeAsync(5000)
      expect(getUpdateCheck).toHaveBeenCalledTimes(2)
      expect(useToast().current.value?.text).toBe('发现新版本 v0.3.0')

      // Settled: no more polling.
      await vi.advanceTimersByTimeAsync(30000)
      expect(getUpdateCheck).toHaveBeenCalledTimes(2)
    }
    finally {
      vi.useRealTimers()
    }
  })
})

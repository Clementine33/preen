import type { IntakeLedger, IntakeRun, Library } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClientKey } from '@/lib/api/client'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import IntakeCard from './IntakeCard.vue'

const library: Library = {
  id: 'lib-1',
  name: 'Archive',
  root_path: '/music',
  created_at: '',
  updated_at: '',
  last_scan_at: null,
  last_scan_status: 'completed',
  last_scan_error: '',
  intake_metadata_refresh: false,
  intake_rename: false,
  intake_enabled_at: null,
  storage_class: 'hdd',
}

function item(n: number, over: Partial<IntakeLedger['items'][number]> = {}): IntakeLedger['items'][number] {
  return {
    copy_id: `c-${n}`,
    work_code: `RJ0000000${n}`,
    rel_path: `RJ0000000${n} album`,
    step: 'rename',
    reason_code: 'TARGET_EXISTS',
    updated_at: '2026-01-01T00:00:00Z',
    ...over,
  }
}

async function mountCard(ledger: IntakeLedger, lib: Library = library, overrides: object = {}) {
  const api = apiStub({
    getIntakeLedger: vi.fn().mockResolvedValue(ledger),
    ...overrides,
  } as never)
  const wrapper = mount(IntakeCard, {
    props: { library: lib },
    attachTo: document.body,
    global: {
      plugins: [
        createPinia(),
        installTestQueryPlugin(),
      ],
      provide: { [apiClientKey as symbol]: api },
    },
  })
  await flushPromises()
  return { wrapper, api }
}

afterEach(() => document.body.replaceChildren())
enableAutoUnmount(afterEach)

describe('intake card', () => {
  it('is hidden with no ledger rows and both switches off', async () => {
    const { wrapper, api } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: null,
    })
    expect(api.getIntakeLedger).toHaveBeenCalledWith('lib-1', { limit: 20, page: 1 }, expect.anything())
    expect(wrapper.find('[data-testid="intake-card"]').exists()).toBe(false)
  })

  it('shows with a switch on even when the ledger is empty', async () => {
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: null,
    }, { ...library, intake_rename: true })
    expect(wrapper.get('[data-testid="intake-counts"]').text()).toBe('待处理 0 · 需注意 0')
    expect(wrapper.find('[data-testid="intake-attention-row"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="intake-ignore-attention"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="intake-ignore-pending"]').attributes('disabled')).toBeDefined()
  })

  it('shows with ledger rows while the switches are off, listing attention copies', async () => {
    const { wrapper } = await mountCard({
      pending: 2,
      attention: 2,
      items: [
        item(1),
        item(2, { step: null, reason_code: null }),
      ],
      run: null,
    })
    expect(wrapper.get('[data-testid="intake-counts"]').text()).toBe('待处理 2 · 需注意 2')
    const rows = wrapper.findAll('[data-testid="intake-attention-row"]')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('RJ00000001 album')
    expect(rows[0].text()).toContain('重命名')
    expect(rows[0].text()).toContain('TARGET_EXISTS')
    expect(rows[1].text()).not.toContain('TARGET_EXISTS')
  })

  it('ignores one copy without asking', async () => {
    const { wrapper, api } = await mountCard({
      pending: 0,
      attention: 1,
      items: [
        item(1),
      ],
      run: null,
    })
    await wrapper.get('[data-testid="intake-ignore-one"]').trigger('click')
    await flushPromises()
    expect(api.ignoreIntakeCopy).toHaveBeenCalledWith('lib-1', 'c-1')
    // The card refetches the ledger afterwards.
    expect(api.getIntakeLedger).toHaveBeenCalledTimes(2)
  })

  it.each([
    ['intake-ignore-attention', 'attention'],
    ['intake-ignore-pending', 'pending'],
  ] as const)('confirms before %s ignores a whole state', async (button, state) => {
    const { wrapper, api } = await mountCard({
      pending: 3,
      attention: 1,
      items: [
        item(1),
      ],
      run: null,
    })
    await wrapper.get(`[data-testid="${button}"]`).trigger('click')
    await flushPromises()
    expect(api.ignoreIntakeState).not.toHaveBeenCalled()

    ;(document.body.querySelector('[data-testid="intake-confirm-ignore"]') as HTMLElement).click()
    await flushPromises()
    expect(api.ignoreIntakeState).toHaveBeenCalledWith('lib-1', state)
  })

  it('pages the attention list', async () => {
    const getIntakeLedger = vi.fn(async (_id: string, page: { page: number }) => ({
      pending: 0,
      attention: 21,
      items: [
        item(page.page),
      ],
    }))
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 21,
      items: [],
      run: null,
    }, library, { getIntakeLedger })
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('1 / 2')
    expect(wrapper.get('[data-testid="intake-prev"]').attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="intake-next"]').trigger('click')
    await flushPromises()
    expect(getIntakeLedger).toHaveBeenLastCalledWith('lib-1', { limit: 20, page: 2 }, expect.anything())
    expect(wrapper.get('[data-testid="intake-page"]').text()).toBe('2 / 2')
    expect(wrapper.get('[data-testid="intake-next"]').attributes('disabled')).toBeDefined()
  })

  const run = (over: Partial<IntakeRun>): IntakeRun => ({
    result: 'running',
    reason_code: null,
    workset_id: 'ws-1234567890abc',
    step: 'metadata_refresh',
    phase: 'executing',
    done: 3,
    total: 10,
    passed: 0,
    attention: 0,
    deferred: 0,
    started_at: '2026-01-01T00:00:00Z',
    finished_at: null,
    ...over,
  })

  it('shows the running step and progress, and polls the ledger while it runs', async () => {
    vi.useFakeTimers()
    try {
      const getIntakeLedger = vi.fn().mockResolvedValue({
        pending: 3,
        attention: 0,
        items: [],
        run: run({}),
      })
      const { wrapper } = await mountCard({
        pending: 3,
        attention: 0,
        items: [],
        run: null,
      }, library, { getIntakeLedger })
      expect(wrapper.get('[data-testid="intake-running"]').text()).toBe('入库整理进行中 · 刮削 · 执行 3/10')
      expect(wrapper.find('[data-testid="intake-last-run"]').exists()).toBe(false)
      const before = getIntakeLedger.mock.calls.length
      await vi.advanceTimersByTimeAsync(3200)
      expect(getIntakeLedger.mock.calls.length).toBeGreaterThan(before)

      getIntakeLedger.mockResolvedValue({
        pending: 0,
        attention: 0,
        items: [],
        run: run({
          result: 'succeeded',
          phase: null,
          passed: 3,
          finished_at: '2026-01-01T00:05:00Z',
        }),
      })
      await vi.advanceTimersByTimeAsync(1600)
      expect(wrapper.find('[data-testid="intake-running"]').exists()).toBe(false)
      const settled = getIntakeLedger.mock.calls.length
      await vi.advanceTimersByTimeAsync(5000)
      expect(getIntakeLedger.mock.calls.length).toBe(settled)
    }
    finally {
      vi.useRealTimers()
    }
  })

  it('shows the latest run summary with its result, reason and workset', async () => {
    const { wrapper } = await mountCard({
      pending: 1,
      attention: 0,
      items: [],
      run: run({
        result: 'refused',
        reason_code: 'RECORD_COVERS_PENDING',
        phase: null,
        finished_at: '2026-01-01T00:00:01Z',
      }),
    })
    const text = wrapper.get('[data-testid="intake-last-run"]').text()
    expect(text).toContain('已拒绝')
    expect(text).toContain('当前工作集仍有封面在下载')
    expect(text).toContain('ws-123456789')
    expect(wrapper.find('[data-testid="intake-running"]').exists()).toBe(false)
  })

  it('shows the settled counts of a succeeded run, and the card for a run alone', async () => {
    const { wrapper } = await mountCard({
      pending: 0,
      attention: 0,
      items: [],
      run: run({
        result: 'succeeded',
        phase: null,
        passed: 2,
        attention: 1,
        deferred: 0,
        finished_at: '2026-01-01T00:00:01Z',
      }),
    })
    expect(wrapper.get('[data-testid="intake-last-run"]').text()).toContain('通过 2 · 需注意 1 · 待重试 0')
  })
})

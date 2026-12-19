import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClientKey } from '@/lib/api/client'
import { useLibraryUiStore } from '@/stores/library-ui'
import { useWorkDetailStore } from '@/stores/work-detail'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import { sampleWorkContent } from '@/test/work-content-fixture'
import { makeWorkDetail } from '@/test/work-fixture'
import { workDetailTestRouter } from '@/test/work-router'
import WorkDeck from './WorkDeck.vue'

/**
 * The deck's data-driven contracts: set chips carry
 * aria-pressed, filmstrip thumbs aria-current, the R18 veil hatches every
 * set but the cover's, and the corner tick flips to the colophon reverse.
 * The shrink-wrap geometry is jsdom-blind and covered by e2e.
 */

const RJ = 'RJ01000001'

async function mountDeck() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useWorkDetailStore()
  store.bind(RJ, sampleWorkContent(RJ))
  const api = apiStub({
    getWork: vi.fn().mockResolvedValue(makeWorkDetail({ nsfw: true })),
  } as never)
  // Attached so isVisible() sees v-show: jsdom only computes styles for attached nodes.
  const wrapper = mount(WorkDeck, {
    attachTo: document.body,
    global: {
      plugins: [
        pinia,
        await workDetailTestRouter(),
        installTestQueryPlugin(),
      ],
      provide: { [apiClientKey as symbol]: api },
    },
  })
  await flushPromises()
  return { wrapper, store }
}

beforeEach(() => {
  vi.clearAllMocks()
})
// The filmstrip scheduler keeps timers; unmounting drains them.
enableAutoUnmount(afterEach)

describe('workDeck', () => {
  it('marks the active set chip and the current thumb', async () => {
    const { wrapper, store } = await mountDeck()
    const chips = wrapper.findAll('.chip')
    const reveal = vi.fn()
    chips[1].element.scrollIntoView = reveal
    expect(chips.length).toBe(store.sets.length)
    expect(chips[0].attributes('aria-pressed')).toBe('true')
    // The cover set (表紙) carries three images.
    const thumbs = wrapper.findAll('.thumb')
    expect(thumbs).toHaveLength(3)
    expect(thumbs[0].attributes('aria-current')).toBe('true')
    await thumbs[1].trigger('click')
    expect(store.idx).toBe(1)
    expect(wrapper.findAll('.thumb')[1].attributes('aria-current')).toBe('true')
    await chips[1].trigger('click')
    expect(store.set).toBe(1)
    expect(store.idx).toBe(0)
    await flushPromises()
    expect(reveal).toHaveBeenCalledWith({ block: 'nearest', inline: 'nearest' })
  })

  it('labels the root image-set chip as 封面 and keeps it usable', async () => {
    const { wrapper, store } = await mountDeck()
    const content = structuredClone(sampleWorkContent(RJ))
    const root = content.copies[0].tree!
    const image = store.sets[0].files[0]
    root.name = 'RJ01000001 very long root folder name'
    root.children.push({ ...image, name: 'root.jpg', rel_path: 'root.jpg' })
    store.bind(RJ, content)
    await flushPromises()
    const chip = wrapper.findAll('.chip')[0]
    expect(chip.text()).toBe('封面1')
    expect(chip.get('.jp').text()).toBe('封面')
    expect(chip.attributes('title')).toBe('根目录图片')
    expect(chip.attributes('aria-label')).toBe('根目录图片，1 张')
    store.showSet(1)
    await flushPromises()
    await chip.trigger('click')
    expect(store.currentFile?.rel_path).toBe('root.jpg')
    expect(wrapper.findAll('.chip')[0].attributes('aria-pressed')).toBe('true')
  })

  it('flips to the reverse and back by the corner tick', async () => {
    const { wrapper, store } = await mountDeck()
    expect(wrapper.get('[aria-label="Plate deck"] .strip .strip-name').text()).toBe('PLATE')
    await wrapper.get('.tick.br').trigger('click')
    expect(store.flipped).toBe(true)
    expect(wrapper.get('[aria-label="Plate deck"] .strip .strip-name').text()).toBe('REVERSE')
    // The back face carries the compact colophon.
    expect(wrapper.find('.face.back .colo').exists()).toBe(true)
    await wrapper.get('.tick.br').trigger('click')
    expect(store.flipped).toBe(false)
  })

  it('hatches every set, cover included, behind the R18 veil and reveals for the visit', async () => {
    const { wrapper, store } = await mountDeck()
    useLibraryUiStore().toggleVeil()
    await flushPromises()
    expect(wrapper.get('.face.front').classes()).toContain('veil')
    store.showSet(1)
    await flushPromises()
    const front = wrapper.get('.face.front')
    expect(front.classes()).toContain('veil')
    // Clicking the hatch reveals every R18 image for the rest of the visit.
    await front.trigger('click')
    expect(store.unveiled).toBe(true)
    await flushPromises()
    expect(wrapper.get('.face.front').classes()).not.toContain('veil')
  })

  it('never hatches a work without the R18 flag', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const store = useWorkDetailStore()
    store.bind(RJ, sampleWorkContent(RJ))
    useLibraryUiStore().toggleVeil()
    store.showSet(1)
    const api = apiStub({
      getWork: vi.fn().mockResolvedValue(makeWorkDetail({ nsfw: false })),
    } as never)
    const wrapper = mount(WorkDeck, {
      global: {
        plugins: [
          pinia,
          await workDetailTestRouter(),
          installTestQueryPlugin(),
        ],
        provide: { [apiClientKey as symbol]: api },
      },
    })
    await flushPromises()
    expect(wrapper.get('.face.front').classes()).not.toContain('veil')
  })

  it('steps with the arrows clamped at the set ends', async () => {
    const { wrapper, store } = await mountDeck()
    store.step(999)
    await flushPromises()
    expect(store.idx).toBe(store.sets[0].files.length - 1)
    // The next arrow hides at the end; prev remains.
    expect(wrapper.find('.step.next').isVisible()).toBe(false)
  })

  it('still frames an image the scan never measured', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const store = useWorkDetailStore()
    const content = sampleWorkContent(RJ)
    const cover = content.copies[0].tree!.children.find(node => node.name === '表紙')
    if (!cover || !('children' in cover))
      throw new Error('fixture has a cover set')
    for (const item of cover.children) Object.assign(item, { width: null, height: null })
    store.bind(RJ, content)
    const api = apiStub({
      getWork: vi.fn().mockResolvedValue(makeWorkDetail()),
    } as never)
    const wrapper = mount(WorkDeck, {
      global: {
        plugins: [
          pinia,
          await workDetailTestRouter(),
          installTestQueryPlugin(),
        ],
        provide: { [apiClientKey as symbol]: api },
      },
    })
    await flushPromises()
    store.step(1)
    await flushPromises()
    expect(wrapper.get('.specimen').attributes('style')).not.toContain('width: 0px')
  })
  it('replaces image blobs and original URLs when the version or copy changes', async () => {
    let serial = 0
    const create = vi.spyOn(URL, 'createObjectURL').mockImplementation(() => `blob:thumb-${++serial}`)
    const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    const pinia = createPinia()
    setActivePinia(pinia)
    const store = useWorkDetailStore()
    const content = structuredClone(sampleWorkContent(RJ))
    store.bind(RJ, content)
    const api = apiStub({
      getWork: vi.fn().mockResolvedValue(makeWorkDetail()),
      getWorkThumb: vi.fn().mockResolvedValue(new Blob(['png'])),
      workFileUrl: vi.fn((ref, version) => `/content/${ref.copyId}/${ref.relPath}?v=${version}`),
    })
    const wrapper = mount(WorkDeck, {
      global: {
        plugins: [
          pinia,
          await workDetailTestRouter(),
          installTestQueryPlugin(),
        ],
        provide: { [apiClientKey as symbol]: api },
      },
    })
    await flushPromises()
    const oldThumb = wrapper.get('.thumb').attributes('style')
    expect(oldThumb).toContain('blob:thumb-1')
    const updated = structuredClone(content)
    const cover = updated.copies[0].tree!.children.find(entry => entry.name === '表紙')!
    if (!('children' in cover))
      throw new Error('cover directory missing')
    Object.assign(cover.children[0], { thumb_v: 'new', width: 1000, height: 500 })
    store.bind(RJ, updated)
    await flushPromises()
    expect(revoke).toHaveBeenCalledWith('blob:thumb-1')
    expect(wrapper.get('.thumb').attributes('style')).not.toBe(oldThumb)
    expect(wrapper.get('.face.front').attributes('style')).toContain('?v=new')
    expect(api.getWorkThumb).toHaveBeenCalledWith(expect.objectContaining({ copyId: 'copy-a' }), expect.any(Number), 'new', expect.any(AbortSignal))
    const beforeCopy = wrapper.get('.thumb').attributes('style')
    const nextCopy = structuredClone(updated)
    nextCopy.copies[0].copy_id = 'copy-new'
    store.bind(RJ, nextCopy)
    await flushPromises()
    expect(wrapper.get('.thumb').attributes('style')).not.toBe(beforeCopy)
    expect(api.workFileUrl).toHaveBeenLastCalledWith(expect.objectContaining({ copyId: 'copy-new' }), 'new')
    wrapper.unmount()
    expect(revoke).toHaveBeenCalledTimes(create.mock.calls.length)
    vi.restoreAllMocks()
  })

  it('does not cache a late old-copy response under the newly bound copy', async () => {
    let finish!: (blob: Blob) => void
    let serial = 0
    vi.spyOn(URL, 'createObjectURL').mockImplementation(() => `blob:late-${++serial}`)
    const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    const pinia = createPinia()
    setActivePinia(pinia)
    const store = useWorkDetailStore()
    const content = structuredClone(sampleWorkContent(RJ))
    store.bind(RJ, content)
    const thumbs = vi.fn().mockResolvedValue(new Blob(['new']))
    thumbs.mockImplementationOnce(() => new Promise<Blob>((resolve) => { finish = resolve }))
    const api = apiStub({
      getWork: vi.fn().mockResolvedValue(makeWorkDetail()),
      getWorkThumb: thumbs,
    })
    const wrapper = mount(WorkDeck, {
      global: {
        plugins: [
          pinia,
          await workDetailTestRouter(),
          installTestQueryPlugin(),
        ],
        provide: { [apiClientKey as symbol]: api },
      },
    })
    await flushPromises()
    // Resolve just before the reactive watcher runs for a new copy: the
    // request's key must still name the old copy even in this narrow interval.
    finish(new Blob(['old']))
    const next = structuredClone(content)
    next.copies[0].copy_id = 'copy-new'
    store.bind(RJ, next)
    await flushPromises()
    expect(thumbs.mock.calls.filter(([ref]) => ref.copyId === 'copy-new')).toHaveLength(3)
    expect(wrapper.get('.thumb').classes()).not.toContain('pending')
    wrapper.unmount()
    expect(revoke).toHaveBeenCalledTimes(serial)
    vi.restoreAllMocks()
  })
})

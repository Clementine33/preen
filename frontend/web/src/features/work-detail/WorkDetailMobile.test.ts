import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useToast } from '@/composables/use-toast'
import { apiClientKey } from '@/lib/api/client'
import { useLibraryUiStore } from '@/stores/library-ui'
import { usePlayerStore } from '@/stores/player'
import { useWorkDetailStore } from '@/stores/work-detail'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import { sampleWorkContent } from '@/test/work-content-fixture'
import { makeWorkDetail } from '@/test/work-fixture'
import { workDetailTestRouter } from '@/test/work-router'
import WorkDetailMobile from './WorkDetailMobile.vue'

const RJ = 'RJ01000001'

async function mountMobile(opts: { attach?: boolean, nsfw?: boolean, veil?: boolean } = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useWorkDetailStore()
  const player = usePlayerStore()
  const libraryUi = useLibraryUiStore()
  if (opts.veil)
    libraryUi.veil = true
  const api = apiStub({
    getWork: vi.fn().mockResolvedValue(makeWorkDetail({ nsfw: opts.nsfw ?? false })),
    getWorkContent: vi.fn(async (rj: string) => sampleWorkContent(rj)),
    getWorkText: vi.fn().mockResolvedValue('[00:01]第一句\n[00:10]第二句'),
  } as never)
  store.bind(RJ, sampleWorkContent(RJ), ref => api.workFileUrl(ref))
  const router = await workDetailTestRouter()
  const work = makeWorkDetail({
    rj: RJ,
    title: 'とても長い作品タイトル（闲置时不显示）',
    nsfw: opts.nsfw ?? false,
  })
  const wrapper = mount(WorkDetailMobile, {
    ...(opts.attach
      ? {
          attachTo: document.body.appendChild(document.createElement('div')),
        }
      : {}),
    props: { work, rj: RJ },
    global: {
      plugins: [
        pinia,
        router,
        installTestQueryPlugin(),
      ],
      provide: { [apiClientKey as symbol]: api },
    },
  })
  await flushPromises()
  return { wrapper, store, player }
}

afterEach(() => {
  vi.useRealTimers()
  document.body.innerHTML = ''
})
enableAutoUnmount(afterEach)

describe('workDetailMobile', () => {
  it('uses unified page-head and hides any work title in the bottom bar when idle', async () => {
    const { wrapper, player } = await mountMobile()
    expect(wrapper.find('header.page-head').exists()).toBe(true)
    expect(wrapper.find('header.page-head .m-back svg').exists()).toBe(true)
    expect(wrapper.get('.bl-title').text()).toBe('')

    player.play(RJ, [
      {
        title: '01_導入',
        source: { src: '/a.mp3', durationSec: 120, format: 'MP3' },
      },
    ])
    await wrapper.vm.$nextTick()
    expect(wrapper.get('.bl-title').text()).toBe('01_導入')
    expect(wrapper.get('.bl-count').text()).toBe('01/01')
  })

  it('opens bottom dialog sheet in LRC mode, resets lrcMode across close paths, and returns to LISTEN', async () => {
    const { wrapper, store } = await mountMobile({ attach: true })
    store.startTrack(1)
    await flushPromises()

    expect(wrapper.find('.art-frame').exists()).toBe(true)
    const sheet = wrapper.get('dialog.m-sheet')
    expect(sheet.attributes('open')).toBeUndefined()

    const switchBtn = wrapper.findAll('.m-mini-btn').find(b => b.text() === '切换 LRC')!
    await switchBtn.trigger('click')
    await flushPromises()

    expect(sheet.attributes('open')).toBeDefined()
    expect(store.lrcMode).toBe(true)
    expect(wrapper.find('main.m-main').attributes('inert')).toBeUndefined()
    expect(wrapper.find('main.m-main').attributes('aria-hidden')).toBeUndefined()

    // Closing via button resets lrcMode and closes the native dialog.
    await wrapper.get('.sheet-close').trigger('click')
    await flushPromises()
    expect(sheet.attributes('open')).toBeUndefined()
    expect(store.lrcMode).toBe(false)

    // Backdrop click on the <dialog> element itself closes it.
    await switchBtn.trigger('click')
    await flushPromises()
    expect(sheet.attributes('open')).toBeDefined()
    await sheet.trigger('click')
    await flushPromises()
    expect(sheet.attributes('open')).toBeUndefined()
    expect(store.lrcMode).toBe(false)

    // Native <dialog> close event (e.g. Escape) syncs sheetOpen and resets lrcMode.
    await switchBtn.trigger('click')
    await flushPromises()
    expect(sheet.attributes('open')).toBeDefined()
    await sheet.trigger('close')
    await flushPromises()
    expect(sheet.attributes('open')).toBeUndefined()
    expect(store.lrcMode).toBe(false)

    // Picking an LRC row pairs it, closes the sheet, and stays on 歌词.
    await switchBtn.trigger('click')
    await flushPromises()
    const rows = wrapper.findAll('.tracks-pane .trk')
    expect(rows.length).toBe(store.lrcFiles.length)
    await rows[1].trigger('click')
    await flushPromises()

    expect(sheet.attributes('open')).toBeUndefined()
    expect(store.lrcMode).toBe(false)
    expect(store.pairs[1]).toBe(store.lrcFiles[1].rel_path)
    expect(wrapper.get('.stage-tab[aria-pressed="true"]').text()).toContain('歌词')
  })

  it('syncs store.leaf across stage tabs and FILES sheet picks', async () => {
    const { wrapper, store } = await mountMobile()
    const sheet = wrapper.get('dialog.m-sheet')

    await wrapper.findAll('.stage-tab').find(b => b.text().includes('台本'))!.trigger('click')
    await flushPromises()
    expect(store.leaf).toBe('script')
    expect(store.scriptSeen).toBe(true)
    expect(store.activeTxt).toBe('はじめにお読みください.txt')

    await wrapper.findAll('.stage-tab').find(b => b.text().includes('画册'))!.trigger('click')
    await flushPromises()
    expect(store.leaf).toBe('colophon')

    await wrapper.findAll('.stage-tab').find(b => b.text().includes('台本'))!.trigger('click')
    await flushPromises()
    expect(store.leaf).toBe('script')

    await wrapper.findAll('.m-mini-btn').find(b => b.text() === '目录切换')!.trigger('click')
    await wrapper.vm.$nextTick()
    expect(sheet.attributes('open')).toBeDefined()
    expect(wrapper.find('.m-sheet .files-pane').exists()).toBe(true)

    // Pick root txt file to switch to READ and shut the sheet.
    await wrapper.findAll('.files-pane .row:not(.dir)').find(r => r.text().includes('はじめにお読みください.txt'))!.trigger('click')
    await flushPromises()
    expect(sheet.attributes('open')).toBeUndefined()
    expect(store.leaf).toBe('script')
    expect(wrapper.get('.stage-tab[aria-pressed="true"]').text()).toContain('台本')

    // Reopen FILES sheet, enter 表紙 dir, click an image to jump back to plate.
    await wrapper.findAll('.m-sheet-btn').find(b => b.text() === '文件')!.trigger('click')
    await wrapper.vm.$nextTick()
    await wrapper.findAll('.files-pane .row.dir').find(r => r.text().includes('表紙'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('.files-pane .row:not(.dir)')[0].trigger('click')
    await flushPromises()

    expect(sheet.attributes('open')).toBeUndefined()
    expect(store.leaf).toBe('colophon')
    expect(wrapper.get('.stage-tab[aria-pressed="true"]').text()).toContain('画册')
  })

  it('uses native button for LISTEN artwork and toggles viewer or veil', async () => {
    const { wrapper, store } = await mountMobile({ nsfw: true, veil: true })
    store.startTrack(1)
    await flushPromises()

    const artBtn = wrapper.get('button.art-img')
    expect(artBtn.attributes('type')).toBe('button')
    expect(artBtn.text()).toContain('SHOW')

    await artBtn.trigger('click')
    expect(store.unveiled).toBe(true)
    expect(store.viewerOpen).toBe(false)

    await artBtn.trigger('click')
    expect(store.viewerOpen).toBe(true)

    await wrapper.findAll('.m-mini-btn').find(b => b.text().includes('收起画册'))!.trigger('click')
    expect(wrapper.find('.art-frame').exists()).toBe(false)

    await wrapper.findAll('.m-mini-btn').find(b => b.text().includes('展开画册'))!.trigger('click')
    expect(wrapper.find('.art-frame').exists()).toBe(true)
  })

  it('resets readGauge and closes open sheet when rj changes', async () => {
    const { wrapper, store } = await mountMobile()
    await wrapper.findAll('.stage-tab').find(b => b.text().includes('台本'))!.trigger('click')
    await flushPromises()

    wrapper.findComponent({ name: 'LeafScript' }).vm.$emit('progress', '42%')
    await wrapper.vm.$nextTick()
    expect(wrapper.get('.read-gauge').text()).toBe('42%')

    await wrapper.findAll('.m-sheet-btn').find(b => b.text() === '信息')!.trigger('click')
    expect(wrapper.get('dialog.m-sheet').attributes('open')).toBeDefined()

    const nextRj = 'RJ02000002'
    store.bind(nextRj, sampleWorkContent(nextRj))
    await wrapper.setProps({
      rj: nextRj,
      work: makeWorkDetail({ rj: nextRj }),
    })
    await flushPromises()

    expect(wrapper.get('dialog.m-sheet').attributes('open')).toBeUndefined()
    await wrapper.findAll('.stage-tab').find(b => b.text().includes('台本'))!.trigger('click')
    await flushPromises()
    // The new script may already report its own progress; only the old work's value is wrong.
    expect(wrapper.get('.read-gauge').text()).not.toBe('42%')
  })

  it('lends the open sheet to the toast host and takes it back on close', async () => {
    const { wrapper } = await mountMobile()
    const { host } = useToast()
    expect(host.value).toBeNull()

    await wrapper.findAll('.m-sheet-btn').find(b => b.text() === '信息')!.trigger('click')
    await flushPromises()
    expect(host.value).toBe(wrapper.get('dialog.m-sheet').element)

    await wrapper.get('.sheet-close').trigger('click')
    await flushPromises()
    expect(host.value).toBeNull()
  })

  it('keeps focus on the stage tabs when an image pick unmounts the sheet opener', async () => {
    const { wrapper } = await mountMobile({ attach: true })
    await wrapper.findAll('.stage-tab').find(b => b.text().includes('台本'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('.m-mini-btn').find(b => b.text() === '目录切换')!.trigger('click')
    await flushPromises()
    await wrapper.findAll('.files-pane .row.dir').find(r => r.text().includes('表紙'))!.trigger('click')
    await flushPromises()

    const row = wrapper.findAll('.files-pane .row:not(.dir)')[0]
    ;(row.element as HTMLElement).focus()
    await row.trigger('click')
    await flushPromises()

    const plateTab = wrapper.findAll('.stage-tab').find(b => b.text().includes('画册'))!
    expect(plateTab.attributes('aria-pressed')).toBe('true')
    expect(document.activeElement).toBe(plateTab.element)
  })
})

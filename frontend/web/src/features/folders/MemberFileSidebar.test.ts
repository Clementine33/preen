import type { MemberTreeResponse, TreeNode } from '@/lib/api/types'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiClientKey } from '@/lib/api/client'
import { desktopAdapterKey } from '@/lib/desktop/desktop-adapter'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import { makeWorkDetail } from '@/test/work-fixture'
import MemberFileSidebar from './MemberFileSidebar.vue'

const DIR_ID = 'a1b2c3d4e5f60718293a4b5c6d7e8f90'

const treeFixture: TreeNode = {
  name: 'RJ01000001 albumA',
  path: '/music/circle/RJ01000001 albumA',
  rel_path: '',
  type: 'dir',
  format: '',
  bitrate: null,
  children: [
    {
      name: 'WAV',
      path: '/music/circle/RJ01000001 albumA/WAV',
      rel_path: 'WAV',
      type: 'dir',
      format: '',
      bitrate: null,
      children: [
        {
          name: '01.flac',
          path: '/music/circle/RJ01000001 albumA/WAV/01.flac',
          rel_path: 'WAV/01.flac',
          type: 'file',
          format: 'audio/flac',
          bitrate: 900000,
          size: 2 * 1024 * 1024,
        },
        {
          name: '02.flac',
          path: '/music/circle/RJ01000001 albumA/WAV/02.flac',
          rel_path: 'WAV/02.flac',
          type: 'file',
          format: 'audio/flac',
          bitrate: 900000,
          size: 1024 * 1024,
        },
      ],
    },
    {
      name: 'cover.jpg',
      path: '/music/circle/RJ01000001 albumA/cover.jpg',
      rel_path: 'cover.jpg',
      type: 'file',
      format: 'image/jpeg',
      bitrate: null,
      size: 512,
    },
    {
      name: 'script.txt',
      path: '/music/circle/RJ01000001 albumA/script.txt',
      rel_path: 'script.txt',
      type: 'file',
      format: 'text/plain',
      bitrate: null,
      size: 128,
    },
    {
      name: 'bonus.mp4',
      path: '/music/circle/RJ01000001 albumA/bonus.mp4',
      rel_path: 'bonus.mp4',
      type: 'file',
      format: 'video/mp4',
      bitrate: null,
      size: 256,
    },
  ],
}

async function mountSidebar(options: {
  response?: MemberTreeResponse
  work?: ReturnType<typeof makeWorkDetail> | null
  inDrawer?: boolean
  openFolder?: (path: string) => Promise<void>
  renameMemberFolder?: ReturnType<typeof vi.fn>
  props?: Record<string, unknown>
} = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const response: MemberTreeResponse = options.response ?? {
    tree: treeFixture,
    dir_id: DIR_ID,
    member_path: 'circle/RJ01000001 albumA',
    rj: 'RJ01000001',
  }
  const api = apiStub({
    getMemberTree: vi.fn().mockResolvedValue(response),
    getWork: vi.fn(async () => {
      if (!options.work)
        throw new Error('404')
      return options.work
    }) as never,
    workFileUrl: (() => '/cover.jpg') as never,
    ...(options.renameMemberFolder
      ? { renameMemberFolder: options.renameMemberFolder as never }
      : {}),
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/',
        component: { template: '<div />' },
      },
      {
        path: '/works/:rj',
        name: 'work-detail',
        component: { template: '<div />' },
      },
    ],
  })
  await router.push('/')
  await router.isReady()

  const wrapper = mount(MemberFileSidebar, {
    props: {
      libraryId: 'lib-1',
      dirId: DIR_ID,
      rootPath: '/music',
      ...(options.inDrawer !== undefined
        ? { inDrawer: options.inDrawer }
        : {}),
      ...options.props,
    },
    global: {
      plugins: [
        pinia,
        router,
        installTestQueryPlugin(),
      ],
      provide: {
        [apiClientKey as symbol]: api,
        [desktopAdapterKey as symbol]: {
          platform: 'browser',
          lyricsWindow: false,
          openLyricsWindow: async () => null,
          resolveApi: async () => ({ baseUrl: '', token: null }),
          ...(options.openFolder
            ? { openFolder: options.openFolder }
            : {}),
        },
      },
    },
  })
  await flushPromises()
  return { wrapper, api }
}

describe('memberFileSidebar', () => {
  it('shows the plate WorkCard and INVENTORY telemetry for a bound work', async () => {
    const { wrapper } = await mountSidebar({
      work: makeWorkDetail({
        nsfw: false,
        local_cover: {
          copy_id: 'c',
          rel_path: 'cover.jpg',
          version: '1',
          thumb_v: 't',
        },
      }),
    })

    const card = wrapper.get('[data-testid="member-work-card"]')
    expect(card.classes()).toContain('plate')
    expect(card.text()).toContain('RJ01000001')
    expect(wrapper.find('[data-testid="folder-dossier-card"]').exists()).toBe(false)

    expect(wrapper.get('[data-testid="inventory-plate"]').text()).toContain('2 音频')
    expect(wrapper.get('[data-testid="inventory-size"]').text()).toBe('3.0MB')
    expect(wrapper.get('[data-testid="inventory-files"]').text()).toBe('5')
    expect(wrapper.get('[data-testid="inventory-dirs"]').text()).toBe('1')
    expect(wrapper.get('[data-testid="inventory-formats"]').text()).toMatch(/FLAC 2[\s\S]*IMG 1[\s\S]*VID 1[\s\S]*TXT 1/)
    expect(wrapper.find('[data-testid="inventory-path"]').exists()).toBe(false)
  })

  it('falls back to the FOLDER plate for unbound directories and supports opening in file manager', async () => {
    const openFolder = vi.fn(async () => {})
    const { wrapper } = await mountSidebar({
      response: {
        tree: treeFixture,
        dir_id: DIR_ID,
        member_path: 'circle/unbound',
        rj: null,
      },
      work: null,
      openFolder,
    })

    expect(wrapper.find('[data-testid="member-work-card"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="folder-dossier-card"]').text()).toContain('FOLDER')
    expect(wrapper.get('[data-testid="folder-dossier-name"]').text()).toBe('RJ01000001 albumA')
    await wrapper.get('[data-testid="folder-path-open"]').trigger('click')
    expect(openFolder).toHaveBeenCalledWith('/music/circle/unbound')
  })

  it('shows empty directory message when tree has no entries and drops outer padding inside drawer', async () => {
    const { wrapper } = await mountSidebar({
      response: {
        tree: { ...treeFixture, name: 'empty', children: [] },
        dir_id: DIR_ID,
        member_path: 'empty',
        rj: null,
      },
      inDrawer: true,
    })

    expect(wrapper.get('[data-testid="member-file-sidebar"]').classes()).not.toContain('p-4')
    expect(wrapper.get('[data-testid="inventory-formats"]').text()).toContain('空目录')
    expect(wrapper.get('[data-testid="inventory-files"]').text()).toBe('0')
    expect(wrapper.get('[data-testid="inventory-dirs"]').text()).toBe('0')
  })

  it('renames the folder inline and hands the page its new dir_id', async () => {
    const renameMemberFolder = vi.fn().mockResolvedValue({ dir_id: 'new-dir', member_path: 'circle/RJ01000001 renamed' })
    const { wrapper } = await mountSidebar({ work: null, renameMemberFolder })

    await wrapper.get('[data-testid="folder-rename"]').trigger('click')
    // Outer spaces are dropped rather than refused as INVALID_NAME.
    await wrapper.get('[data-testid="folder-rename-input"]').setValue('  RJ01000001 renamed ')
    await wrapper.get('[data-testid="folder-rename-save"]').trigger('submit')
    await flushPromises()

    expect(renameMemberFolder).toHaveBeenCalledWith('lib-1', DIR_ID, 'RJ01000001 renamed')
    expect(wrapper.emitted('renamed')).toEqual([
      ['new-dir'],
    ])
  })

  it('keeps the typed name and explains a refused rename', async () => {
    const renameMemberFolder = vi.fn().mockRejectedValue({ code: 'NAME_CODE_INVALID', message: 'x' })
    const { wrapper } = await mountSidebar({ work: null, renameMemberFolder })

    await wrapper.get('[data-testid="folder-rename"]').trigger('click')
    await wrapper.get('[data-testid="folder-rename-input"]').setValue('no code')
    await wrapper.get('[data-testid="folder-rename-save"]').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[data-testid="folder-rename-error"]').text()).toContain('名称须恰好包含一个作品号')
    expect((wrapper.get('[data-testid="folder-rename-input"]').element as HTMLInputElement).value).toBe('no code')
    expect(wrapper.emitted('renamed')).toBeUndefined()
  })

  it('asks the page for workset writes and disables adding a folder already in it', async () => {
    const { wrapper } = await mountSidebar({
      work: null,
      props: { hasWorkset: true, inWorkset: true },
    })

    await wrapper.get('[data-testid="folder-new-workset"]').trigger('click')
    expect(wrapper.emitted('newWorkset')).toHaveLength(1)
    const append = wrapper.get('[data-testid="folder-append-workset"]')
    expect(append.text()).toBe('已在工作集中')
    expect(append.attributes('disabled')).toBeDefined()

    await wrapper.setProps({ inWorkset: false })
    await wrapper.get('[data-testid="folder-append-workset"]').trigger('click')
    expect(wrapper.emitted('appendWorkset')).toHaveLength(1)
  })
})

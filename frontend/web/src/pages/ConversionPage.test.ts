import type { EditTarget } from '@/features/worksets/draft-intents'
import type { Operation, Workset } from '@/lib/api/types'
import { VueQueryPlugin } from '@tanstack/vue-query'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { useToast } from '@/composables/use-toast'
import { apiClientKey } from '@/lib/api/client'
import { desktopAdapterKey } from '@/lib/desktop/desktop-adapter'
import { queryKeys } from '@/queries/query-keys'
import { useWorksetEditorStore } from '@/stores/workset-editor'
import { useWorksetUiStore } from '@/stores/workset-ui'
import { apiStub } from '@/test/api-stub'
import { createTestQueryClient } from '@/test/query-client'
import ConversionPage from './ConversionPage.vue'

const counts = {
  members: 2,
  changed: 2,
  unmet_targets: 0,
  blocked: 0,
  unchanged: 0,
}
const operation: Operation = {
  workset_id: 'ws',
  operation_type: 'conversion',
  version: 1,
  planning_state: 'planned',
  current_revision: {
    plan_id: 'plan',
    revision_index: 1,
    created_at: '',
    status: 'ok',
    summary_reason: '',
    counts,
    validation_state: 'stale',
    stale: true,
  },
  active_generation: null,
  latest_generation: null,
  active_execution: null,
  latest_execution: null,
}
const workset: Workset = {
  workset_id: 'ws',
  title: 'test',
  version: 1,
  library: { library_id: 'lib', name: 'lib', root_path: '/music' },
  members: ['a', 'b'].map(name => ({
    member_id: name,
    folder_path: `/music/${name}`,
    folder_name: name,
    rel_path: name,
    dir_id: name,
  })),
  created_at: '',
  updated_at: '',
}
function revision(selectedStale = false, blockedMember = '') {
  return {
    plan_id: 'plan',
    counts,
    execution: null,
    task: {
      kind: 'conversion',
      schema_version: 1,
      payload: { summary: {} },
    },
    members: ['a', 'b'].map(name => ({
      member_id: name,
      excluded: false,
      input: name === 'b' || selectedStale
        ? 'stale'
        : 'valid',
      has_components: true,
      ...(name === blockedMember
        ? {
            task: {
              status: 'blocked',
              matched: {
                applicable: true,
                blocked: true,
                unmet: false,
                changes: false,
              },
              unmatched: {
                applicable: false,
                blocked: false,
                unmet: false,
                changes: false,
              },
            },
          }
        : {}),
    })),
  }
}
async function page(getRevision = vi.fn().mockResolvedValue(revision()), blocked = 0, queryClient = createTestQueryClient(), limit: { max?: number, excluded?: string[], startGeneration?: () => Promise<never> } = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/worksets/:libraryId/conversion', name: 'conversion', component: ConversionPage },
      {
        path: '/overview',
        name: 'workbench-overview',
        component: { template: '<div />' },
      },
    ],
  })
  await router.push('/worksets/lib/conversion')
  const api = apiStub({
    saveOperationDraft: vi.fn().mockResolvedValue({ ...operation, version: 2 }),
    getCurrentRecord: vi.fn().mockResolvedValue({ workset }),
    getWorkset: vi.fn().mockResolvedValue(workset),
    getOperation: vi.fn().mockResolvedValue({
      ...operation,
      max_participants: limit.max,
      current_revision: {
        ...operation.current_revision,
        counts: { ...counts, blocked },
      },
    }),
    getOperationDraft: vi.fn().mockResolvedValue({
      version: 1,
      document: {
        schema_version: 1,
        no_effect_tags: [],
        matched: {},
        unmatched: {},
        members: (limit.excluded ?? []).map(member_id => ({ member_id, excluded: true })),
      },
    }),
    getRevision,
    ...(limit.startGeneration
      ? { startGeneration: limit.startGeneration }
      : {}),
  })
  const wrapper = mount(ConversionPage, {
    global: {
      plugins: [
        createPinia(),
        router,
        [
          VueQueryPlugin,
          { queryClient },
        ],
      ],
      provide: { [apiClientKey as symbol]: api },
      stubs: {
        WorkbenchShell: { template: '<div><slot name="main" tier="wide" /></div>' },
        WorkbenchNav: true,
        MemberList: true,
        OperationHeader: {
          props: ['executeBlocked', 'canGenerate'],
          emits: ['generate'],
          template: '<div data-testid="full-reason"><button data-testid="gen" @click="$emit(\'generate\')" />{{ executeBlocked }}<i data-testid="can-generate">{{ canGenerate }}</i></div>',
        },
      },
    },
  })
  await flushPromises()
  useWorksetUiStore().toggleMember('a')
  await flushPromises()
  return wrapper
}
describe('selected conversion execution', () => {
  it('allows a fresh selected root when an unselected root is stale', async () => {
    const wrapper = await page()
    expect(wrapper.get('[data-testid="full-reason"]').text()).toContain('输入已变化')
    expect(wrapper.get('[data-testid="execute-selected"]').attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })
  it('blocks stale selected roots', async () => {
    const wrapper = await page(vi.fn().mockResolvedValue(revision(true)))
    expect(wrapper.get('[data-testid="execute-selected"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
  it('ignores blocked components of unselected members but blocks on a selected one', async () => {
    // Only member `a` is selected; the plan-wide blocked count is 1 either way.
    for (const [blockedMember, disabled] of [
      ['b', false],
      ['a', true],
    ] as const) {
      const wrapper = await page(vi.fn().mockResolvedValue(revision(false, blockedMember)), 1)
      expect(wrapper.get('[data-testid="execute-selected"]').attributes('disabled') !== undefined).toBe(disabled)
      wrapper.unmount()
    }
  })
  it('refreshes same-plan member input and selected execution after returning past the TTL', async () => {
    vi.useFakeTimers({
      toFake: ['Date'],
    })
    try {
      const client = createTestQueryClient()
      const getRevision = vi.fn().mockResolvedValue(revision())
      const first = await page(getRevision, 0, client)
      expect(first.get('[data-testid="execute-selected"]').attributes('disabled')).toBeUndefined()
      first.unmount()
      vi.advanceTimersByTime(60_001)
      getRevision.mockResolvedValue(revision(true))
      const returned = await page(getRevision, 0, client)
      expect(getRevision).toHaveBeenCalledTimes(2)
      expect(client.getQueryData<{ members: { input: string }[] }>(queryKeys.worksets.revision('ws', 'conversion', 'plan'))?.members[0]?.input).toBe('stale')
      expect(returned.get('[data-testid="execute-selected"]').attributes('disabled')).toBeDefined()
      expect(returned.get('[data-testid="execute-selected"]').attributes('title')).toContain('输入已变化')
      returned.unmount()
    }
    finally {
      vi.useRealTimers()
    }
  })
  it('waits for revision detail instead of guessing from the summary', async () => {
    const wrapper = await page(vi.fn(() => new Promise(() => {})))
    expect(wrapper.get('[data-testid="execute-selected"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="execute-selected"]').attributes('title')).toContain('加载中')
    wrapper.unmount()
  })
})

describe('conversion editing status', () => {
  it.each<EditTarget>([
    { kind: 'member', memberId: 'a' },
    {
      kind: 'batch',
      memberIds: ['a', 'b'],
    },
  ])(
    'hides the $kind editing status after applying changes',
    async (target) => {
      const wrapper = await page()
      const editor = useWorksetEditorStore()
      editor.open({
        worksetId: 'ws',
        operation: 'conversion',
        target,
        baseVersion: 1,
        baseDocument: {
          schema_version: 1,
          no_effect_tags: [],
          matched: {},
          unmatched: {},
          members: [],
        },
      })
      editor.setUnit('no_effect_tags', {
        intent: 'set',
        value: ['tag'],
      })
      await flushPromises()
      expect(wrapper.get('[data-testid="edit-session-bar"]').text()).toContain('有未应用修改')
      await wrapper.get('[data-testid="apply-session"]').trigger('click')
      await flushPromises()
      expect(editor.isDirty).toBe(false)
      expect(editor.session?.baseVersion).toBe(2)
      expect(wrapper.find('[data-testid="edit-session-bar"]').exists()).toBe(false)
      wrapper.unmount()
    },
  )
})

describe('participation limit', () => {
  it('announces and disables generation above the limit, excluded members not counted', async () => {
    useToast().current.value = null
    const over = await page(undefined, 0, undefined, { max: 1 })
    expect(over.get('[data-testid="participation-count"]').text()).toContain('参与 2 个文件夹，超过单次转换上限 1 个')
    expect(over.get('[data-testid="participation-count"]').text()).toContain('批量修改')
    expect(useToast().current.value?.text).toContain('超过单次转换上限 1 个')
    expect(over.get('[data-testid="can-generate"]').text()).toBe('false')
    over.unmount()
    useToast().current.value = null
    const within = await page(undefined, 0, undefined, {
      max: 1,
      excluded: ['b'],
    })
    expect(within.find('[data-testid="participation-count"]').exists()).toBe(false)
    expect(useToast().current.value).toBeNull()
    expect(within.get('[data-testid="can-generate"]').text()).toBe('true')
    within.unmount()
  })
  it('maps a TOO_MANY_PARTICIPANTS refusal to guidance', async () => {
    const startGeneration = vi.fn().mockRejectedValue({ code: 'TOO_MANY_PARTICIPANTS', message: 'raw' })
    const wrapper = await page(undefined, 0, undefined, { startGeneration })
    await wrapper.get('[data-testid="gen"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="generate-error"]').text()).toContain('批量修改')
    wrapper.unmount()
  })
  it('shows nothing when the task declares no limit', async () => {
    const wrapper = await page()
    expect(wrapper.find('[data-testid="participation-count"]').exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('member files', () => {
  it('puts the folder dossier beside the files, without folder actions, and opens it as a drawer below wide', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: '/worksets/:libraryId/conversion',
          name: 'conversion',
          component: ConversionPage,
          children: [
            {
              path: ':memberId/files',
              name: 'conversion-member-files',
              component: {
                emits: ['openSidebar'],
                template: '<button data-testid="files" @click="$emit(\'openSidebar\')" />',
              },
            },
          ],
        },
        {
          path: '/overview',
          name: 'workbench-overview',
          component: { template: '<div />' },
        },
      ],
    })
    await router.push('/worksets/lib/conversion/b/files')
    const api = apiStub({
      getCurrentRecord: vi.fn().mockResolvedValue({ workset }),
      getWorkset: vi.fn().mockResolvedValue(workset),
      getOperation: vi.fn().mockResolvedValue(operation),
      getRevision: vi.fn().mockResolvedValue(revision()),
      getOperationDraft: vi.fn().mockResolvedValue({
        version: 1,
        document: {
          schema_version: 1,
          no_effect_tags: [],
          matched: {},
          unmatched: {},
          members: [],
        },
      }),
    })
    // Through a root view, as the app mounts it: the page's own view is the child's.
    const wrapper = mount({ template: '<RouterView />' }, {
      global: {
        plugins: [
          createPinia(),
          router,
          [
            VueQueryPlugin,
            {
              queryClient: createTestQueryClient(),
            },
          ],
        ],
        provide: { [apiClientKey as symbol]: api },
        stubs: {
          WorkbenchShell: { template: '<div><slot name="main" tier="mid" /><aside data-testid="detail"><slot name="detail" /></aside><slot name="detail-modal" /></div>' },
          WorkbenchNav: true,
          MemberList: true,
          OperationHeader: true,
          ExecutionDetailPage: true,
          MemberFileSidebar: {
            props: ['dirId', 'folderActions', 'inDrawer'],
            template: '<i data-testid="dossier" :data-dir="dirId" :data-actions="String(folderActions)" :data-drawer="String(!!inDrawer)" />',
          },
          Sheet: {
            props: ['open'],
            template: '<div v-if="open" data-testid="drawer"><slot /></div>',
          },
        },
      },
    })
    await flushPromises()

    const inline = wrapper.get('[data-testid="detail"] [data-testid="dossier"]')
    expect(inline.attributes('data-dir')).toBe('b')
    expect(inline.attributes('data-actions')).toBe('false')
    expect(wrapper.find('[data-testid="drawer"]').exists()).toBe(false)

    await wrapper.get('[data-testid="files"]').trigger('click')
    expect(wrapper.get('[data-testid="drawer"] [data-testid="dossier"]').attributes('data-drawer')).toBe('true')
  })
})

describe('narrow workbench carrier and dock', () => {
  afterEach(() => vi.restoreAllMocks())

  async function mountNarrow(
    path: string,
    hasRecord = true,
  ) {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(420)
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: '/worksets/:libraryId/conversion',
          name: 'conversion',
          component: ConversionPage,
          children: [
            {
              path: 'execution',
              name: 'conversion-execution',
              meta: { carrier: true, title: '执行结果' },
              component: { template: '<div data-testid="child-exec" />' },
            },
            {
              path: 'settings',
              name: 'conversion-settings',
              meta: { carrier: true, title: '转换全局设置' },
              component: { template: '<div data-testid="child-settings" />' },
            },
            {
              path: ':memberId',
              name: 'conversion-member',
              meta: { carrier: true, title: '文件夹详情' },
              component: { template: '<div data-testid="child-member" />' },
            },
          ],
        },
        {
          path: '/worksets/:libraryId',
          name: 'workbench-overview',
          component: { template: '<div />' },
        },
        {
          path: '/worksets',
          name: 'worksets',
          component: { template: '<div />' },
        },
      ],
    })
    await router.push(path)
    await router.isReady()
    const api = apiStub({
      getCurrentRecord: vi.fn().mockResolvedValue({
        workset: hasRecord ? workset : null,
      }),
      getWorkset: vi.fn().mockResolvedValue(workset),
      getOperation: vi.fn().mockResolvedValue(operation),
      getRevision: vi.fn().mockResolvedValue(revision()),
      getOperationDraft: vi.fn().mockResolvedValue({
        version: 1,
        document: {
          schema_version: 1,
          no_effect_tags: [],
          matched: {},
          unmatched: {},
          members: [],
        },
      }),
    })
    const wrapper = mount({ template: '<RouterView />' }, {
      global: {
        plugins: [
          createPinia(),
          router,
          [
            VueQueryPlugin,
            {
              queryClient: createTestQueryClient(),
            },
          ],
        ],
        provide: {
          [apiClientKey as symbol]: api,
          [desktopAdapterKey as symbol]: {
            platform: 'browser',
            lyricsWindow: false,
            openLyricsWindow: async () => null,
            resolveApi: async () => ({ baseUrl: '', token: null }),
          },
        },
        stubs: {
          WorkbenchNav: true,
          MemberList: { template: '<div data-testid="member-list-stub" />' },
          ExecutionDetailPage: true,
        },
      },
    })
    await flushPromises()
    return { wrapper, router }
  }

  it('switches between execution and global settings tabs inside the narrow inline cabin', async () => {
    const { wrapper, router } = await mountNarrow('/worksets/lib/conversion')
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('conversion-execution')
    expect(wrapper.find('[data-testid="workbench-cabin-inline"] [data-testid="child-exec"]').exists()).toBe(true)

    await wrapper.get('[data-testid="cabin-tab-settings"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('conversion-settings')
    expect(wrapper.find('[data-testid="workbench-cabin-inline"] [data-testid="child-settings"]').exists()).toBe(true)
  })

  it('shows no-record when visiting /conversion/execution directly with no active workset', async () => {
    const { wrapper } = await mountNarrow('/worksets/lib/conversion/execution', false)
    expect(wrapper.find('[data-testid="no-record"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="workbench-cabin-inline"]').exists()).toBe(false)
  })

  it('returns to the originating member detail route after toggling cabin from member detail', async () => {
    const { wrapper, router } = await mountNarrow('/worksets/lib/conversion/a')
    expect(wrapper.find('[data-testid="child-member"]').exists()).toBe(true)

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('conversion-execution')

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('conversion-member')
    expect(router.currentRoute.value.params.memberId).toBe('a')
  })

  it('renders narrow batch-toolbar inside bottom slot when members are selected', async () => {
    const { wrapper } = await mountNarrow('/worksets/lib/conversion')
    useWorksetUiStore().toggleMember('a')
    await flushPromises()
    const toolbar = wrapper.get('[data-testid="batch-toolbar"]')
    expect(toolbar.text()).toContain('已选 1 个文件夹')
    expect(wrapper.find('[data-testid="workbench-bottom-dock"]').exists()).toBe(true)
  })
})

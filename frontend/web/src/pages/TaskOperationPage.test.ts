import type { VueWrapper } from '@vue/test-utils'
import type { Router } from 'vue-router'
import type { ApiClientContract, ExecutionView, MemberConclusion, MetadataComponent, Operation, OperationType, RenameComponent, Workset } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import TaskToastHost from '@/components/layout/TaskToastHost.vue'
import { useTaskToast } from '@/composables/use-task-toast'
import { apiClientKey } from '@/lib/api/client'
import { apiStub } from '@/test/api-stub'
import { installTestQueryPlugin } from '@/test/query-client'
import TaskOperationPage from './TaskOperationPage.vue'

enableAutoUnmount(afterEach)

/**
 * The rename and metadata refresh pages (ADR 0012): one component on two
 * routes, reading the record, settings and frozen plan of its operation.
 *
 * jsdom has no layout, so every element reports a fixed box instead; the
 * shell measures a wide container, so the cabin is its detail column.
 */
beforeEach(() => {
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(560)
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(800)
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1400)
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
  const toast = useTaskToast()
  while (toast.current.value) toast.dismiss(toast.current.value.id)
})

const workset: Workset = {
  workset_id: 'ws-1',
  title: 'T',
  version: 1,
  library: { library_id: 'lib-1', name: 'Lib', root_path: '/music' },
  members: [
    {
      member_id: 'm-1',
      folder_path: '/music/a',
      folder_name: 'a',
      rel_path: 'a',
      dir_id: 'd-a',
    },
  ],
  updated_at: '',
  created_at: '',
}

function operationOf(type: OperationType): Operation {
  return {
    workset_id: 'ws-1',
    operation_type: type,
    version: 3,
    planning_state: 'planned',
    current_revision: {
      plan_id: 'p-1',
      revision_index: 1,
      created_at: '',
      status: 'ready',
      summary_reason: '',
      counts: {
        members: 1,
        changed: 1,
        unmet_targets: 0,
        blocked: 0,
        unchanged: 0,
      },
      validation_state: 'valid',
      stale: false,
    },
    active_generation: null,
    latest_generation: null,
    active_execution: null,
    latest_execution: null,
  }
}

const COMMON = {
  rename: { template: '[{rj}] {title}' },
  metadata_refresh: { mode: 'fill_missing', locale: 'ja-jp', download_cover: true },
}
const COMPONENTS: { rename: RenameComponent[], metadata_refresh: MetadataComponent[] } = {
  rename: [
    {
      member_id: 'm-1',
      source_name: 'a',
      work_code: 'RJ01',
      raw_name: '',
      target_name: '[RJ01] Title',
      action: 'rename',
    },
  ],
  metadata_refresh: [
    {
      member_id: 'm-1',
      target: {
        copy_id: 'c',
        rj: 'RJ01',
        library_root: '/music',
        rel_path: 'a',
        identity: '',
      },
      action: 'refresh',
    },
  ],
}

function revisionMembers(components: (RenameComponent | MetadataComponent)[]) {
  return components.map(task => ({
    member_id: task.member_id,
    excluded: false,
    input: 'valid',
    has_components: true,
    task,
  } satisfies MemberConclusion<RenameComponent | MetadataComponent>))
}

/** The filing each Task freezes for a member (the server's `category`). */
function categoryOf(task: RenameComponent | MetadataComponent): string {
  if ('target' in task)
    return task.action
  return task.action === 'noop'
    ? 'unchanged'
    : task.action
}

/** A revision read as the server answers it: counts of every category, and the asked one's first `limit`. */
function revisionOf(
  members: ReturnType<typeof revisionMembers>,
  read?: { category: string, limit: number },
  extra: Record<string, unknown> = {},
) {
  const filed = members.map(member => ({
    ...member,
    ...(member.task && !member.excluded
      ? {
          category: categoryOf(member.task),
        }
      : {}),
  }))
  const category_counts: Record<string, number> = {}
  for (const member of filed) {
    if (member.category)
      category_counts[member.category] = (category_counts[member.category] ?? 0) + 1
  }
  const asked = read
    ? filed.filter(member => member.category === read.category)
    : filed
  return {
    plan_id: 'p-1',
    task: { kind: 'rename', schema_version: 1, payload: {} },
    category_counts,
    ...(read
      ? { category_total: asked.length }
      : {}),
    members: read
      ? asked.slice(0, read.limit)
      : filed,
    execution: null,
    ...extra,
  }
}

function pageApi(overrides: Partial<ApiClientContract> = {}): ApiClientContract {
  return apiStub({
    getCurrentRecord: vi.fn().mockResolvedValue({ workset }),
    getWorkset: vi.fn().mockResolvedValue(workset),
    getOperation: vi.fn(async (_id: string, type: OperationType) => operationOf(type)),
    getOperationDraft: vi.fn(async (_id: string, type: OperationType) => ({
      workset_id: 'ws-1',
      operation_type: type,
      version: 3,
      schema_version: 1,
      document: { schema_version: 1, common: COMMON[type as 'rename'], members: [] },
      updated_at: '',
    })) as never,
    getRevision: vi.fn(async (_id: string, type: OperationType, _plan: string, _signal: unknown, read?: { category: string, limit: number }) =>
      revisionOf(revisionMembers(COMPONENTS[type as 'rename']), read, {
        task: { kind: type, schema_version: 1, payload: {} },
      })) as never,
    getTaskSettings: vi.fn(async (type: OperationType) => ({ settings: COMMON[type as 'rename'], etag: '"e1"' })) as never,
    saveTaskSettings: vi.fn(async (_type: OperationType, settings: unknown) => ({ settings, etag: '"e2"' })) as never,
    saveOperationDraft: vi.fn(async () => operationOf('metadata_refresh')),
    startExecution: vi.fn().mockReturnValue(new Promise(() => {})),
    ...overrides,
  })
}

async function mountPage(
  path: string,
  overrides: Partial<ApiClientContract> = {},
): Promise<{ wrapper: VueWrapper, api: ApiClientContract, router: Router }> {
  const api = pageApi(overrides)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/worksets/:libraryId',
        name: 'workbench-overview',
        component: { template: '<div />' },
      },
      {
        path: '/worksets/:libraryId/rename',
        name: 'rename',
        component: TaskOperationPage,
        props: { operation: 'rename' },
      },
      {
        path: '/worksets/:libraryId/metadata',
        name: 'metadata-refresh',
        component: TaskOperationPage,
        props: { operation: 'metadata_refresh' },
      },
      {
        path: '/worksets',
        name: 'worksets',
        component: { template: '<div />' },
      },
      {
        path: '/worksets/:libraryId/conversion',
        name: 'conversion',
        component: { template: '<div />' },
      },
      {
        path: '/worksets/:libraryId/conversion/settings',
        name: 'conversion-settings',
        component: { template: '<div />' },
      },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount({
    components: { TaskToastHost },
    template: '<RouterView /><TaskToastHost />',
  }, {
    global: {
      plugins: [
        createPinia(),
        router,
        installTestQueryPlugin(),
      ],
      provide: { [apiClientKey as symbol]: api },
    },
  })
  await flushPromises()
  return { wrapper, api, router }
}

describe('task operation page', () => {
  it.each(['rename', 'metadata_refresh'] as const)('shows authoritative %s details after its stream ends', async (operation) => {
    const view: ExecutionView = {
      execution_id: 'e-1',
      workset_id: 'ws-1',
      operation_type: operation,
      plan_id: 'p-1',
      status: 'running',
      total_components: 2,
      completed_components: 0,
      total_operations: 2,
      completed_operations: 0,
      current_root: '',
      current_component_id: '',
      current_phase: '',
      components: [],
      error_code: '',
      error_message: '',
      started_at: '',
      finished_at: '',
      created_at: '',
    }
    const { wrapper } = await mountPage(`/worksets/lib-1/${operation === 'rename'
      ? 'rename'
      : 'metadata'}`, {
      getOperation: vi.fn().mockResolvedValue({
        ...operationOf(operation),
        active_execution: view,
      }),
      getExecution: vi.fn().mockResolvedValue({
        ...view,
        status: 'failed',
        completed_components: 2,
        completed_operations: 1,
      }),
      streamExecutionEvents: vi.fn(() => ({
        async* [Symbol.asyncIterator]() {
          yield { type: 'execution_snapshot' as const, data: view }
          yield {
            type: 'failed' as const,
            data: { execution_id: 'e-1', error_code: 'FAILED', error_message: 'Failed' },
          }
        },
      })),
      getExecutionCovers: vi.fn().mockResolvedValue({
        items: [],
        counts: {
          pending: 0,
          running: 0,
          succeeded: 0,
          skipped: 0,
          failed: 0,
          canceled: 0,
        },
      }),
    })
    expect(wrapper.get('[data-testid="execution-status"]').text()).toBe('失败')
    expect(wrapper.find('[data-testid="execution-progress"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps Task identity and polled progress when the same page instance switches from rename to metadata', async () => {
    vi.useFakeTimers()
    const view = (operation: OperationType, id: string, done = 0): ExecutionView => ({
      execution_id: id,
      workset_id: 'ws-1',
      operation_type: operation,
      plan_id: 'p-1',
      status: 'running',
      total_components: 3,
      completed_components: done,
      total_operations: 3,
      completed_operations: done,
      current_root: '',
      current_component_id: '',
      current_phase: '',
      components: [],
      error_code: '',
      error_message: '',
      started_at: '',
      finished_at: '',
      created_at: '',
    })
    let finishRename!: () => void
    const renameStream = new Promise<void>((resolve) => { finishRename = resolve })
    const { wrapper, api, router } = await mountPage('/worksets/lib-1/rename', {
      getOperation: vi.fn(async (_ws, operation) => ({
        ...operationOf(operation),
        active_execution: view(operation, operation),
      })),
      getExecution: vi.fn(async (_ws, operation, id) => view(operation, id, 2)),
      streamExecutionEvents: vi.fn((_ws, operation, id) => ({
        async* [Symbol.asyncIterator]() {
          yield {
            type: 'execution_snapshot' as const,
            data: view(operation, id),
          }
          await renameStream
          yield {
            type: 'succeeded' as const,
            data: { execution_id: id, plan_id: 'p-1' },
          }
        },
      })),
      getExecutionCovers: vi.fn().mockResolvedValue({
        items: [],
        counts: {
          pending: 1,
          running: 0,
          succeeded: 0,
          skipped: 0,
          failed: 0,
          canceled: 0,
        },
      }),
    })
    const original = wrapper.get('[data-testid="task-page-rename"]').element
    await router.push('/worksets/lib-1/metadata')
    await flushPromises()
    expect(wrapper.get('[data-testid="task-page-metadata_refresh"]').element).toBe(original)
    expect(wrapper.get('[data-testid="execution-status"]').text()).toBe('执行中')
    expect(api.getExecution).toHaveBeenCalledWith('ws-1', 'metadata_refresh', 'metadata_refresh', expect.any(AbortSignal), { view: 'members' })
    finishRename()
    await flushPromises()
    expect(wrapper.get('[data-testid="task-toast"]').text()).toContain('Lib · 重命名 · 执行')
    expect(wrapper.get('[data-testid="task-toast"]').text()).toContain('执行完成')
    const toast = useTaskToast()
    toast.dismiss(toast.current.value!.id)
    vi.mocked(api.getExecution).mockResolvedValue({
      ...view('metadata_refresh', 'metadata_refresh', 3),
      status: 'succeeded',
    })
    await vi.advanceTimersByTimeAsync(2000)
    await flushPromises()
    expect(wrapper.find('[data-testid="task-toast"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="execution-status"]').text()).toBe('已完成')
    wrapper.unmount()
  })

  it('reviews frozen rename proposals and offers execution', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename')

    expect(api.getCurrentRecord).toHaveBeenCalledWith('lib-1', 'rename', expect.anything())
    // A plan opens on the skipped folders; this one has none, so it opens on the renames.
    expect(wrapper.get('[data-testid="tab-rename"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="task-plan-table"]').text()).toContain('[RJ01] Title')
    expect((wrapper.get('[data-testid="rename-template"]').element as HTMLInputElement).value).toBe('[{rj}] {title}')
    expect(wrapper.find('[data-testid="start-execution"]').attributes('disabled')).toBeUndefined()
  })

  it('saves all title filters and executes rename', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename')
    expect(wrapper.get('[data-testid="rename-filter-preset-bracketed"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-testid="rename-filter-preset-full-tilde"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-testid="rename-filter-preset-half-tilde"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-testid="rename-filter-preset-book"]').attributes('aria-pressed')).toBe('false')
    await wrapper.get('[data-testid="rename-filter-preset-bracketed"]').trigger('click')
    await wrapper.get('[data-testid="rename-filter-preset-full-tilde"]').trigger('click')
    await wrapper.get('[data-testid="rename-filter-preset-half-tilde"]').trigger('click')
    await wrapper.get('[data-testid="rename-filter-preset-book"]').trigger('click')
    expect(wrapper.get('[data-testid="task-settings"]').text()).not.toContain('〜')
    await wrapper.get('[data-testid="settings-apply"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(api.saveTaskSettings).mock.calls[0]).toMatchObject([
      'rename',
      {
        title_filters: [
          { start: '【', end: '】' },
          { start: '～', end: '～' },
          { start: '~', end: '~' },
          { start: '《', end: '》' },
        ],
      },
      '"e1"',
    ])
    await wrapper.get('[data-testid="start-execution"]').trigger('click')
    await flushPromises()
    expect(api.startExecution).toHaveBeenCalledWith('ws-1', 'rename', 'p-1', expect.objectContaining({ ifMatchVersion: 3 }))
  })

  it('offers an actor separator only when the template uses {voice_actors}', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename')
    expect(wrapper.find('[data-testid="rename-actor-separator"]').exists()).toBe(false)
    await wrapper.get('[data-testid="rename-template"]').setValue('[{rj}] {voice_actors}')
    await wrapper.get('[data-testid="rename-actor-separator"]').setValue(' & ')
    await wrapper.get('[data-testid="settings-apply"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(api.saveTaskSettings).mock.calls[0][1]).toMatchObject({
      template: '[{rj}] {voice_actors}',
      voice_actor_separator: ' & ',
    })
  })

  it('executes a rename plan that holds a blocked folder and lists only changes', async () => {
    const members = [
      ...revisionMembers([
        ...COMPONENTS.rename,
        {
          member_id: 'm-2',
          source_name: 'b',
          work_code: 'RJ02',
          raw_name: '',
          target_name: '',
          action: 'blocked',
          reason_code: 'TARGET_EXISTS',
        },
        {
          member_id: 'm-3',
          source_name: 'c',
          work_code: 'RJ03',
          raw_name: '',
          target_name: 'c',
          action: 'noop',
        },
      ]),
      {
        member_id: 'excluded',
        excluded: true,
        input: 'none' as const,
        has_components: false,
      },
    ]
    const { wrapper } = await mountPage('/worksets/lib-1/rename', {
      getRevision: vi.fn(async (_id, _type, _plan, _signal, read) => revisionOf(members as never, read)) as never,
    })
    expect(wrapper.text()).not.toContain('排除阻塞项后重新生成')
    expect(wrapper.get('[data-testid="start-execution"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-testid="tab-blocked"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="task-plan-table"]').findAll('li')).toHaveLength(1)
    expect(wrapper.get('[data-testid="task-plan-table"]').text()).toContain('目标名称已存在')
    expect(wrapper.get('[data-testid="result-tabs"]').text()).toBe('重命名1跳过1')
    expect(wrapper.get('[data-testid="plan-unchanged"]').text()).toBe('1 个名称不变（未显示）')
  })

  it('lists the skipped folders whole and caps the other tabs at 200 with the rest counted', async () => {
    const component = (n: number, action: 'rename' | 'blocked'): RenameComponent => ({
      member_id: `${action}-${n}`,
      source_name: `${action}-${n}`,
      work_code: 'RJ01',
      raw_name: '',
      target_name: `new-${n}`,
      action,
    })
    const members = revisionMembers([
      ...Array.from({ length: 205 }, (_, n) => component(n, 'rename')),
      ...Array.from({ length: 3 }, (_, n) => component(n, 'blocked')),
    ])
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename', {
      getRevision: vi.fn(async (_id, _type, _plan, _signal, read) => revisionOf(members, read)) as never,
    })
    // Opens on the skipped folders, all of them, in one read of that category.
    expect(api.getRevision).toHaveBeenCalledWith('ws-1', 'rename', 'p-1', expect.anything(), { category: 'blocked', limit: 10_000 })
    expect(api.getRevision).not.toHaveBeenCalledWith('ws-1', 'rename', 'p-1', expect.anything(), undefined)
    expect(wrapper.get('[data-testid="result-tabs"]').text()).toBe('重命名205跳过3')
    expect(wrapper.get('[data-testid="task-plan-table"]').findAll('li')).toHaveLength(3)
    expect(wrapper.find('[data-testid="plan-more"]').exists()).toBe(false)

    await wrapper.get('[data-testid="tab-rename"]').trigger('click')
    await flushPromises()
    expect(api.getRevision).toHaveBeenCalledWith('ws-1', 'rename', 'p-1', expect.anything(), { category: 'rename', limit: 200 })
    expect(wrapper.get('[data-testid="task-plan-table"]').findAll('li')).toHaveLength(200)
    expect(wrapper.get('[data-testid="plan-more"]').text()).toBe('另有 5 条')
  })

  it('shows member counts and the exceptions of a rename session, with no success tab', async () => {
    const attention = (n: number) => ({
      member_id: `m-${n}`,
      root_path: `/music/f${n}`,
      status: 'failed',
      total_components: 1,
      completed_components: 0,
      total_operations: 1,
      completed_operations: 0,
      error_message: `boom ${n}`,
      inventory_sync_error: '',
    })
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename', {
      getRevision: vi.fn(async () => ({
        ...revisionOf(revisionMembers(COMPONENTS.rename)),
        execution: { execution_id: 'e-1' },
      })) as never,
      getExecution: vi.fn(async (_ws, _op, _id, _signal, read) => read?.memberId
        ? {
            execution_id: 'e-1',
            status: 'interrupted',
            components: [
              {
                component_id: 'm-1',
                root_path: '/music/f1',
                status: 'failed',
                task_result: {
                  source_path: '/music/f1',
                  target_path: '/music/title',
                  renamed: true,
                  rolled_back: true,
                },
              },
            ],
          }
        : {
            execution_id: 'e-1',
            status: 'interrupted',
            completed_components: 1,
            total_components: 54,
            members: {
              counts: {
                succeeded: 49,
                failed: 5,
                canceled: 0,
                running: 0,
                pending: 0,
              },
              attention: [
                attention(1),
                attention(2),
              ],
              attention_total: 5,
            },
          }) as never,
    })
    expect(api.getExecution).toHaveBeenCalledWith('ws-1', 'rename', 'e-1', expect.any(AbortSignal), { view: 'members' })
    expect(wrapper.get('[data-testid="execution-status"]').text()).toBe('已中断')
    expect(wrapper.get('[data-testid="execution-count-succeeded"]').text()).toBe('49')
    expect(wrapper.get('[data-testid="execution-count-failed"]').text()).toBe('5')
    expect(wrapper.findAll('[data-testid="execution-attention-item"]')).toHaveLength(2)
    expect(wrapper.get('[data-testid="execution-attention-more"]').text()).toBe('另有 3 个')
    expect(wrapper.find('[data-testid="tab-succeeded"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="task-member-result"]').exists()).toBe(false)

    // A member's own result is read only when the reader opens it.
    await wrapper.get('[data-testid="execution-member-open"]').trigger('click')
    await flushPromises()
    expect(api.getExecution).toHaveBeenCalledWith('ws-1', 'rename', 'e-1', expect.any(AbortSignal), { memberId: 'm-1' })
    expect(wrapper.get('[data-testid="task-member-result"]').text()).toContain('失败（已恢复原名称）')
    expect(wrapper.get('[data-testid="start-execution"]').attributes('disabled')).toBeDefined()
  })

  it('summarizes the metadata plan as a count', async () => {
    const members = [
      ...revisionMembers([
        ...COMPONENTS.metadata_refresh,
        { ...COMPONENTS.metadata_refresh[0], member_id: 'covered', action: 'cover' },
        {
          ...COMPONENTS.metadata_refresh[0],
          member_id: 'unbound',
          action: 'skip',
          reason_code: 'NO_WORK_BINDING',
        },
      ]),
      {
        member_id: 'excluded',
        excluded: true,
        input: 'none' as const,
        has_components: false,
      },
    ]
    const { wrapper, api } = await mountPage('/worksets/lib-1/metadata', {
      getRevision: vi.fn(async (_id, _type, _plan, _signal, read) => revisionOf(members as never, read)) as never,
    })

    // The page needs only the counts: it reads one member, never the whole list.
    expect(api.getRevision).toHaveBeenCalledWith('ws-1', 'metadata_refresh', 'p-1', expect.anything(), { category: 'refresh', limit: 1 })
    expect(wrapper.get('[data-testid="metadata-plan-count"]').text()).toBe('标签语言 日本語 · 将刷新 1 个 · 跳过 2 个')
    expect(wrapper.find('[data-testid="task-plan-table"]').exists()).toBe(false)
  })

  it('lists only the failed members of a metadata session and reads a failure on demand', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/metadata', {
      getRevision: vi.fn(async () => ({
        ...revisionOf(revisionMembers(COMPONENTS.metadata_refresh)),
        task: { kind: 'metadata_refresh', schema_version: 1, payload: {} },
        execution: { execution_id: 'e-1' },
      })) as never,
      getExecution: vi.fn(async (_ws, _op, _id, _signal, read) => read?.memberId
        ? {
            execution_id: 'e-1',
            status: 'succeeded',
            components: [
              {
                component_id: 'c-2',
                root_path: '/music/a',
                status: 'failed',
                error_code: 'METADATA_UNAVAILABLE',
                error_message: 'not found',
                task_result: { rj: 'RJ02' },
              },
            ],
          }
        : {
            execution_id: 'e-1',
            status: 'succeeded',
            total_components: 2,
            completed_components: 2,
            error_message: '',
            members: {
              counts: {
                succeeded: 1,
                failed: 1,
                canceled: 0,
                running: 0,
                pending: 0,
              },
              attention: [
                {
                  member_id: 'm-1',
                  root_path: '/music/a',
                  status: 'failed',
                  total_components: 1,
                  completed_components: 1,
                  total_operations: 1,
                  completed_operations: 0,
                  error_message: 'not found',
                  inventory_sync_error: '',
                },
              ],
              attention_total: 1,
            },
          }) as never,
      getExecutionCovers: vi.fn(async () => ({
        items: [],
        counts: {
          pending: 0,
          running: 0,
          succeeded: 0,
          skipped: 0,
          failed: 0,
          canceled: 0,
        },
      })) as never,
    })

    const rows = wrapper.get('[data-testid="execution-attention"]').findAll('li')
    expect(rows).toHaveLength(1)
    expect(rows[0].text()).toContain('not found')
    expect(wrapper.find('[data-testid="execution-attention-more"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="tab-succeeded"]').exists()).toBe(false)
    // No cover in any state: the COVERS plate says nothing, so it is left out.
    expect(wrapper.find('[data-testid="covers"]').exists()).toBe(false)
    await wrapper.get('[data-testid="execution-member-open"]').trigger('click')
    await flushPromises()
    expect(api.getExecution).toHaveBeenCalledWith('ws-1', 'metadata_refresh', 'e-1', expect.any(AbortSignal), { memberId: 'm-1' })
    expect(wrapper.get('[data-testid="task-member-result"]').text()).toBe('RJ02 · 元数据获取失败')
  })

  it('saves metadata settings and executes the current plan', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/metadata')

    await wrapper.get('[data-testid="metadata-mode-refresh_dynamic"]').setValue(true)
    await flushPromises()
    // A dynamic refresh never downloads covers, and the form says why beside the box.
    expect((wrapper.get('[data-testid="metadata-cover"]').element as HTMLInputElement).disabled).toBe(true)
    expect(wrapper.get('[data-testid="metadata-cover-reason"]').text()).toBe('刷新动态数据不会下载封面')
    await wrapper.get('[data-testid="settings-apply"]').trigger('click')
    await flushPromises()
    const [type, settings] = vi.mocked(api.saveTaskSettings).mock.calls[0]
    expect(type).toBe('metadata_refresh')
    expect(settings).toMatchObject({ mode: 'refresh_dynamic' })

    await wrapper.get('[data-testid="start-execution"]').trigger('click')
    await flushPromises()
    expect(api.startExecution).toHaveBeenCalledWith('ws-1', 'metadata_refresh', 'p-1', expect.objectContaining({ ifMatchVersion: 3 }))
  })

  it('follows the operation when the reused page switches routes', async () => {
    const { wrapper, api, router } = await mountPage('/worksets/lib-1/rename')

    await router.push('/worksets/lib-1/metadata')
    await flushPromises()
    expect(api.getOperationDraft).toHaveBeenCalledWith('ws-1', 'metadata_refresh', expect.anything())
    expect(wrapper.find('[data-testid="task-page-metadata_refresh"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="metadata-mode"]').exists()).toBe(true)
  })
})

it('keeps failed cover retries visible inline without a fictional task result', async () => {
  const view: ExecutionView = {
    execution_id: 'e-1',
    workset_id: 'ws-1',
    operation_type: 'metadata_refresh',
    plan_id: 'p-1',
    status: 'succeeded',
    total_components: 1,
    completed_components: 1,
    total_operations: 1,
    completed_operations: 1,
    current_root: '',
    current_component_id: '',
    current_phase: '',
    components: [],
    error_code: '',
    error_message: '',
    started_at: '',
    finished_at: '',
    created_at: '',
  }
  const { wrapper } = await mountPage('/worksets/lib-1/metadata', {
    getRevision: vi.fn().mockResolvedValue({
      plan_id: 'p-1',
      task: {
        kind: 'metadata_refresh',
        schema_version: 1,
        payload: {},
      },
      execution: view,
    }),
    getExecution: vi.fn().mockResolvedValue(view),
    getExecutionCovers: vi.fn().mockResolvedValue({
      items: [],
      counts: {
        pending: 0,
        running: 0,
        succeeded: 0,
        skipped: 0,
        failed: 1,
        canceled: 0,
      },
    }),
    changeExecutionCovers: vi.fn().mockRejectedValue(new Error('封面重试不可用')),
  })
  // Only the states some cover is in.
  expect(wrapper.findAll('[data-testid^="cover-count-"]').map(cell => cell.text())).toEqual(['失败1'])
  const retry = wrapper.get('[data-testid="covers"]').findAll('button').find(button => button.text() === '重试')!
  await retry.trigger('click')
  await flushPromises()
  expect(wrapper.get('[data-testid="covers"] [role="alert"]').text()).toBe('封面重试不可用')
  expect(wrapper.find('[data-testid="task-toast"]').exists()).toBe(false)
})

describe('task settings column', () => {
  it('keeps the apply bar for unsaved edits only and discards them', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(false)
    await wrapper.get('[data-testid="rename-template"]').setValue('{rj}')
    expect(wrapper.get('[data-testid="settings-apply"]').text()).toBe('应用')
    expect(wrapper.find('[data-testid="rename-template-modified"]').exists()).toBe(true)
    await wrapper.get('[data-testid="settings-discard"]').trigger('click')
    expect(wrapper.find('[data-testid="settings-apply-bar"]').exists()).toBe(false)
    expect((wrapper.get('[data-testid="rename-template"]').element as HTMLInputElement).value).toBe('[{rj}] {title}')
    expect(api.saveTaskSettings).not.toHaveBeenCalled()
  })

  it('holds plan generation back while settings edits are unapplied', async () => {
    const { wrapper } = await mountPage('/worksets/lib-1/rename')
    const generate = () => wrapper.get('[data-testid="start-generation"]')
    expect(generate().attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-testid="rename-template"]').setValue('{rj}')
    expect(generate().attributes('disabled')).toBeDefined()
    expect(generate().attributes('title')).toBe('先应用或放弃设置修改')
    await wrapper.get('[data-testid="settings-discard"]').trigger('click')
    expect(generate().attributes('disabled')).toBeUndefined()
  })

  it('opens the cabin inline on narrow tier and asks before closing it on unapplied edits', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(500)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const { wrapper } = await mountPage('/worksets/lib-1/rename')
    expect(wrapper.find('[data-testid="workbench-detail-inline"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="rename-template"]').exists()).toBe(false)

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="workbench-cabin-inline"]').exists()).toBe(true)
    await wrapper.get('[data-testid="rename-template"]').setValue('{rj}')
    await flushPromises()
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalled()
    expect(wrapper.find('[data-testid="rename-template"]').exists()).toBe(true)
  })

  it('opens the cabin as a sheet on mid tier and asks before closing it on unapplied edits', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(800)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const { wrapper } = await mountPage('/worksets/lib-1/rename')
    expect(wrapper.find('[data-testid="workbench-detail-inline"]').exists()).toBe(false)
    const template = () => document.body.querySelector<HTMLInputElement>('[data-testid="rename-template"]')
    expect(template()).toBeNull()

    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    template()!.value = '{rj}'
    template()!.dispatchEvent(new Event('input'))
    await flushPromises()
    document.body.querySelector<HTMLElement>('[aria-label="关闭"]')!.click()
    await flushPromises()
    expect(confirm).toHaveBeenCalled()
    expect(template()).not.toBeNull()
  })

  it('works without a record: settings stay, the right pane is the empty state', async () => {
    const { wrapper, api } = await mountPage('/worksets/lib-1/rename', {
      getCurrentRecord: vi.fn().mockResolvedValue({ workset: null }),
    })
    expect(wrapper.find('[data-testid="no-record"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="manual-rename-search"]').exists()).toBe(false)
    await wrapper.get('[data-testid="rename-template"]').setValue('{rj}')
    await wrapper.get('[data-testid="settings-apply"]').trigger('click')
    await flushPromises()
    expect(api.saveTaskSettings).toHaveBeenCalledWith('rename', expect.objectContaining({ template: '{rj}' }), '"e1"')
  })

  it('asks before leaving with unapplied edits', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const { wrapper, router } = await mountPage('/worksets/lib-1/rename')
    await wrapper.get('[data-testid="rename-template"]').setValue('{rj}')
    await router.push('/worksets/lib-1')
    await flushPromises()
    expect(confirm).toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/worksets/lib-1/rename')
  })

  it('asks before switching library while narrow inline cabin holds unapplied edits', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(500)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const { wrapper, router } = await mountPage('/worksets/lib-1/rename')
    await wrapper.get('[data-testid="open-cabin"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="rename-template"]').setValue('{rj} EDITED')
    await flushPromises()

    await router.push('/worksets/lib-2/rename')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(router.currentRoute.value.params.libraryId).toBe('lib-1')
    expect((wrapper.get('[data-testid="rename-template"]').element as HTMLInputElement).value).toBe('{rj} EDITED')

    await router.push('/worksets/lib-2/rename')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(router.currentRoute.value.params.libraryId).toBe('lib-2')
    expect(wrapper.find('[data-testid="workbench-cabin-inline"]').exists()).toBe(false)
  })
})

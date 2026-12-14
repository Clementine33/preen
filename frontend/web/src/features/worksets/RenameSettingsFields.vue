<script setup lang="ts">
import type { RenameSettings } from '@/lib/api/types'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import SettingsApplyBar from '@/features/settings/SettingsApplyBar.vue'
import SettingsColumn from '@/features/settings/SettingsColumn.vue'
import SettingsField from '@/features/settings/SettingsField.vue'
import SettingsPlate from '@/features/settings/SettingsPlate.vue'
import { useTaskSettingsForm } from '@/features/settings/use-task-settings-form'

/**
 * The deployment-wide rename settings (ADR 0008), edited and applied through
 * the Task settings endpoint, so they work with or without a record. The
 * default slot stacks the host's plates below the settings in one column;
 * `dirty` tells the host while edits are unapplied.
 */
defineProps<{ inDrawer?: boolean }>()
const emit = defineEmits<{ dirty: [dirty: boolean] }>()

type TitleFilter = NonNullable<RenameSettings['title_filters']>[number]

const PLACEHOLDERS = [
  { key: 'rj', label: 'RJ号', token: '{rj}' },
  { key: 'title', label: '标题', token: '{title}' },
  { key: 'circle', label: '社团', token: '{circle}' },
  { key: 'voice_actors', label: '声优', token: '{voice_actors}' },
  { key: 'language', label: '语言', token: '{language}' },
  { key: 'release_date', label: '发售日', token: '{release_date}' },
] as const

interface View {
  template: string
  title_filters: TitleFilter[]
  voice_actor_separator: string
}
const DEFAULTS: View = {
  template: '[{rj}] {title}',
  title_filters: [],
  voice_actor_separator: '',
}

const MAX_TITLE_FILTERS = 32
const MAX_FILTER_RUNES = 16

const PRESETS = [
  {
    id: 'bracketed',
    start: '【',
    end: '】',
    startGlyph: '【',
    endGlyph: '】',
    title: '全角方括号 【…】',
  },
  {
    id: 'full-tilde',
    start: '～',
    end: '～',
    startGlyph: '～',
    endGlyph: '～',
    title: '全角波浪线 ～…～',
  },
  {
    id: 'half-tilde',
    start: '~',
    end: '~',
    startGlyph: '~',
    endGlyph: '~',
    title: '半角波浪线 ~…~',
  },
  {
    id: 'book',
    start: '《',
    end: '》',
    startGlyph: '《',
    endGlyph: '》',
    title: '书名号 《…》',
  },
  {
    id: 'check',
    start: '☑',
    end: '☑',
    startGlyph: '☑\uFE0E',
    endGlyph: '☑\uFE0E',
    title: '勾选框 ☑\uFE0E…☑\uFE0E',
  },
  {
    id: 'heart',
    start: '♥',
    end: '♥',
    startGlyph: '♥\uFE0E',
    endGlyph: '♥\uFE0E',
    title: '爱心 ♥\uFE0E…♥\uFE0E',
  },
] as const

function stripVS(s: string): string {
  return s.replace(/[\uFE0E\uFE0F]/g, '')
}
function filterKey(f: TitleFilter): string {
  return `${stripVS(f.start)}\0${stripVS(f.end)}`
}
const PRESET_ORDER = new Map<string, number>(
  PRESETS.map((preset, index) => [
    filterKey(preset),
    index,
  ]),
)
function runeCount(s: string): number {
  return Array.from(s).length
}
function hasControlChar(s: string): boolean {
  return Array.from(s).some(ch => (ch.codePointAt(0) ?? 0) < 32)
}

function orderFilters(list: TitleFilter[]): TitleFilter[] {
  const presets: TitleFilter[] = []
  const custom: TitleFilter[] = []
  for (const f of list) {
    if (PRESET_ORDER.has(filterKey(f)))
      presets.push(f)
    else
      custom.push(f)
  }
  presets.sort((a, b) => PRESET_ORDER.get(filterKey(a))! - PRESET_ORDER.get(filterKey(b))!)
  return [
    ...presets,
    ...custom,
  ]
}

const { form, query, saved } = useTaskSettingsForm({
  operation: 'rename',
  label: '重命名',
  defaults: DEFAULTS,
  toView: (s): View => ({
    template: s.template,
    title_filters: s.title_filters ?? [],
    voice_actor_separator: s.voice_actor_separator ?? '',
  }),
})

watch(form.dirty, dirty => emit('dirty', dirty))
onBeforeUnmount(() => emit('dirty', false))

const template = computed(() => form.value('template') ?? '')
const filters = computed<TitleFilter[]>(() => form.value('title_filters') ?? [])
const customFilters = computed(() => filters.value.filter(f => !PRESET_ORDER.has(filterKey(f))))

const customStart = ref('')
const customEnd = ref('')
const customError = ref<string | null>(null)

function clearCustomInput() {
  customStart.value = ''
  customEnd.value = ''
  customError.value = null
}

function presetFilterValue(preset: (typeof PRESETS)[number]): TitleFilter {
  const key = filterKey(preset)
  const existing = saved.value?.title_filters.find(f => filterKey(f) === key)
  return existing
    ? { start: existing.start, end: existing.end }
    : { start: preset.start, end: preset.end }
}

function isPresetActive(preset: (typeof PRESETS)[number]): boolean {
  const key = filterKey(preset)
  return filters.value.some(f => filterKey(f) === key)
}

function togglePreset(preset: (typeof PRESETS)[number]) {
  customError.value = null
  const key = filterKey(preset)
  if (filters.value.some(f => filterKey(f) === key)) {
    form.set('title_filters', filters.value.filter(f => filterKey(f) !== key))
    return
  }
  if (filters.value.length >= MAX_TITLE_FILTERS) {
    customError.value = `最多支持 ${MAX_TITLE_FILTERS} 条过滤规则`
    return
  }
  form.set('title_filters', orderFilters([
    ...filters.value,
    presetFilterValue(preset),
  ]))
}

function removeCustom(filter: TitleFilter) {
  customError.value = null
  const key = filterKey(filter)
  form.set('title_filters', filters.value.filter(f => filterKey(f) !== key))
}

function addCustom() {
  const start = customStart.value
  const end = customEnd.value === ''
    ? start
    : customEnd.value
  if (start === '')
    return
  if (filters.value.length >= MAX_TITLE_FILTERS) {
    customError.value = `最多支持 ${MAX_TITLE_FILTERS} 条过滤规则`
    return
  }
  if (stripVS(start).trim() === '' || stripVS(end).trim() === '') {
    customError.value = '起始符和结束符不能为空或纯空白'
    return
  }
  if (hasControlChar(start) || hasControlChar(end)) {
    customError.value = '分隔符不能包含控制字符'
    return
  }
  if (runeCount(start) > MAX_FILTER_RUNES || runeCount(end) > MAX_FILTER_RUNES) {
    customError.value = `起始符和结束符各自最多 ${MAX_FILTER_RUNES} 个字符`
    return
  }
  const key = filterKey({ start, end })
  if (filters.value.some(f => filterKey(f) === key)) {
    customError.value = '该过滤规则已存在'
    return
  }
  const matchedPreset = PRESETS.find(preset => filterKey(preset) === key)
  const added: TitleFilter = matchedPreset
    ? presetFilterValue(matchedPreset)
    : { start, end }
  form.set('title_filters', orderFilters([...filters.value, added]))
  clearCustomInput()
}

function undoFilters() {
  form.undo('title_filters')
  clearCustomInput()
}

function restoreAll() {
  form.restoreDefaults()
  clearCustomInput()
}

function discardAll() {
  form.discard()
  clearCustomInput()
}

// A placeholder chip inserts at the caret, so the template is built without
// retyping braces.
const templateInput = ref<HTMLInputElement | null>(null)
function insertPlaceholder(placeholder: string) {
  const input = templateInput.value
  const at = input?.selectionStart ?? template.value.length
  const to = input?.selectionEnd ?? at
  form.set('template', template.value.slice(0, at) + placeholder + template.value.slice(to))
  requestAnimationFrame(() => {
    input?.focus()
    input?.setSelectionRange(at + placeholder.length, at + placeholder.length)
  })
}
</script>

<template>
  <SettingsColumn :in-drawer="inDrawer">
    <p v-if="query.isError.value" class="text-xs text-[var(--danger-ink)]" role="alert">
      设置读取失败：{{ (query.error.value as Error)?.message }}
      <Button size="xs" variant="outline" class="ml-2" @click="query.refetch()">重试</Button>
    </p>
    <p v-else-if="!saved" class="text-xs text-[var(--text-secondary)]">加载中…</p>
    <template v-else>
      <SettingsPlate
        scope="所有重命名记录共用这组设置。"
        :can-restore="form.canRestoreDefaults.value"
        :disabled="form.applying.value"
        @restore="restoreAll"
      >
        <SettingsField
          id="rename-template"
          label="命名模板"
          hint="必须且只能包含一个 {rj}。点占位符插入到光标处。"
          :modified="form.modified('template')"
          :disabled="form.applying.value"
          @undo="form.undo('template')"
        >
          <input
            ref="templateInput"
            :value="template"
            class="field-input w-full font-mono"
            spellcheck="false"
            :disabled="form.applying.value"
            aria-label="命名模板"
            data-testid="rename-template"
            @input="form.set('template', ($event.target as HTMLInputElement).value)"
          >
          <div class="flex flex-wrap gap-1" role="group" aria-label="插入占位符">
            <button
              v-for="placeholder in PLACEHOLDERS"
              :key="placeholder.token"
              type="button"
              class="chip"
              :title="placeholder.token"
              :disabled="form.applying.value"
              :data-testid="`rename-placeholder-${placeholder.key}`"
              @click="insertPlaceholder(placeholder.token)"
            >
              {{ placeholder.label }}
            </button>
          </div>
        </SettingsField>
        <SettingsField
          v-if="template.includes('{voice_actors}')"
          id="rename-actor-separator"
          label="声优分隔符"
          hint="留空为“、”"
          :modified="form.modified('voice_actor_separator')"
          :disabled="form.applying.value"
          @undo="form.undo('voice_actor_separator')"
        >
          <input
            :value="form.value('voice_actor_separator')"
            maxlength="16"
            placeholder="、"
            class="field-input w-24 font-mono"
            :disabled="form.applying.value"
            aria-label="声优分隔符"
            data-testid="rename-actor-separator"
            @input="form.set('voice_actor_separator', ($event.target as HTMLInputElement).value)"
          >
        </SettingsField>
        <SettingsField
          id="rename-filters"
          label="标题过滤"
          hint="只作用于 {title}，去掉成对分隔符及其中内容"
          :modified="form.modified('title_filters')"
          :disabled="form.applying.value"
          @undo="undoFilters"
        >
          <div class="space-y-2">
            <div class="space-y-1.5">
              <div class="grid grid-cols-3 gap-1.5" role="group" aria-label="常用过滤预设">
                <button
                  v-for="preset in PRESETS"
                  :key="preset.id"
                  type="button"
                  class="filter-preset"
                  :aria-pressed="isPresetActive(preset)"
                  :title="preset.title"
                  :disabled="form.applying.value"
                  :data-testid="`rename-filter-preset-${preset.id}`"
                  @click="togglePreset(preset)"
                >
                  <span>{{ preset.startGlyph }}</span><span class="filter-preset-ellipsis">…</span><span>{{ preset.endGlyph }}</span>
                </button>
              </div>
              <div
                v-if="customFilters.length > 0"
                class="grid grid-cols-3 gap-1.5"
                role="list"
                aria-label="已添加的自定义过滤规则"
                data-testid="rename-filter-custom-list"
              >
                <div
                  v-for="filter in customFilters"
                  :key="filterKey(filter)"
                  role="listitem"
                  class="min-w-0"
                  data-testid="rename-filter-custom-chip"
                >
                  <button
                    type="button"
                    class="filter-preset filter-custom-btn"
                    :title="`点击移除 ${filter.start}…${filter.end}`"
                    :disabled="form.applying.value"
                    :aria-label="`删除规则 ${filter.start}…${filter.end}`"
                    @click="removeCustom(filter)"
                  >
                    <span class="filter-custom-label">{{ filter.start }}…{{ filter.end }}</span>
                  </button>
                </div>
              </div>
            </div>
            <div class="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto] items-center gap-1.5">
              <input
                v-model="customStart"
                class="field-input w-full font-mono placeholder:font-sans placeholder:text-[var(--text-muted)]"
                spellcheck="false"
                placeholder="起始符"
                :disabled="form.applying.value"
                aria-label="起始符"
                data-testid="rename-filter-start"
                @input="customError = null"
                @keydown.enter.prevent="addCustom"
              >
              <span class="select-none text-xs text-[var(--text-muted)]" aria-hidden="true">…</span>
              <input
                v-model="customEnd"
                class="field-input w-full font-mono placeholder:font-sans placeholder:text-[var(--text-muted)]"
                spellcheck="false"
                placeholder="结束符（可空）"
                title="留空时自动与起始符相同"
                :disabled="form.applying.value"
                aria-label="结束符"
                data-testid="rename-filter-end"
                @input="customError = null"
                @keydown.enter.prevent="addCustom"
              >
              <Button
                type="button"
                size="sm"
                variant="outline"
                class="h-[30px] rounded-none px-2.5"
                :disabled="form.applying.value || customStart === ''"
                data-testid="rename-filter-add"
                @click="addCustom"
              >
                添加
              </Button>
            </div>
            <p v-if="customError" role="alert" class="text-xs text-[var(--danger-ink)]" data-testid="rename-filter-error">
              {{ customError }}
            </p>
          </div>
        </SettingsField>
      </SettingsPlate>
    </template>
    <slot />
    <template #bar>
      <SettingsApplyBar
        v-if="form.dirty.value"
        :applying="form.applying.value"
        :error="form.error.value"
        @apply="form.apply()"
        @discard="discardAll"
      />
    </template>
  </SettingsColumn>
</template>

<style scoped>
.filter-preset {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 2px;
  width: 100%;
  height: 28px;
  padding: 0 var(--sp-2);
  border: 1px solid var(--wire-control);
  background: var(--bg-canvas);
  color: var(--fg-base);
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  line-height: 1;
  font-variant-emoji: text;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--motion-fast) var(--motion-ease),
    border-color var(--motion-fast) var(--motion-ease),
    color var(--motion-fast) var(--motion-ease);
}

.filter-preset:hover:not(:disabled, [aria-pressed='true'], .filter-custom-btn) {
  border-color: var(--wire-strong);
  background: var(--bg-subtle);
}

.filter-preset[aria-pressed='true'],
.filter-custom-btn {
  background: var(--invert-bg);
  color: var(--invert-fg);
  border-color: var(--invert-bg);
}

.filter-preset:focus-visible {
  outline: 1px solid var(--wire-strong);
  outline-offset: 2px;
}

.filter-preset:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.filter-preset-ellipsis {
  opacity: 0.45;
}

.filter-preset[aria-pressed='true'] .filter-preset-ellipsis {
  opacity: 0.65;
}

.filter-custom-btn {
  position: relative;
  padding: 0 var(--sp-5);
}

.filter-custom-btn::after {
  content: '×';
  position: absolute;
  right: 6px;
  top: 50%;
  transform: translateY(-50%);
  opacity: 0.55;
  transition: opacity var(--motion-fast) var(--motion-ease);
}

.filter-custom-btn:hover:not(:disabled)::after,
.filter-custom-btn:focus-visible::after {
  opacity: 1;
}

.filter-custom-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: pre;
}
</style>

import type { StorageClass } from '@/lib/api/types'
import { useMutation, useQueryClient } from '@tanstack/vue-query'
import { computed } from 'vue'
import { useApiClient } from '@/lib/api/client'
import { errorDetails } from '@/lib/api/error'
import { deleteLibraryMutationOptions, updateLibraryMutationOptions, useLibraryList } from '@/queries/libraries'
import { useSetDefaultLibrary } from '@/queries/preferences'

const DELETE_CONFIRM
  = '删除这个媒体库条目？它的设置、处理记录、计划和执行结果都会一并删除；磁盘上的音频文件与 Delete/ 回收目录不会被删除。'

/**
 * Editing and deleting an existing library, shared by the entry page and the
 * workbench overview so both open the same LibraryManager dialog with the same
 * save/delete flow. Callers decide how a failure is reported (banner, dialog
 * error line or toast); `error` keeps the last refusal either way.
 */
export function useLibraryEdit() {
  const api = useApiClient()
  const queryClient = useQueryClient()
  const { defaultLibraryId } = useLibraryList()
  const setDefault = useSetDefaultLibrary()
  const updateMutation = useMutation(updateLibraryMutationOptions(api, queryClient))
  const deleteMutation = useMutation(deleteLibraryMutationOptions(api, queryClient))

  const pending = computed(() =>
    updateMutation.isPending.value || deleteMutation.isPending.value || setDefault.isPending.value,
  )
  const error = computed(() => {
    const failure = updateMutation.error.value ?? deleteMutation.error.value
    return failure
      ? errorDetails(failure)
      : null
  })

  /** Throws on failure. Only the fields given are written. */
  async function save(id: string, input: { name?: string, storage_class?: StorageClass, is_default?: boolean }) {
    const { is_default, ...fields } = input
    if (Object.keys(fields).length > 0)
      await updateMutation.mutateAsync({ id, input: fields })
    if (is_default !== undefined && is_default !== (defaultLibraryId.value === id))
      await setDefault.mutateAsync(is_default ? id : null)
  }

  /** Asks first; resolves false when declined, throws on failure. */
  async function remove(id: string): Promise<boolean> {
    if (!window.confirm(DELETE_CONFIRM))
      return false
    await deleteMutation.mutateAsync(id)
    return true
  }

  function reset() {
    updateMutation.reset()
    deleteMutation.reset()
  }

  return { pending, error, save, remove, reset }
}

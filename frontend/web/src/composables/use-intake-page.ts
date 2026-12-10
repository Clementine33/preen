import type { Ref } from 'vue'
import { computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

const KEY = 'intake_page'

/**
 * The overview's attention-list page lives in the address (`intake_page`), so
 * BACK and a shared link land on the same page. It is written only through
 * `setPage`, which replaces the entry and leaves every other query key alone.
 * Another library, or a count that no longer reaches the page (ignoring the
 * last rows of the final one), brings it back in range; `pageCount` is null
 * until the count read for this library has arrived, so a deep link is not
 * corrected against a placeholder.
 */
export function useIntakePage(libraryId: Ref<string>, pageCount: Ref<number | null>) {
  const route = useRoute()
  const router = useRouter()

  const page = computed(() => {
    const parsed = Number(route.query[KEY])
    return Number.isInteger(parsed) && parsed >= 1
      ? parsed
      : 1
  })

  function setPage(next: number) {
    const { [KEY]: _, ...rest } = route.query
    return router.replace({
      query: next > 1
        ? {
            ...rest,
            [KEY]: String(next),
          }
        : rest,
    })
  }

  watch(libraryId, () => {
    if (page.value !== 1)
      void setPage(1)
  })
  watch([page, pageCount], () => {
    if (pageCount.value !== null && page.value > pageCount.value)
      void setPage(pageCount.value)
  })

  return { page, setPage }
}

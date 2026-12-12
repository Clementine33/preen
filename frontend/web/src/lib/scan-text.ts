import type { Library } from '@/lib/api/types'

/**
 * A library's scan state in words: a live scan, or how the last one ended.
 * A completed scan is the normal state and reads as '' so each caller decides
 * what to show for it.
 */
export function scanStateText(library: Library, scanning: boolean): string {
  if (scanning)
    return '扫描中…'
  const status = library.last_scan_status
  if (!status)
    return '未扫描'
  if (status === 'completed')
    return ''
  return status === 'cancelled'
    ? '已取消'
    : '扫描失败'
}

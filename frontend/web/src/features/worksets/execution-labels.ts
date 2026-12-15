import type { ExecutionStatus, MemberStatus } from '@/lib/api/types'

type Tone = 'neutral' | 'brand' | 'info' | 'success' | 'warning' | 'danger'

/** The text colour of a tone, for a status written as plain text rather than a badge. */
export const TONE_INK: Record<Tone, string> = {
  neutral: 'text-[var(--text-secondary)]',
  brand: 'text-[var(--brand-ink)]',
  info: 'text-[var(--info-ink)]',
  success: 'text-[var(--success-ink)]',
  warning: 'text-[var(--warning-ink)]',
  danger: 'text-[var(--danger-ink)]',
}

/** An execution session's state, in the words every page uses. */
export const EXECUTION_STATUS: Record<ExecutionStatus, { label: string, tone: Tone }> = {
  queued: { label: '排队中', tone: 'neutral' },
  running: { label: '执行中', tone: 'brand' },
  succeeded: { label: '已完成', tone: 'success' },
  failed: { label: '失败', tone: 'danger' },
  canceled: { label: '已取消', tone: 'warning' },
  interrupted: { label: '已中断', tone: 'danger' },
}

/** A member's own state, in the words both the exception list and the member page use. */
export const MEMBER_STATUS: Record<MemberStatus, { label: string, tone: Tone }> = {
  pending: { label: '未执行', tone: 'neutral' },
  running: { label: '执行中', tone: 'brand' },
  succeeded: { label: '已完成', tone: 'success' },
  failed: { label: '失败', tone: 'danger' },
  canceled: { label: '已取消', tone: 'warning' },
}

/** Count order on the session page: outcome first, what never ran last. */
export const MEMBER_COUNT_ORDER: MemberStatus[] = [
  'succeeded',
  'failed',
  'canceled',
  'running',
  'pending',
]

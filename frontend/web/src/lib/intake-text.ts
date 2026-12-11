import type { IntakeRun } from '@/lib/api/types'

/** Chinese wording of an Automation Run (ADR 0021), shared by the overview card and the result notice. */
export const INTAKE_STEP_TEXT: Record<string, string> = { metadata_refresh: '刮削', rename: '重命名' }

export const INTAKE_PHASE_TEXT: Record<string, string> = { planning: '规划', executing: '执行', waiting_covers: '等待封面' }

export const INTAKE_RESULT_TEXT: Record<IntakeRun['result'], string> = {
  running: '进行中',
  succeeded: '已完成',
  refused: '已拒绝',
  stopped: '已停止',
  failed: '失败',
  interrupted: '已中断',
}

const REASON_TEXT: Record<string, string> = {
  RECORD_BUSY: '当前工作集正在规划或执行',
  RECORD_COVERS_PENDING: '当前工作集仍有封面在下载',
  RECORD_REPLACED: '启动时工作集被替换',
  TOO_MANY_CANDIDATES: '待处理副本超过工作集成员上限，请忽略部分副本或手动处理',
  RUN_IN_PROGRESS: '该媒体库已有入库整理在运行',
  WORKSET_NOT_FOUND: '运行中工作集被替换',
  VERSION_CONFLICT: '运行中工作集被修改',
  PLAN_NOT_EXECUTABLE: '运行中工作集被修改',
  GENERATION_CANCELED: '规划被取消',
  GENERATION_FAILED: '规划失败',
  SHUTDOWN: '程序退出',
}

/** The reason of a run in words; an unknown code is shown as it is. */
export function intakeReasonText(code: string | null): string {
  return code
    ? (REASON_TEXT[code] ?? code)
    : ''
}

/** Progress of a running step: 刮削 · 规划 3/10. */
export function intakeProgressText(run: IntakeRun): string {
  const step = run.step
    ? (INTAKE_STEP_TEXT[run.step] ?? run.step)
    : ''
  const phase = run.phase
    ? (INTAKE_PHASE_TEXT[run.phase] ?? run.phase)
    : ''
  return [
    step,
    phase && run.total > 0
      ? `${phase} ${run.done}/${run.total}`
      : phase,
  ].filter(Boolean).join(' · ')
}

const LOAD_ERROR_TEXT: Record<string, string> = {
  RECORD_BUSY: '当前工作集正在规划或执行，请等其结束后再载入',
  RECORD_COVERS_PENDING: '当前工作集仍有封面在下载，请稍后再载入',
  RECORD_REPLACED: '当前工作集已被替换，请确认后重试',
  TOO_MANY_CANDIDATES: '需注意的副本超过工作集成员上限，请忽略部分副本或手动处理',
  NO_ATTENTION_COPIES: '已经没有需要注意的副本',
}

/** Why loading the attention copies into the workset was refused; null for a code that has no special wording. */
export function intakeLoadErrorText(code: string | null): string | null {
  return code
    ? (LOAD_ERROR_TEXT[code] ?? null)
    : null
}

const ATTENTION_REASON_TEXT: Record<string, string> = {
  METADATA_MISSING: '缺少模板所需元数据',
  TARGET_COLLISION: '目标名与同批作品冲突',
  TARGET_EXISTS: '目标路径已存在同名目录',
  NAME_TOO_LONG: '生成目录名超出长度上限',
  CONVERSION_REQUIRES_MANUAL_REVIEW: '转换需人工审阅后执行',
}

/** Human-readable Chinese reason for an attention copy; falls back to the raw code. */
export function attentionReasonText(code: string | null): string {
  return code
    ? (ATTENTION_REASON_TEXT[code] ?? code)
    : '需要人工确认'
}

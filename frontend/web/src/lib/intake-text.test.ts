import type { IntakeRun } from '@/lib/api/types'
import { describe, expect, it } from 'vitest'
import { intakeProgressText } from './intake-text'

function run(over: Partial<IntakeRun>): IntakeRun {
  return {
    result: 'running',
    reason_code: null,
    workset_id: 'ws-1',
    step: 'rename',
    phase: 'planning',
    done: 0,
    total: 0,
    passed: 0,
    attention: 0,
    deferred: 0,
    started_at: '2026-01-01T00:00:00Z',
    finished_at: null,
    ...over,
  }
}

describe('intakeProgressText', () => {
  it('names the rename step and the wait for covers in Chinese', () => {
    expect(intakeProgressText(run({ phase: 'executing', done: 1, total: 4 }))).toBe('重命名 · 执行 1/4')
    expect(intakeProgressText(run({ phase: 'waiting_covers', done: 2, total: 5 }))).toBe('重命名 · 等待封面 2/5')
    expect(intakeProgressText(run({ phase: 'waiting_covers' }))).toBe('重命名 · 等待封面')
  })
})

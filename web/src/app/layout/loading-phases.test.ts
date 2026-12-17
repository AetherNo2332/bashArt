import { describe, expect, test } from 'bun:test'
import zh from '@/app/messages/zh-CN'
import {
  LOADING_PHASES,
  STARTUP_STAGE_VIEWS,
  startupStageView,
  type StartupStage,
} from './loading-phases'

describe('分层加载文案与启动状态机声明', () => {
  test('阶段文案只引用已登记 app 文案 key', () => {
    for (const copy of Object.values(LOADING_PHASES)) {
      expect(Object.prototype.hasOwnProperty.call(zh, copy.label)).toBe(true)
      if (copy.detail) expect(Object.prototype.hasOwnProperty.call(zh, copy.detail)).toBe(true)
    }
    expect(LOADING_PHASES.session.detail).toBe('app.loading.session.detail')
    expect(LOADING_PHASES.workspace.detail).toBe('app.loading.workspace.detail')
    expect(LOADING_PHASES.route.detail).toBeUndefined()
  })

  test('启动状态机覆盖五态：恢复会话 / 准备环境 / 就绪 / 两类失败', () => {
    expect(Object.keys(STARTUP_STAGE_VIEWS).sort()).toEqual([
      'preparing-workspace',
      'ready',
      'restoring-session',
      'session-error',
      'workspace-error',
    ])
    expect(startupStageView('restoring-session')).toEqual({ kind: 'loader', phase: 'session' })
    expect(startupStageView('preparing-workspace')).toEqual({ kind: 'loader', phase: 'workspace' })
    expect(startupStageView('ready')).toEqual({ kind: 'ready' })
    const errorStages: StartupStage[] = ['session-error', 'workspace-error']
    for (const stage of errorStages) {
      const view = startupStageView(stage)
      expect(view.kind).toBe('error')
      if (view.kind === 'error') {
        const strings = zh as Record<string, string>
        expect(typeof strings[view.title]).toBe('string')
        expect(typeof strings[view.body]).toBe('string')
      }
    }
  })
})
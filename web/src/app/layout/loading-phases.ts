import type { MessageKey } from '@/i18n'

/**
 * 分层加载文案与启动状态机的唯一声明（docs §10.1）。
 *
 * 影策用「正在恢复工作区（同步账号、模型和项目数据）→ 正在准备创作环境（连接本地能力与
 * 模型配置）→ 正在打开页面」区分等待对象；这里保留同一分层，但声明只有这一份：
 * - 组件按 `phase` / `stage` 取文案与呈现形态，不在 JSX 里散写 key 或分支；
 * - 匿名首屏不挂全屏 loader（仍等当前域 preload 后首帧真实内容）；接入 identity 恢复后，
 *   装配层把恢复状态映射为 `StartupStage` 交给 `StartupGate` 即可。
 */
export type StartupLoadingPhase = 'session' | 'workspace'
export type LoadingPhase = StartupLoadingPhase | 'route'

export interface LoadingPhaseCopy {
  label: MessageKey
  detail?: MessageKey
}

export const LOADING_PHASES: Record<LoadingPhase, LoadingPhaseCopy> = {
  session: { label: 'app.loading.session.label', detail: 'app.loading.session.detail' },
  workspace: { label: 'app.loading.workspace.label', detail: 'app.loading.workspace.detail' },
  route: { label: 'app.loading.route' },
}

export type StartupStage =
  | 'restoring-session'
  | 'preparing-workspace'
  | 'ready'
  | 'session-error'
  | 'workspace-error'

export type StartupStageView =
  | { kind: 'loader'; phase: StartupLoadingPhase }
  | { kind: 'error'; title: MessageKey; body: MessageKey }
  | { kind: 'ready' }

/** 启动阶段 → 呈现形态：唯一映射表（测试锁全量五态）。 */
export const STARTUP_STAGE_VIEWS: Record<StartupStage, StartupStageView> = {
  'restoring-session': { kind: 'loader', phase: 'session' },
  'preparing-workspace': { kind: 'loader', phase: 'workspace' },
  ready: { kind: 'ready' },
  'session-error': {
    kind: 'error',
    title: 'app.loading.sessionErrorTitle',
    body: 'app.loading.gateErrorBody',
  },
  'workspace-error': {
    kind: 'error',
    title: 'app.loading.workspaceErrorTitle',
    body: 'app.loading.gateErrorBody',
  },
}

export function startupStageView(stage: StartupStage): StartupStageView {
  return STARTUP_STAGE_VIEWS[stage]
}
/**
 * 保存冲突三项动作状态机（AGENTS.md §7.8：冲突 UI 一律三项动作，二次确认 + flight ref 防重复提交）。
 *
 * 纯状态推导，不持有 IO / React；hooks 用 useState 持有本状态，事件回调走这里的纯函数过渡。
 *
 * 三项动作：
 * - adoptServer：采用服务端版本（丢弃本地草稿，重新拉取基线）；
 * - keepDraft：保留本地草稿，重试提交；
 * - exportDraft：导出未保存草稿（不落库，交用户带走）。
 */

export type ConflictResolution = 'adoptServer' | 'keepDraft' | 'exportDraft'

export type ConflictStatus = 'idle' | 'detected' | 'confirming' | 'submitting'

export interface ConflictState {
  status: ConflictStatus
  resolution: ConflictResolution | null
  /** 进行中提交的飞行引用；同一引用重复提交直接拒绝（flight ref 防重）。 */
  flightRef: string | null
  reason: string | null
}

export function initialConflictState(): ConflictState {
  return { status: 'idle', resolution: null, flightRef: null, reason: null }
}

/** 检测到冲突：回到 detected，清掉上一轮动作与飞行引用。 */
export function detectConflict(state: ConflictState, reason: string): ConflictState {
  return { status: 'detected', resolution: null, flightRef: null, reason }
}

/** 选择某项动作进入二次确认。 */
export function requestConfirm(state: ConflictState, resolution: ConflictResolution): ConflictState {
  if (state.status !== 'detected') return state
  return { ...state, status: 'confirming', resolution }
}

/** 开始提交：允许从 idle（普通保存）或 confirming（冲突重试）进入 submitting；拒绝重复提交。 */
export function beginSubmit(state: ConflictState, flightRef: string): ConflictState {
  if (state.status === 'submitting') return state
  if (isFlightActive(state, flightRef)) return state
  if (state.status !== 'idle' && state.status !== 'confirming') return state
  return { ...state, status: 'submitting', flightRef }
}

/** 提交收口：成功回 idle；普通保存失败回 idle（交 saveError 处理）；冲突重试失败保持 detected。 */
export function settleSubmit(state: ConflictState, ok: boolean): ConflictState {
  if (state.status !== 'submitting') return state
  if (ok || state.reason === null) return initialConflictState()
  return { ...state, status: 'detected', flightRef: null }
}

/** 关闭冲突提示。 */
export function dismissConflict(): ConflictState {
  return initialConflictState()
}

/** 飞行引用是否仍在进行中（防重复提交判据）。 */
export function isFlightActive(state: ConflictState, flightRef: string): boolean {
  return state.flightRef !== null && state.flightRef === flightRef
}

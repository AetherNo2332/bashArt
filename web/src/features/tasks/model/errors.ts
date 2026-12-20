/**
 * tasks 域可分类失败（纯值，无 IO）。
 *
 * app/ 适配器把能力包的 `TaskError` 翻译成 `TaskPortError`（保留 kind / status /
 * 原始 code / message）；hooks 统一经 `toTaskFailure` 归类，页面按 kind 展示本地化
 * 分类文案，并保留后端 message 作为诊断信息。不解析 message 做分支。
 */

export type TaskFailureKind =
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'invalid'
  | 'method'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface TaskFailure {
  kind: TaskFailureKind
  status: number
  code: string
  message: string
}

/** 端口抛出的分类化错误：保留 Error 语义，便于调用方与日志处理。 */
export class TaskPortError extends Error {
  readonly kind: TaskFailureKind
  readonly status: number
  readonly code: string

  constructor(failure: TaskFailure) {
    super(failure.message)
    this.name = 'TaskPortError'
    this.kind = failure.kind
    this.status = failure.status
    this.code = failure.code
  }

  toFailure(): TaskFailure {
    return { kind: this.kind, status: this.status, code: this.code, message: this.message }
  }
}

/** 把端口拒绝归一化为分类失败；未知值 fail-closed 为 unknown，不误报成功。 */
export function toTaskFailure(reason: unknown): TaskFailure {
  if (reason instanceof TaskPortError) return reason.toFailure()
  if (typeof reason === 'object' && reason !== null && 'kind' in reason && 'status' in reason) {
    const kind = (reason as { kind?: unknown }).kind
    const status = (reason as { status?: unknown }).status
    const code = (reason as { code?: unknown }).code
    const message = (reason as { message?: unknown }).message
    if (typeof kind === 'string' && typeof status === 'number') {
      return {
        kind: kind as TaskFailureKind,
        status,
        code: typeof code === 'string' ? code : '',
        message: typeof message === 'string' ? message : '',
      }
    }
  }
  if (reason instanceof Error) {
    if (reason.name === 'AbortError') {
      return { kind: 'aborted', status: 0, code: '', message: reason.message }
    }
    return { kind: 'unknown', status: 0, code: '', message: reason.message }
  }
  return {
    kind: 'unknown',
    status: 0,
    code: '',
    message: typeof reason === 'string' ? reason : '',
  }
}

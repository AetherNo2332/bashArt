/**
 * task.policy 管理员策略文档合同（对齐 `backend/capability/task/api/policy.go` 与
 * `surface/http/handler.go` 的 `/admin/policy*` 接线）。
 *
 * 口径：
 * - 响应统一 `{"policy": {...snake_case...}, "revision": N}`；PUT body
 *   `{"policy": {...}, "expected_revision": N}`；reset body `{"expected_revision": N}`（可空）；
 * - 每个叶子都是整数，`0` 表示缺省：后端在校验通过后按内置默认值归一化，
 *   越界 / 负数在持久化前被拒（400 `task.invalid_policy`），revision 过期是 409
 *   `task.revision_conflict`；
 * - 字段元数据（wire 名 / 区间 / 默认值）以 `TASK_POLICY_FIELDS` 为唯一真源：
 *   适配器映射、域表单校验与面板控件都从它派生，不再在框架层另写一份字段清单。
 */

/** 策略文档 wire（后端 `api.TaskPolicy` 的 json tag 逐字对齐）。 */
export interface TaskPolicyWire {
  worker_concurrency: number
  active_task_limit: number
  image_timeout_minutes: number
  text_timeout_minutes: number
  audio_timeout_minutes: number
  video_timeout_minutes: number
  default_timeout_minutes: number
}

/** 策略读 / 写 / 重置响应 wire：`{ policy, revision }`（revision 为乐观并发版本）。 */
export interface TaskPolicyEnvelopeWire {
  policy: TaskPolicyWire
  revision: number
}

/** 策略文档在能力包内的投影（camelCase，字段与 wire 一一对应）。 */
export interface TaskPolicy {
  workerConcurrency: number
  activeTaskLimit: number
  imageTimeoutMinutes: number
  textTimeoutMinutes: number
  audioTimeoutMinutes: number
  videoTimeoutMinutes: number
  defaultTimeoutMinutes: number
}

/** 策略文档的一条叶子的 key（camelCase 投影名）。 */
export type TaskPolicyFieldKey = keyof TaskPolicy

/** 策略快照：文档 + 乐观并发版本（保存 / 重置按 expected_revision 做 CAS）。 */
export interface TaskPolicySnapshot {
  policy: TaskPolicy
  revision: number
}

/**
 * 一条叶子字段的元数据：wire 名 + 允许区间 + 内置默认值。
 * `min` / `max` 对齐后端 `api.Min*` / `api.Max*` 常量；`defaultValue` 对齐 `api.Default*`，
 * 供面板提示「0 表示缺省时后端填充的值」，不在前端自行套用默认值。
 */
export interface TaskPolicyFieldSpec {
  key: TaskPolicyFieldKey
  wireKey: keyof TaskPolicyWire
  min: number
  max: number
  defaultValue: number
}

/** 策略字段清单（顺序即后端文档字段顺序，面板按此渲染）。 */
export const TASK_POLICY_FIELDS: readonly TaskPolicyFieldSpec[] = [
  { key: 'workerConcurrency', wireKey: 'worker_concurrency', min: 1, max: 999, defaultValue: 8 },
  { key: 'activeTaskLimit', wireKey: 'active_task_limit', min: 1, max: 999, defaultValue: 5 },
  { key: 'imageTimeoutMinutes', wireKey: 'image_timeout_minutes', min: 1, max: 9999, defaultValue: 8 },
  { key: 'textTimeoutMinutes', wireKey: 'text_timeout_minutes', min: 1, max: 9999, defaultValue: 8 },
  { key: 'audioTimeoutMinutes', wireKey: 'audio_timeout_minutes', min: 1, max: 9999, defaultValue: 8 },
  { key: 'videoTimeoutMinutes', wireKey: 'video_timeout_minutes', min: 5, max: 9999, defaultValue: 60 },
  { key: 'defaultTimeoutMinutes', wireKey: 'default_timeout_minutes', min: 1, max: 9999, defaultValue: 10 },
]

/**
 * 生成张数（`count`）的取值边界与快捷档（老 `generation-batch-limit.ts` + `ImageSettingsPanel` 的
 * `quickCount = 3` 口径）。数字控件 `stepper` 的胶囊 / 步进 / 输入统一经这里收敛，不在组件里各夹一次。
 *
 * 上限对齐老 `MAX_GENERATION_BATCH = 15`：账号同时任务数上限（老 `activeTaskLimit`）尚未接
 * `policysettings`，接入后只改这一个常量 / 函数入口。
 */
export const GENERATION_COUNT_MIN = 1
export const GENERATION_COUNT_MAX = 15
/** 快捷胶囊档位个数：1..3（第 4 格是自定义步进输入）。 */
export const GENERATION_COUNT_QUICK = 3

/** 把任意输入归一成合法张数：非数 / 小于 1 回落 1，超过上限按上限收敛（向下取整）。 */
export function clampGenerationCount(value: number, max: number = GENERATION_COUNT_MAX): number {
  const parsed = Math.floor(Number(value))
  const floor = Number.isFinite(parsed) && parsed >= GENERATION_COUNT_MIN ? parsed : GENERATION_COUNT_MIN
  const ceiling = Math.max(GENERATION_COUNT_MIN, Math.floor(max))
  return Math.min(floor, ceiling)
}
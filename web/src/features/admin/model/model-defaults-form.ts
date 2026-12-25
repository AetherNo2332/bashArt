/**
 * 系统默认模型表单的纯求值（无 IO、不重写后端校验）。
 *
 * 口径对齐后端 `logicalmodel/defaultmodels`：
 * - 槽位键是 capability；system 作用域每个 capability 至多一行，未设置过的槽位没有行；
 * - 写之前模型必须存在、启用且 capability 与槽位一致（否则 ErrDefaultModelInvalid）；
 * - 每次写都是 revision-CAS，`expectedRevision` 取该槽位当前水位（未设置过为 0）。
 *
 * 槽位轴不手写 capability 清单：它从「已存默认行 ∪ 启用模型候选」派生（后端枚举的唯一真源），
 * 本文件只做集合运算与草稿比较，文案由渲染层按错误码取 i18n。
 */

import type { AdminModelDefaultOption, AdminModelDefaultSlot, AdminModelDefaultsView } from './types'

export type ModelDefaultFieldError = 'empty' | 'notSelectable'

/** 下拉候选：`disabled` 用于回显当前已存但已不可选的模型（停用 / 能力不符），不静默丢弃。 */
export interface ModelDefaultSelectOption {
  value: string
  label: string
  disabled: boolean
}

/** 槽位轴：已存默认的 capability ∪ 可用模型候选的 capability，排序稳定便于断言与阅读。 */
export function slotCapabilities(view: AdminModelDefaultsView): string[] {
  const capabilities = new Set<string>()
  for (const row of view.defaults) {
    if (row.capability !== '') capabilities.add(row.capability)
  }
  for (const option of view.options) {
    if (option.enabled && option.capability !== '') capabilities.add(option.capability)
  }
  return [...capabilities].sort()
}

/** 单个槽位的已存状态；没有行的槽位按「未设置」（modelId=''、revision=0）投影。 */
export function slotFor(view: AdminModelDefaultsView, capability: string): AdminModelDefaultSlot {
  const row = view.defaults.find((item) => item.capability === capability)
  return row ?? { capability, modelId: '', revision: 0 }
}

/** 该槽位可选模型：启用且 capability 与槽位一致。 */
export function selectableModels(
  view: AdminModelDefaultsView,
  capability: string,
): AdminModelDefaultOption[] {
  return view.options.filter((option) => option.enabled && option.capability === capability)
}

/** 候选展示名：name → code → id，保证任何后端投影都有可读标签。 */
export function optionLabel(option: AdminModelDefaultOption): string {
  return option.name !== '' ? option.name : option.code !== '' ? option.code : option.id
}

/**
 * 槽位下拉候选。当前值若已不在可选项内（模型被停用 / 删除），仍以 disabled 候选回显，
 * 避免下拉显示空占位让管理员误以为该槽位没有默认。
 */
export function slotSelectOptions(
  view: AdminModelDefaultsView,
  capability: string,
  current: string,
): ModelDefaultSelectOption[] {
  const selectable = selectableModels(view, capability).map((option) => ({
    value: option.id,
    label: optionLabel(option),
    disabled: false,
  }))
  if (current === '' || selectable.some((option) => option.value === current)) return selectable
  const known = view.options.find((option) => option.id === current)
  return [
    { value: current, label: known === undefined ? current : optionLabel(known), disabled: true },
    ...selectable,
  ]
}

/** 读轴结果 → 草稿（capability → modelId）；未设置槽位取空串。 */
export function draftFromView(view: AdminModelDefaultsView): Record<string, string> {
  const draft: Record<string, string> = {}
  for (const capability of slotCapabilities(view)) {
    draft[capability] = slotFor(view, capability).modelId
  }
  return draft
}

/** 草稿与基线是否不同（空 vs 空视为未变，缺省槽位按未设置比较）。 */
export function isSlotDirty(
  view: AdminModelDefaultsView,
  capability: string,
  value: string,
): boolean {
  return value !== slotFor(view, capability).modelId
}

/** 提交前求值：空值 / 不在可选范围都拒绝下发给后端。 */
export function evaluateSlotDraft(
  view: AdminModelDefaultsView,
  capability: string,
  value: string,
): ModelDefaultFieldError | null {
  if (value === '') return 'empty'
  if (slotFor(view, capability).modelId === value) return null
  return selectableModels(view, capability).some((option) => option.id === value)
    ? null
    : 'notSelectable'
}

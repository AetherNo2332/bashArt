import { describe, expect, test } from 'bun:test'
import {
  draftFromView,
  evaluateSlotDraft,
  isSlotDirty,
  optionLabel,
  selectableModels,
  slotCapabilities,
  slotFor,
  slotSelectOptions,
} from './model-defaults-form'
import type { AdminModelDefaultsView } from './types'

const VIEW: AdminModelDefaultsView = {
  defaults: [
    { capability: 'image', modelId: 'lm-image', revision: 3 },
    { capability: 'stale', modelId: 'lm-gone', revision: 1 },
  ],
  options: [
    { id: 'lm-image', code: 'img-a', name: 'Image A', capability: 'image', enabled: true },
    { id: 'lm-image-2', code: 'img-b', name: '', capability: 'image', enabled: true },
    { id: 'lm-image-off', code: 'img-old', name: 'Image Old', capability: 'image', enabled: false },
    { id: 'lm-video', code: 'video-a', name: 'Video A', capability: 'video', enabled: true },
  ],
}

describe('admin 系统默认模型表单求值', () => {
  test('槽位轴 = 已存默认 capability ∪ 启用模型 capability，排序稳定', () => {
    expect(slotCapabilities(VIEW)).toEqual(['image', 'stale', 'video'])
  })

  test('启用模型决定槽位；停用模型的 capability 不单独产生槽位', () => {
    const disabledOnly: AdminModelDefaultsView = {
      defaults: [],
      options: [
        { id: 'm1', code: 'c1', name: 'M1', capability: 'audio', enabled: false },
      ],
    }
    expect(slotCapabilities(disabledOnly)).toEqual([])
  })

  test('缺行的槽位按未设置投影（modelId 空串 / revision 0）', () => {
    expect(slotFor(VIEW, 'video')).toEqual({ capability: 'video', modelId: '', revision: 0 })
    expect(slotFor(VIEW, 'image')).toEqual({ capability: 'image', modelId: 'lm-image', revision: 3 })
  })

  test('可选模型只含启用且 capability 匹配的候选', () => {
    expect(selectableModels(VIEW, 'image').map((option) => option.id)).toEqual([
      'lm-image',
      'lm-image-2',
    ])
    expect(selectableModels(VIEW, 'stale')).toEqual([])
  })

  test('候选展示名按 name → code → id 回退', () => {
    expect(optionLabel(VIEW.options[0]!)).toBe('Image A')
    expect(optionLabel(VIEW.options[1]!)).toBe('img-b')
    expect(optionLabel({ id: 'x', code: '', name: '', capability: 'image', enabled: true })).toBe('x')
  })

  test('已存但不可选的当前值以 disabled 候选回显，不静默丢弃', () => {
    expect(slotSelectOptions(VIEW, 'stale', 'lm-gone')).toEqual([
      { value: 'lm-gone', label: 'lm-gone', disabled: true },
    ])
    expect(slotSelectOptions(VIEW, 'image', 'lm-image-off')[0]).toEqual({
      value: 'lm-image-off',
      label: 'Image Old',
      disabled: true,
    })
    // 当前值本身可选时不再追加重复候选。
    expect(slotSelectOptions(VIEW, 'image', 'lm-image').map((option) => option.value)).toEqual([
      'lm-image',
      'lm-image-2',
    ])
  })

  test('草稿取已存默认；dirty 只按对应槽位的基线判断', () => {
    expect(draftFromView(VIEW)).toEqual({ image: 'lm-image', stale: 'lm-gone', video: '' })
    expect(isSlotDirty(VIEW, 'image', 'lm-image')).toBe(false)
    expect(isSlotDirty(VIEW, 'image', 'lm-image-2')).toBe(true)
    expect(isSlotDirty(VIEW, 'video', '')).toBe(false)
    expect(isSlotDirty(VIEW, 'video', 'lm-video')).toBe(true)
  })

  test('提交前求值：空值 / 未启用 / 能力不符都拒绝下发', () => {
    expect(evaluateSlotDraft(VIEW, 'video', '')).toBe('empty')
    expect(evaluateSlotDraft(VIEW, 'video', 'lm-video')).toBeNull()
    expect(evaluateSlotDraft(VIEW, 'image', 'lm-image-off')).toBe('notSelectable')
    expect(evaluateSlotDraft(VIEW, 'image', 'lm-video')).toBe('notSelectable')
    expect(evaluateSlotDraft(VIEW, 'stale', 'lm-gone')).toBeNull()
  })
})

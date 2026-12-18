import { describe, expect, test } from 'bun:test'
import type {
  WorkbenchBatchItem,
  WorkbenchDraft,
  WorkbenchSlot,
  WorkbenchSlotRef,
} from './types'
import {
  batchStatusTone,
  canSubmit,
  clampCount,
  countByStatus,
  draftIssues,
  emptyBatchFilter,
  emptySlots,
  filterBatches,
  filterScenes,
  mentionMatches,
  mentionToken,
  promptRemaining,
  unavailableQuote,
  validateSlots,
} from './rules'

const ref = (resourceId: string, label: string): WorkbenchSlotRef => ({
  resourceId,
  version: null,
  label,
})

const slot = (kind: WorkbenchSlot['kind'], refs: WorkbenchSlotRef[]): WorkbenchSlot => ({
  kind,
  required: false,
  refs,
})

const draft = (overrides: Partial<WorkbenchDraft> = {}): WorkbenchDraft => ({
  kind: 'image',
  sceneId: null,
  prompt: 'a calm studio scene',
  slots: emptySlots('image'),
  modelId: 'model-1',
  specId: 'spec-1',
  count: 1,
  audio: false,
  watermark: false,
  ...overrides,
})

describe('数量与字数约束', () => {
  test('数量按壳上限夹取，非法输入回退 1', () => {
    expect(clampCount('image', 0)).toBe(1)
    expect(clampCount('image', 12)).toBe(12)
    expect(clampCount('image', 99)).toBe(12)
    expect(clampCount('video', 8)).toBe(8)
    expect(clampCount('video', 99)).toBe(8)
    expect(clampCount('image', Number.NaN)).toBe(1)
  })

  test('字数剩余不低于 0', () => {
    expect(promptRemaining('image', '')).toBe(32000)
    expect(promptRemaining('video', 'x'.repeat(8000))).toBe(0)
    expect(promptRemaining('video', 'x'.repeat(8001))).toBe(0)
  })
})

describe('槽位校验', () => {
  test('首帧 / 尾帧唯一，参考槽可多选', () => {
    expect(validateSlots([slot('firstFrame', [ref('a', 'A')])])).toEqual([])
    expect(validateSlots([slot('firstFrame', [ref('a', 'A'), ref('b', 'B')])])).toEqual(['firstFrame'])
    expect(validateSlots([slot('reference', [ref('a', 'A'), ref('b', 'B')])])).toEqual([])
  })

  test('必填槽为空时判 invalid', () => {
    const required: WorkbenchSlot = { kind: 'lastFrame', required: true, refs: [] }
    expect(validateSlots([required])).toEqual(['lastFrame'])
  })
})

describe('草稿提交条件', () => {
  test('齐备且报价已知才可提交', () => {
    expect(canSubmit(draft(), { known: true, credits: 10 })).toBe(true)
    expect(canSubmit(draft(), unavailableQuote())).toBe(false)
  })

  test('缺 prompt / 模型 / 规格 / 槽位分别报 issue', () => {
    expect(draftIssues(draft({ prompt: '' }))).toContain('promptEmpty')
    expect(draftIssues(draft({ modelId: null }))).toContain('modelMissing')
    expect(draftIssues(draft({ specId: null }))).toContain('specMissing')
    const invalidSlots = emptySlots('image').map((s) =>
      s.kind === 'firstFrame' ? { ...s, refs: [ref('a', 'A'), ref('b', 'B')] } : s,
    )
    expect(draftIssues(draft({ slots: invalidSlots }))).toContain('slotInvalid')
  })
})

describe('@ 引用候选', () => {
  const refs = [ref('asset-1', 'portrait'), ref('asset-2', 'landscape')]

  test('空查询返回全部，子串大小写不敏感匹配', () => {
    expect(mentionMatches('', refs)).toHaveLength(2)
    expect(mentionMatches('PORT', refs)).toEqual([refs[0]!])
    expect(mentionMatches('land', refs)).toEqual([refs[1]!])
  })

  test('插入记号使用归一 resourceId', () => {
    expect(mentionToken(ref('asset-1', 'portrait'))).toBe('@asset-1')
  })
})

describe('批次筛选与计数', () => {
  const batch = (
    id: string,
    status: WorkbenchBatchItem['status'],
    prompt: string,
  ): WorkbenchBatchItem => ({
    id,
    status,
    createdAt: 0,
    prompt,
    modelId: 'model-1',
    specId: 'spec-1',
    count: 1,
    outputs: [],
  })

  const batches = [
    batch('b1', 'running', 'forest at dawn'),
    batch('b2', 'succeeded', 'city night'),
    batch('b3', 'failed', 'forest path'),
  ]

  test('按状态筛选', () => {
    expect(filterBatches(batches, { ...emptyBatchFilter(), status: 'running' })).toEqual([batches[0]!])
    expect(filterBatches(batches, { ...emptyBatchFilter(), status: 'succeeded' })).toEqual([batches[1]!])
  })

  test('按关键词匹配 prompt', () => {
    const filtered = filterBatches(batches, { ...emptyBatchFilter(), keyword: 'forest' })
    expect(filtered.map((b) => b.id)).toEqual(['b1', 'b3'])
  })

  test('各状态计数', () => {
    const counts = countByStatus(batches)
    expect(counts.running).toBe(1)
    expect(counts.succeeded).toBe(1)
    expect(counts.failed).toBe(1)
    expect(counts.queued).toBe(0)
  })
})

describe('场景筛选', () => {
  const scenes = [
    { id: 's1', title: 'Studio', categoryId: 'c1', description: 'clean backdrop' },
    { id: 's2', title: 'Outdoor', categoryId: 'c2', description: 'mountain trail' },
  ]

  test('按分类与关键词过滤', () => {
    expect(filterScenes(scenes, { categoryId: 'c1', keyword: '' })).toEqual([scenes[0]!])
    expect(filterScenes(scenes, { categoryId: null, keyword: 'mountain' })).toEqual([scenes[1]!])
  })
})

describe('状态色调', () => {
  test('各状态映射到展示色调', () => {
    expect(batchStatusTone('queued')).toBe('info')
    expect(batchStatusTone('running')).toBe('warning')
    expect(batchStatusTone('succeeded')).toBe('success')
    expect(batchStatusTone('cancelled')).toBe('default')
    expect(batchStatusTone('failed')).toBe('danger')
  })
})

import { describe, expect, test } from 'bun:test'
import type {
  AssetSummary,
  EpisodeDraft,
  ShortplayDraft,
  ShortplaySettings,
} from './types'
import { MAX_SCRIPT_CHARS, MODEL_SLOT_IDS } from './types'
import {
  appendEpisode,
  canSubmit,
  createDraft,
  defaultSettings,
  draftIssues,
  emptyEpisode,
  episodeIssues,
  groupAssets,
  isAspectRatio,
  isScriptOverLimit,
  jobStatusTone,
  normalizeSettings,
  patchEpisode,
  removeEpisode,
  scriptLength,
  scriptRemaining,
  selectAspect,
  selectLanguage,
  selectStyle,
  settingsEqual,
  setDraftName,
} from './rules'

const draftWith = (overrides: Partial<ShortplayDraft> = {}): ShortplayDraft => ({
  name: 'Rose and Thorn',
  aspectRatio: '9:16',
  styleId: null,
  languageId: null,
  episodes: [{ id: 'ep-1', title: 'Pilot', scriptText: 'A quiet opening scene.' }],
  ...overrides,
})

describe('字数约束', () => {
  test('去掉空白后计字符数', () => {
    expect(scriptLength('  hello  world \n')).toBe(10)
    expect(scriptLength('短剧 第一集')).toBe(5)
  })

  test('剩余字数不低于 0，超限判定准确', () => {
    expect(scriptRemaining('')).toBe(MAX_SCRIPT_CHARS)
    expect(scriptRemaining('x'.repeat(MAX_SCRIPT_CHARS))).toBe(0)
    expect(scriptRemaining('x'.repeat(MAX_SCRIPT_CHARS + 1))).toBe(0)
    expect(isScriptOverLimit('')).toBe(false)
    expect(isScriptOverLimit('x'.repeat(MAX_SCRIPT_CHARS + 1))).toBe(true)
  })

  test('单集问题：空原文 / 超字数', () => {
    expect(episodeIssues({ id: 'e', title: '', scriptText: '' })).toEqual(['scriptEmpty'])
    expect(episodeIssues({ id: 'e', title: '', scriptText: 'x'.repeat(MAX_SCRIPT_CHARS + 1) })).toContain(
      'scriptTooLong',
    )
    expect(episodeIssues({ id: 'e', title: '', scriptText: 'valid' })).toEqual([])
  })
})

describe('新建草稿提交门禁', () => {
  test('初始草稿单集、默认画幅', () => {
    const draft = createDraft()
    expect(draft.aspectRatio).toBe('9:16')
    expect(draft.episodes).toHaveLength(1)
  })

  test('缺作品名 / 全无原文 / 单集超字数分别报 issue', () => {
    expect(draftIssues(draftWith({ name: '' }))).toContain('nameEmpty')
    expect(draftIssues(draftWith({ episodes: [] }))).toContain('allEpisodesEmpty')
    const longEpisode: EpisodeDraft = {
      id: 'ep-1',
      title: 'Pilot',
      scriptText: 'x'.repeat(MAX_SCRIPT_CHARS + 1),
    }
    expect(draftIssues(draftWith({ episodes: [longEpisode] }))).toContain('episodeTooLong')
  })

  test('条件齐备才可提交', () => {
    expect(canSubmit(draftWith())).toBe(true)
    expect(canSubmit(draftWith({ name: '' }))).toBe(false)
    expect(canSubmit(draftWith({ episodes: [] }))).toBe(false)
  })
})

describe('分集增删改', () => {
  test('追加集、删除集；仅剩一集时禁止删除', () => {
    const draft = draftWith()
    const withAdded = appendEpisode(draft, emptyEpisode('ep-2'))
    expect(withAdded.episodes).toHaveLength(2)

    const removed = removeEpisode(withAdded, 'ep-2')
    expect(removed.episodes).toHaveLength(1)

    const single = removeEpisode(draft, 'ep-1')
    expect(single.episodes).toHaveLength(1)
  })

  test('局部补丁只改目标集', () => {
    const patched = patchEpisode(draftWith(), 'ep-1', { title: 'Renamed', scriptText: 'New text.' })
    expect(patched.episodes[0]?.title).toBe('Renamed')
    expect(patched.episodes[0]?.scriptText).toBe('New text.')
  })

  test('作品名 / 画幅 / 风格 / 语言选择', () => {
    expect(setDraftName(draftWith(), 'New Name').name).toBe('New Name')
    expect(selectAspect(draftWith(), '16:9').aspectRatio).toBe('16:9')
    expect(selectStyle(draftWith(), 'style-1').styleId).toBe('style-1')
    expect(selectLanguage(draftWith(), 'zh').languageId).toBe('zh')
  })

  test('画幅值归一校验', () => {
    expect(isAspectRatio('9:16')).toBe(true)
    expect(isAspectRatio('21:9')).toBe(false)
  })
})

describe('设置归一与脏检查', () => {
  test('默认设置补齐 7 个空模型槽', () => {
    const settings = defaultSettings()
    expect(settings.modelSlots).toHaveLength(MODEL_SLOT_IDS.length)
    expect(settings.modelSlots.every((slot) => slot.modelId === null)).toBe(true)
  })

  test('归一补齐缺失槽位，保留已有选择', () => {
    const normalized = normalizeSettings({
      aspectRatio: '1:1',
      modelSlots: [{ slotId: 'slot-1', modelId: 'model-a', modelLabel: 'Model A' }],
    })
    expect(normalized.modelSlots).toHaveLength(7)
    expect(normalized.modelSlots[0]?.modelId).toBe('model-a')
    expect(normalized.modelSlots[1]?.modelId).toBeNull()
  })

  test('设置相等判定', () => {
    const a = defaultSettings()
    const b = normalizeSettings({})
    expect(settingsEqual(a, b)).toBe(true)
    const c: ShortplaySettings = { ...a, styleId: 'style-1' }
    expect(settingsEqual(a, c)).toBe(false)
  })
})

describe('资产分组与状态色调', () => {
  const asset = (id: string, kind: AssetSummary['kind']): AssetSummary => ({
    id,
    kind,
    label: id,
    locked: false,
    status: 'queued',
    thumbnailUrl: null,
    assetIds: [],
  })

  test('按角色 / 道具 / 场景归并', () => {
    const groups = groupAssets([asset('c1', 'character'), asset('p1', 'prop'), asset('s1', 'scene')])
    expect(groups.character).toHaveLength(1)
    expect(groups.prop).toHaveLength(1)
    expect(groups.scene).toHaveLength(1)
  })

  test('状态映射到展示色调', () => {
    expect(jobStatusTone('queued')).toBe('info')
    expect(jobStatusTone('running')).toBe('warning')
    expect(jobStatusTone('succeeded')).toBe('success')
    expect(jobStatusTone('cancelled')).toBe('default')
    expect(jobStatusTone('failed')).toBe('danger')
  })
})

import { describe, expect, test } from 'bun:test'
import {
  IMPORT_FILTER_ALL,
  deselectVisibleModels,
  existingImportKeys,
  filterImportCandidates,
  filterImportModels,
  importCandidateStatus,
  importFacetOptions,
  importSelectionSummary,
  initialImportSelection,
  invertVisibleSelection,
  isExistingImportModel,
  normalizeFetchModelKey,
  selectExistingImportModels,
  selectVisibleModels,
  selectedImportCandidates,
} from './import-selection'
import type { UpstreamCandidateRow } from './axes/provider-probe'

function candidate(partial: Partial<UpstreamCandidateRow>): UpstreamCandidateRow {
  return {
    modelKey: 'gpt-4',
    displayName: 'GPT 4',
    capability: 'text',
    protocol: 'openai.chat',
    ...partial,
  }
}

const CANDIDATES: UpstreamCandidateRow[] = [
  candidate({ modelKey: 'gpt-4', displayName: 'GPT 4', capability: 'text', protocol: 'openai.chat' }),
  candidate({ modelKey: 'gpt-image-1', displayName: 'GPT Image', capability: 'image', protocol: 'openai.images' }),
  candidate({ modelKey: 'minimax-video', displayName: 'MiniMax Video', capability: 'video', protocol: 'minimax.video' }),
  candidate({ modelKey: 'gpt-4', displayName: 'Duplicate Key', capability: 'text', protocol: 'openai.chat' }),
]

describe('import-selection 纯逻辑', () => {
  test('候选搜索：按 modelKey / displayName 大小写不敏感匹配，空关键词返回全部', () => {
    const filters = { keyword: '', capability: IMPORT_FILTER_ALL, protocol: IMPORT_FILTER_ALL }
    expect(filterImportCandidates(CANDIDATES, filters)).toHaveLength(4)
    expect(filterImportCandidates(CANDIDATES, { ...filters, keyword: 'IMAGE' }).map((item) => item.modelKey)).toEqual([
      'gpt-image-1',
    ])
    expect(
      filterImportCandidates(CANDIDATES, { ...filters, keyword: 'minimax video' }).map((item) => item.modelKey),
    ).toEqual(['minimax-video'])
    expect(filterImportCandidates(CANDIDATES, { ...filters, keyword: '  missing  ' })).toEqual([])
  })

  test('能力 / 协议筛选：单维与组合过滤，all 不过滤', () => {
    const filters = { keyword: '', capability: IMPORT_FILTER_ALL, protocol: IMPORT_FILTER_ALL }
    expect(
      filterImportCandidates(CANDIDATES, { ...filters, capability: 'image' }).map((item) => item.modelKey),
    ).toEqual(['gpt-image-1'])
    expect(
      filterImportCandidates(CANDIDATES, { ...filters, protocol: 'openai.chat' }).map((item) => item.modelKey),
    ).toEqual(['gpt-4', 'gpt-4'])
    expect(
      filterImportCandidates(CANDIDATES, { ...filters, capability: 'text', protocol: 'minimax.video' }),
    ).toEqual([])
    expect(
      filterImportCandidates(CANDIDATES, { ...filters, keyword: 'gpt', capability: 'text', protocol: 'openai.chat' }).map(
        (item) => item.modelKey,
      ),
    ).toEqual(['gpt-4', 'gpt-4'])
  })

  test('筛选选项派生：去重、忽略空值、稳定排序', () => {
    const candidates = [
      candidate({ modelKey: 'a', capability: 'video', protocol: 'minimax.video' }),
      candidate({ modelKey: 'b', capability: 'image', protocol: 'openai.images' }),
      candidate({ modelKey: 'c', capability: 'text', protocol: 'openai.chat' }),
      candidate({ modelKey: 'd', capability: 'image', protocol: '' }),
      candidate({ modelKey: 'e', capability: '  ', protocol: 'openai.images' }),
    ]
    expect(importFacetOptions(candidates)).toEqual({
      capabilities: ['image', 'text', 'video'],
      protocols: ['minimax.video', 'openai.chat', 'openai.images'],
    })
    expect(importFacetOptions([])).toEqual({ capabilities: [], protocols: [] })
  })

  test('模型键归一与旧关键字过滤兼容', () => {
    expect(normalizeFetchModelKey('  models/GPT-Image  ')).toBe('gpt-image')
    expect(normalizeFetchModelKey('OpenAI/GPT-4')).toBe('openai/gpt-4')
    expect(filterImportModels(['gpt-4', 'gpt-image'], 'IMAGE')).toEqual(['gpt-image'])
    expect(filterImportModels(['gpt-4', 'gpt-image'], '   ')).toEqual(['gpt-4', 'gpt-image'])
  })

  test('已存在模型默认勾选（兼容旧签名）：归一后匹配 modelKey 与 providerModelKey 别名', () => {
    expect(selectExistingImportModels(['models/GPT-Image', 'new-model'], ['gpt-image'])).toEqual([
      'models/GPT-Image',
    ])
    expect(selectExistingImportModels(['gpt-4', 'new-model'], ['GPT-4', 'gpt-4-provider'])).toEqual(['gpt-4'])
  })

  test('候选级初始勾选：只选已存在候选、新模型不选、重复候选键只选一次', () => {
    const selected = initialImportSelection(CANDIDATES, ['gpt-4', 'models/MiniMax-Video'])
    expect(selected).toEqual(['gpt-4', 'minimax-video'])
    expect(initialImportSelection(CANDIDATES, [])).toEqual([])
    expect(initialImportSelection([], ['gpt-4'])).toEqual([])
  })

  test('全选当前可见：并入可见集合、保留筛选外已选、去重', () => {
    expect(selectVisibleModels(['hidden'], ['a', 'b', 'a'])).toEqual(['hidden', 'a', 'b'])
    expect(selectVisibleModels(['a', 'hidden'], ['a', 'b'])).toEqual(['a', 'hidden', 'b'])
    expect(selectVisibleModels([], [])).toEqual([])
  })

  test('取消当前可见：只移除可见集合，筛选外已选保留', () => {
    expect(deselectVisibleModels(['a', 'hidden', 'b'], ['a', 'b'])).toEqual(['hidden'])
    expect(deselectVisibleModels(['hidden'], ['a'])).toEqual(['hidden'])
    expect(deselectVisibleModels(['a', 'b'], [])).toEqual(['a', 'b'])
  })

  test('反选当前可见：可见内翻转，筛选外已选保持原样', () => {
    expect(invertVisibleSelection(['a', 'hidden'], ['a', 'b', 'c'])).toEqual(['hidden', 'b', 'c'])
    expect(invertVisibleSelection([], ['a', 'b'])).toEqual(['a', 'b'])
    expect(invertVisibleSelection(['a', 'b', 'hidden'], ['a', 'b'])).toEqual(['hidden'])
  })

  test('空态判定：无候选优先于无匹配', () => {
    expect(importCandidateStatus([], [])).toBe('no_candidates')
    expect(importCandidateStatus(CANDIDATES, [])).toBe('no_match')
    expect(importCandidateStatus(CANDIDATES, [CANDIDATES[0]!])).toBe('ready')
  })

  test('选中 → 提交列表：只回传选中候选，保持候选顺序、忽略未知键、重复键去重', () => {
    const selected = selectedImportCandidates(CANDIDATES, ['minimax-video', 'unknown', 'gpt-4'])
    expect(selected.map((item) => item.modelKey)).toEqual(['gpt-4', 'minimax-video'])
    expect(selectedImportCandidates(CANDIDATES, [])).toEqual([])
    expect(selectedImportCandidates(CANDIDATES, ['unknown'])).toEqual([])
    expect(selectedImportCandidates([], ['gpt-4'])).toEqual([])
  })

  test('选中摘要：总数、可见已选数、全选判定与空选择', () => {
    expect(importSelectionSummary(['a', 'b'], ['b', 'hidden'])).toEqual({
      selectedCount: 2,
      visibleCount: 2,
      selectedVisibleCount: 1,
      allVisibleSelected: false,
      hasSelection: true,
    })
    expect(importSelectionSummary(['a', 'b'], ['a', 'b'])).toEqual({
      selectedCount: 2,
      visibleCount: 2,
      selectedVisibleCount: 2,
      allVisibleSelected: true,
      hasSelection: true,
    })
    expect(importSelectionSummary([], [])).toEqual({
      selectedCount: 0,
      visibleCount: 0,
      selectedVisibleCount: 0,
      allVisibleSelected: false,
      hasSelection: false,
    })
    expect(importSelectionSummary(['a', 'a'], ['a']).allVisibleSelected).toBe(true)
  })

  test('已存在判定：归一集合同时覆盖 modelKey 与 providerModelKey', () => {
    const existing = existingImportKeys(['GPT-4', 'models/gpt-image-1'])
    expect(existing.has('gpt-4')).toBe(true)
    expect(isExistingImportModel(CANDIDATES[0]!, existing)).toBe(true)
    expect(isExistingImportModel(CANDIDATES[1]!, existing)).toBe(true)
    expect(isExistingImportModel(CANDIDATES[2]!, existing)).toBe(false)
  })
})

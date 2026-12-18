import { describe, expect, test } from 'bun:test'
import type {
  EcommerceDraft,
  EcommerceReferenceItem,
  EcommerceReferenceRef,
  EcommerceRound,
} from './types'
import {
  canAddReference,
  canSubmit,
  clampCount,
  countOutputsByStatus,
  draftIssues,
  emptyReferences,
  emptyUrlParams,
  filterRounds,
  flowSteps,
  parseEcommerceUrlParams,
  referenceCapacity,
  referenceTotal,
  summaryRows,
  unavailableQuote,
  validateProductName,
} from './rules'

const ref = (resourceId: string, label: string): EcommerceReferenceRef => ({
  resourceId,
  version: null,
  label,
})

const item = (role: EcommerceReferenceItem['role'], refs: EcommerceReferenceRef[]): EcommerceReferenceItem => ({
  role,
  refs,
})

const draft = (overrides: Partial<EcommerceDraft> = {}): EcommerceDraft => ({
  sceneId: 'scene-1',
  references: emptyReferences(),
  referenceMethod: 'product',
  productName: 'Studio Lamp',
  phrases: [],
  prompt: 'soft daylight',
  platformIds: ['platform-1'],
  languageId: 'language-1',
  regionIds: [],
  modelId: 'model-1',
  ratioId: 'ratio-1',
  clarityId: 'clarity-1',
  count: 1,
  modelPhotos: false,
  creative: { tone: null, fontStyle: null, colorRhythm: null, infoDensity: null, layout: null },
  ...overrides,
})

describe('张数夹取', () => {
  test('下限 1 上限 30，非法输入回退 1', () => {
    expect(clampCount(0)).toBe(1)
    expect(clampCount(1)).toBe(1)
    expect(clampCount(30)).toBe(30)
    expect(clampCount(99)).toBe(30)
    expect(clampCount(Number.NaN)).toBe(1)
  })
})

describe('参考素材上限', () => {
  test('槽位 = 24 - 模特图数量', () => {
    const references = [item('model', [ref('m1', 'Model 1'), ref('m2', 'Model 2')])]
    expect(referenceCapacity(references)).toBe(22)
    expect(canAddReference(references, 'mainImage').remaining).toBe(22)
  })

  test('非模特角色占用总量，超槽位拒绝', () => {
    const references = [item('mainImage', Array.from({ length: 24 }, (_, i) => ref(`r${i}`, `R${i}`)))]
    expect(referenceCapacity(references)).toBe(0)
    expect(canAddReference(references, 'detail').allowed).toBe(false)
  })

  test('引用总数派生', () => {
    expect(referenceTotal(draft({ references: [item('mainImage', [ref('a', 'A')])] }).references)).toBe(1)
  })
})

describe('商品名校验', () => {
  test('空名 / 超长分别报错，通过返回 null', () => {
    expect(validateProductName('   ')).toBe('empty')
    expect(validateProductName('x'.repeat(41))).toBe('tooLong')
    expect(validateProductName('Lamp')).toBeNull()
  })
})

describe('草稿提交条件', () => {
  test('齐备且报价已知才可提交', () => {
    expect(canSubmit(draft(), { known: true, credits: 10 })).toBe(true)
    expect(canSubmit(draft(), unavailableQuote())).toBe(false)
  })

  test('缺场景 / 商品名 / 模型分别报 issue', () => {
    expect(draftIssues(draft({ sceneId: null }))).toContain('sceneMissing')
    expect(draftIssues(draft({ productName: '' }))).toContain('productNameEmpty')
    expect(draftIssues(draft({ productName: 'x'.repeat(41) }))).toContain('productNameTooLong')
    expect(draftIssues(draft({ modelId: null }))).toContain('modelMissing')
  })
})

describe('配置摘要', () => {
  test('派生 9 项配置行', () => {
    const rows = summaryRows(draft())
    expect(rows).toHaveLength(9)
    expect(rows.map((row) => row.id)).toEqual([
      'scene',
      'references',
      'productName',
      'market',
      'language',
      'model',
      'ratio',
      'count',
      'creative',
    ])
  })
})

describe('画廊筛选与计数', () => {
  const round = (id: string, status: EcommerceRound['outputs'][number]['status']): EcommerceRound => ({
    id,
    createdAt: 0,
    outputs: [{ id: `${id}-o`, thumbnailUrl: null, status }],
  })

  const rounds = [round('r1', 'running'), round('r2', 'succeeded'), round('r3', 'failed')]

  test('按状态筛选', () => {
    expect(filterRounds(rounds, { status: 'running', keyword: '' })).toEqual([rounds[0]!])
    expect(filterRounds(rounds, { status: 'succeeded', keyword: '' })).toEqual([rounds[1]!])
  })

  test('按关键词匹配素材 id', () => {
    expect(filterRounds(rounds, { status: 'all', keyword: 'r3' })).toEqual([rounds[2]!])
  })

  test('各状态计数', () => {
    const counts = countOutputsByStatus(rounds.flatMap((item) => item.outputs))
    expect(counts.running).toBe(1)
    expect(counts.succeeded).toBe(1)
    expect(counts.failed).toBe(1)
    expect(counts.queued).toBe(0)
  })
})

describe('流程步骤', () => {
  test('AI 流五步，直出三步', () => {
    expect(flowSteps('ai')).toHaveLength(5)
    expect(flowSteps('direct')).toEqual(['material', 'generate', 'deliver'])
  })
})

describe('URL 入参解析', () => {
  test('解析画布 / 节点 / 参考图 / 模型 / 新建标记', () => {
    const parsed = parseEcommerceUrlParams(
      '?project=p1&focus=brief&canvas=c1&agentNode=n1&reference=a&reference=b&imageModel=m1&new=1',
    )
    expect(parsed.projectId).toBe('p1')
    expect(parsed.focus).toBe('brief')
    expect(parsed.canvasId).toBe('c1')
    expect(parsed.agentNodeId).toBe('n1')
    expect(parsed.referenceIds).toEqual(['a', 'b'])
    expect(parsed.imageModel).toBe('m1')
    expect(parsed.newProject).toBe(true)
  })

  test('空搜索串回退空入参', () => {
    expect(parseEcommerceUrlParams('')).toEqual(emptyUrlParams())
  })
})

import { describe, expect, test } from 'bun:test'
import { CREATABLE_NODE_TYPES } from './registry'
import { parseNodeType } from './document'
import {
  acceptsSlotKind,
  declarationsFor,
  findDeclaration,
  isContainerType,
  offeredKindOfType,
  slotDeclarationFor,
} from './field-declarations'
import artifact from './generated/node-declarations.json'
import type { NodeType } from './types'

/**
 * 语义检查（§9.5）：声明收敛后前端只剩适配器，这里校验生成物本身的形状与不变量。
 * 陈旧与否由后端 `TestDeclarationArtifactCurrent` 判（逐字节），本文件判"生成物说得通"。
 */

interface GeneratedRef {
  kind: 'slot' | 'scope'
  accept?: string[]
  sources?: string[]
  roles?: string[]
  max?: number
  containerTarget?: boolean
}

interface GeneratedField {
  key: string
  path: string
  domain: string
  kind: string
  control: string
  optionsFrom?: string
  values?: string[]
  required?: boolean
  readers: string[]
  writers: string[]
  ref?: GeneratedRef
}

interface GeneratedType {
  type: string
  container: boolean
  offers?: string
  fields: GeneratedField[]
}

const GENERATED_TYPES = artifact.types as GeneratedType[]
const GENERATED_BY_TYPE = new Map(GENERATED_TYPES.map((entry) => [entry.type, entry]))
const RUNTIME_TYPES = ['image', 'video', 'audio']

function generated(type: NodeType): GeneratedType {
  const entry = GENERATED_BY_TYPE.get(type)
  if (!entry) throw new Error(`生成物缺少类型 ${type}`)
  return entry
}

describe('生成物 ↔ 适配器（B3 收敛）', () => {
  test('① 7 个可创建类型都有非空表，且 CREATABLE ⊆ 生成物类型', () => {
    expect(CREATABLE_NODE_TYPES).toHaveLength(7)
    for (const type of CREATABLE_NODE_TYPES) {
      expect(declarationsFor(type).length, `${type} 字段表为空`).toBeGreaterThan(0)
      expect(GENERATED_BY_TYPE.has(type), `${type} 不在生成物里`).toBe(true)
    }
    const generatedTypes = new Set(GENERATED_TYPES.map((entry) => entry.type))
    for (const type of CREATABLE_NODE_TYPES) expect(generatedTypes.has(type)).toBe(true)
  })

  test('② 容器 frame / submap：container=true 且无 scopeId；其余类型有 scopeId', () => {
    for (const type of ['frame', 'submap'] as const) {
      expect(generated(type).container).toBe(true)
      expect(isContainerType(type)).toBe(true)
      expect(declarationsFor(type).some((field) => field.key === 'scopeId')).toBe(false)
    }
    for (const type of CREATABLE_NODE_TYPES.filter((entry) => entry !== 'frame' && entry !== 'submap')) {
      expect(generated(type).container, `${type} 不该是容器`).toBe(false)
      expect(isContainerType(type)).toBe(false)
      expect(declarationsFor(type).some((field) => field.key === 'scopeId'), `${type} 缺 scopeId`).toBe(true)
    }
  })

  test('③ 运行域只在 image / video / audio：writers 只有 program，readers 含 user 与 agent', () => {
    const runtimeHosts = GENERATED_TYPES.filter((entry) =>
      entry.fields.some((field) => field.domain === 'runtime'),
    ).map((entry) => entry.type)
    expect(new Set(runtimeHosts)).toEqual(new Set(RUNTIME_TYPES))

    for (const type of RUNTIME_TYPES as NodeType[]) {
      const runtime = declarationsFor(type).filter((field) => field.domain === 'runtime')
      expect(runtime.length).toBeGreaterThan(0)
      for (const field of runtime) {
        expect(field.writers, `${type}.${field.key} 运行域只许 program 写`).toEqual(['program'])
        expect(field.readers).toContain('user')
        expect(field.readers).toContain('agent')
      }
    }
  })

  test('④ 结构域 writers 不含 agent', () => {
    for (const entry of GENERATED_TYPES) {
      for (const field of entry.fields.filter((item) => item.domain === 'structural')) {
        expect(field.writers, `${entry.type}.${field.key} 结构域不得给 agent 写`).not.toContain('agent')
      }
    }
  })

  test('⑤ 每类型 key / path 唯一；enum 必有 values；外部候选字段无 values 且带 optionsFrom', () => {
    for (const entry of GENERATED_TYPES) {
      const keys = entry.fields.map((field) => field.key)
      const paths = entry.fields.map((field) => field.path)
      expect(new Set(keys).size, `${entry.type} 有重复 key`).toBe(keys.length)
      expect(new Set(paths).size, `${entry.type} 有重复 path`).toBe(paths.length)
      for (const field of entry.fields) {
        if (field.kind === 'enum') {
          expect(field.values?.length, `${entry.type}.${field.key} 是 enum 但没有 values`).toBeGreaterThan(0)
        }
        if (field.optionsFrom !== undefined) {
          expect(field.kind, `${entry.type}.${field.key} 外部候选必须编辑 string`).toBe('string')
          expect(field.values, `${entry.type}.${field.key} 外部候选不得带静态 values`).toBeUndefined()
        }
      }
    }
    for (const type of ['image', 'video'] as const) {
      for (const key of ['ratio', 'resolution', 'quality'] as const) {
        const field = findDeclaration(type, key)
        expect(field?.kind).toBe('string')
        expect(field?.optionsFrom).toBe('capability')
        expect(field?.values).toBeUndefined()
      }
      const ratio = findDeclaration(type, 'ratio')
      expect(ratio?.required).toBe(true)
      expect(ratio?.control).toBe('ratio')
    }
    for (const type of ['image', 'video', 'audio'] as const) {
      expect(findDeclaration(type, 'model')?.optionsFrom).toBe('modelCatalog')
    }
  })

  test('⑥ 生成物类型集合 ⊆ 派生词表；未声明类型适配成空表', () => {
    for (const entry of GENERATED_TYPES) {
      // 走 parseNodeType：落回 'unknown' 就说明词表与生成物脱节（D-CANVAS-09）。
      const parsed: string = parseNodeType(entry.type)
      expect(parsed).toBe(entry.type)
    }
    expect(declarationsFor('convert' as NodeType)).toEqual([])
    expect(declarationsFor('unknown')).toEqual([])
    expect(isContainerType('unknown')).toBe(false)
    expect(isContainerType('convert' as NodeType)).toBe(false)
  })

  test('⑦ 每条字段都声明了 control，且 control 与 kind 相容（v2 生成物）', () => {
    const allowed = new Set(['text', 'longtext', 'number', 'select', 'ratio', 'stepper', 'switch', 'none'])
    const compatible: Record<string, readonly string[]> = {
      text: ['string'],
      longtext: ['string'],
      number: ['number'],
      select: ['enum', 'string'],
      ratio: ['enum', 'string'],
      stepper: ['number'],
      switch: ['bool'],
    }
    for (const entry of GENERATED_TYPES) {
      for (const field of entry.fields) {
        expect(allowed.has(field.control), `${entry.type}.${field.key} control=${field.control}`).toBe(true)
        const kinds = compatible[field.control]
        if (kinds) {
          expect(kinds, `${entry.type}.${field.key} control 与 kind 错配`).toContain(field.kind)
        }
        if ((field.control === 'select' || field.control === 'ratio') && field.kind === 'string') {
          expect(field.optionsFrom, `${entry.type}.${field.key} select/ratio 编辑 string 必须声明 optionsFrom`).toBeDefined()
        }
      }
    }
    // 关键取值口径：正文/提示词多行、标题单行、比例图标网格、张数胶囊步进、锁定开关、运行域与归属不可编辑。
    expect(findDeclaration('text', 'content')?.control).toBe('longtext')
    expect(findDeclaration('image', 'prompt')?.control).toBe('longtext')
    expect(findDeclaration('frame', 'title')?.control).toBe('text')
    expect(findDeclaration('image', 'ratio')?.control).toBe('ratio')
    expect(findDeclaration('image', 'count')?.control).toBe('stepper')
    expect(findDeclaration('text', 'locked')?.control).toBe('switch')
    expect(findDeclaration('draw', 'drawing')?.control).toBe('none')
    expect(findDeclaration('image', 'outputs')?.control).toBe('none')
  })

  test('⑧ scopeId 一律 control=none（归属不在面板编辑）', () => {
    for (const entry of GENERATED_TYPES) {
      for (const field of entry.fields.filter((item) => item.key === 'scopeId')) {
        expect(field.control, `${entry.type}.scopeId 不得可编辑`).toBe('none')
      }
    }
  })

  test('⑨ v3 槽位声明：references 字段带 ref 块；offers 与 accept 从生成物派生', () => {
    for (const type of ['image', 'video', 'draw', 'audio'] as const) {
      const slotDecl = slotDeclarationFor(type)
      expect(slotDecl, `${type} 缺 references 槽位声明`).toBeDefined()
      expect(slotDecl?.kind).toBe('slot')
      expect(slotDecl?.accept?.length).toBeGreaterThan(0)
      expect(slotDecl?.sources).toEqual(['node', 'literal'])
    }
    // frame / submap / text 不登记输入槽位。
    expect(slotDeclarationFor('frame')).toBeUndefined()
    expect(slotDeclarationFor('submap')).toBeUndefined()
    expect(slotDeclarationFor('text')).toBeUndefined()

    expect(offeredKindOfType('text')).toBe('text')
    expect(offeredKindOfType('image')).toBe('media.image')
    expect(offeredKindOfType('video')).toBe('media.video')
    expect(offeredKindOfType('draw')).toBe('media.image')
    expect(offeredKindOfType('audio')).toBe('media.audio')

    expect(acceptsSlotKind('image', 'text')).toBe(true)
    expect(acceptsSlotKind('image', 'media.audio')).toBe(false)
    // 未知类型 / 未声明槽位 → undefined，调用方 fail-closed，不猜。
    expect(offeredKindOfType('unknown')).toBeUndefined()
    expect(acceptsSlotKind('unknown', 'text')).toBeUndefined()
  })
})
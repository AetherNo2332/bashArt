import { describe, expect, test } from 'bun:test'
import { panelFieldsFor, PANEL_DOMAINS } from './panel-fields'
import { panelFieldsForSection, PANEL_SECTION_ORDER, sectionFor } from './panel-sections'
import { CREATABLE_NODE_TYPES, descriptorFor } from './registry'

/**
 * 分区映射只由 domain + control 派生：钉住"字段不按名字落区"，
 * 且每个分区的字段数 = 声明里落到该分区的可编辑字段数（无第二套白名单）。
 */

describe('sectionFor 字段 → 分区映射', () => {
  test('content 正文控件进 editor，content 数字与 setting 字段进 params', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      for (const field of panelFieldsForSection(type, 'editor')) {
        expect(field.domain, `${type}.${field.key}`).toBe('content')
        expect(['text', 'longtext']).toContain(field.control)
      }
      for (const field of panelFieldsForSection(type, 'params')) {
        const settingField = field.domain === 'setting'
        const contentNumeric = field.domain === 'content' && (field.control === 'number' || field.control === 'stepper')
        expect(settingField || contentNumeric, `${type}.${field.key}`).toBe(true)
      }
    }
  })

  test('分区只有 editor / params 两组（structure 已整段移除）', () => {
    expect(PANEL_SECTION_ORDER).toEqual(['editor', 'params'])
  })

  test('全部面板字段恰好落到两个分区之一，无遗漏无重复', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      const all = PANEL_DOMAINS.flatMap((domain) => panelFieldsFor(type, domain))
      const assigned = PANEL_SECTION_ORDER.flatMap((section) =>
        panelFieldsForSection(type, section).map((field) => field.key),
      )
      expect(assigned.length).toBe(all.length)
      expect(new Set(assigned).size).toBe(assigned.length)
    }
  })

  test('分区谓词与字段清单一致（有字段才渲染该分区）', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      for (const section of PANEL_SECTION_ORDER) {
        const fields = panelFieldsForSection(type, section)
        expect(fields.length >= 0).toBe(true)
        // 面板渲染谓词 = fields.length > 0，这里顺带钉住 editor 只在有正文控件时出现。
        if (section === 'editor') {
          expect(fields.length > 0).toBe(
            panelFieldsFor(type, 'content').some(
              (field) => field.control !== 'number' && field.control !== 'stepper',
            ),
          )
        }
      }
    }
  })

  test('几何与运行域字段经 sectionFor 返回 undefined（不进面板，不抛错）', () => {
    expect(
      sectionFor({
        key: 'x',
        path: 'geometry.x',
        domain: 'structural',
        kind: 'number',
        control: 'number',
        readers: [],
        writers: [],
      }),
    ).toBeUndefined()
    expect(
      sectionFor({
        key: 'status',
        path: 'runtime.status',
        domain: 'runtime',
        kind: 'string',
        control: 'none',
        readers: [],
        writers: [],
      }),
    ).toBeUndefined()
  })

  test('注册表可编辑内容类型的长文本字段进 editor（Markdown 编辑区的派生依据）', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      const descriptor = descriptorFor(type)
      if (descriptor?.editableContent !== true) continue
      const editorFields = panelFieldsForSection(type, 'editor')
      expect(editorFields.length).toBeGreaterThan(0)
      for (const field of editorFields) expect(field.control).toBe('longtext')
    }
  })
})
import { describe, expect, test } from 'bun:test'
import { declarationsFor } from './field-declarations'
import { fieldLabelKey, panelFieldsFor, panelHasDomain, PANEL_DOMAINS } from './panel-fields'
import { CREATABLE_NODE_TYPES } from './registry'

/**
 * 面板字段口径的唯一出口：面板与表单都从这里取字段。
 * 这里钉住三条不变量——不返回声明外字段、不返回不可编辑字段、只按 domain/control 分组，
 * 以及"几何不进面板"（几何在画布上拖、在 toolbar 上锁）。
 */

/** 面板永不显示的声明字段：几何属拖拽/toolbar，归属属 authz。 */
const NEVER_PANELLED = new Set(['x', 'y', 'width', 'height', 'locked', 'scopeId'])

describe('panelFieldsFor（面板字段唯一过滤口径）', () => {
  test('对 7 个类型都不返回声明外字段，且全部可写且 control ≠ none', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      const declared = new Set(declarationsFor(type).map((field) => field.key))
      for (const domain of PANEL_DOMAINS) {
        for (const field of panelFieldsFor(type, domain)) {
          expect(declared.has(field.key), `${type}.${field.key} 不在声明里`).toBe(true)
          expect(field.domain, `${type}.${field.key} 分错 domain`).toBe(domain)
          expect(field.writers, `${type}.${field.key} 不可写却出现在面板`).toContain('user')
          expect(field.control, `${type}.${field.key} 不该出控件`).not.toBe('none')
        }
      }
    }
  })

  test('运行域、归属与几何字段从不进面板', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      const shown = new Set(PANEL_DOMAINS.flatMap((domain) => panelFieldsFor(type, domain).map((field) => field.key)))
      for (const field of declarationsFor(type)) {
        if (field.domain === 'runtime' || NEVER_PANELLED.has(field.key)) {
          expect(shown.has(field.key), `${type}.${field.key} 不应出现在面板`).toBe(false)
        }
      }
    }
  })

  test('PANEL_DOMAINS 只有 content / setting 两组（structural 已整段移除）', () => {
    expect(PANEL_DOMAINS).toEqual(['content', 'setting'])
  })

  test('每个类型每个 section 的字段数 = 声明里该域可编辑字段数（无第二套白名单）', () => {
    for (const type of CREATABLE_NODE_TYPES) {
      for (const domain of PANEL_DOMAINS) {
        const expected = declarationsFor(type).filter(
          (field) => field.domain === domain && field.writers.includes('user') && field.control !== 'none',
        ).length
        expect(panelFieldsFor(type, domain).length, `${type}/${domain}`).toBe(expected)
        expect(panelHasDomain(type, domain)).toBe(expected > 0)
      }
    }
  })

  test('fieldLabelKey 走 canvas.field.<key> 约定', () => {
    expect(fieldLabelKey(declarationsFor('text')[0]!)).toMatch(/^canvas\.field\./)
  })
})
import type { MessageKey } from '@/i18n'
import { declarationsFor, type FieldDeclaration, type FieldDomain } from './field-declarations'
import type { NodeType } from './types'

/**
 * 面板字段的**唯一过滤口径**：面板（分组标题/是否出 section）与表单（渲染哪些控件）
 * 都只从这里取字段，避免同一套"可写 + 域白名单"写两遍而漂移。
 *
 * 三条判据全部来自声明，不看字段名字面量：
 * - `domain` 决定落在哪个 section；
 * - `writers` 含 `user` 才可编辑；
 * - `control !== 'none'` 才画控件（运行域回写、笔迹、归属事实都是 `none`）。
 *
 * **几何不进面板**（`x` / `y` / `width` / `height` / `locked`）：画布上直接拖、toolbar 上锁；
 * 它们的 `Control` 声明照旧保留（API / agent 仍可写），只是这里不再取 `structural` 域。
 */

export type PanelDomain = Extract<FieldDomain, 'content' | 'setting'>

/** 面板 section 顺序（与老 composer 的 editor → params 一致）。 */
export const PANEL_DOMAINS: readonly PanelDomain[] = ['content', 'setting']

export function panelFieldsFor(type: NodeType, domain: PanelDomain): readonly FieldDeclaration[] {
  return declarationsFor(type).filter(
    (field) =>
      field.domain === domain && field.writers.includes('user') && field.control !== 'none',
  )
}

export function panelHasDomain(type: NodeType, domain: PanelDomain): boolean {
  return panelFieldsFor(type, domain).length > 0
}

/**
 * 该类型是否参与"单击唤出创作面板"：只要有一个可编辑的内容 / 设定域字段就算。
 *
 * 为什么要这个判据：老项目对 `Drawing` / `Script` / `Panorama` 这类"没有提示词可编"的节点
 * 不弹创作面板（`project.tsx:1347-1364`）；本项目同类情况是 `drawing`（只有 `drawing` 字段，
 * `control === 'none'`）与 `submap`（没有任何内容 / 设定域字段）。让它们单击弹一张空面板
 * 只会制造噪音，所以唤出入口统一用声明派生，不写类型名单。
 */
export function panelHasEditableFields(type: NodeType): boolean {
  return PANEL_DOMAINS.some((domain) => panelHasDomain(type, domain))
}

/** 字段标签 key 的约定：`canvas.field.<扁平 key>`（由 `bun run i18n:gen` 对照声明校验）。 */
export function fieldLabelKey(field: FieldDeclaration): MessageKey {
  return fieldLabelKeyForKey(field.key)
}

/** 按扁平 key 取标签 key：给 `ChangeOp.notes` 这类只有字段 key、没有声明对象的回执用。 */
export function fieldLabelKeyForKey(key: string): MessageKey {
  return `canvas.field.${key}` as MessageKey
}

/** 枚举字段候选项的文案 key 约定：`canvas.field.<扁平 key>.<取值>`；缺译文时调用方回落原值。 */
export function fieldOptionLabelKey(field: FieldDeclaration, option: string): MessageKey {
  return `canvas.field.${field.key}.${option}` as MessageKey
}

/** 候选项展示文案：按约定 key 取译文，缺译文（运行时回落为 key 本身）时原样展示取值。 */
export function resolveFieldOptionLabel(
  field: FieldDeclaration,
  option: string,
  t: (key: MessageKey) => string,
): string {
  const key = fieldOptionLabelKey(field, option)
  return t(key) === key ? option : t(key)
}

/** 按扁平 key 取字段展示名：ChangeOp.notes 只有字段 key；缺译文时回落 key 本身。 */
export function resolveFieldLabel(key: string, t: (key: MessageKey) => string): string {
  const labelKey = fieldLabelKeyForKey(key)
  return t(labelKey) === labelKey ? key : t(labelKey)
}
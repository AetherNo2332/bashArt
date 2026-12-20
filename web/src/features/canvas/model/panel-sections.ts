import type { MessageKey } from '@/i18n'
import type { FieldDeclaration } from './field-declarations'
import { panelFieldsFor, PANEL_DOMAINS } from './panel-fields'
import type { NodeType } from './types'

/**
 * 面板呈现分区（老 composer 的 editor / references / params / footer 在新面板的落点）。
 *
 * 分区是**呈现**概念，只由 `domain` + `control` 派生（`sectionFor`），不按字段名判断：
 * - content 的文本类 → editor（编辑区），content 的 number → params（数量等生成参数）；
 * - setting 域 → params（模型 / 比例 / 种子 / 时长）；
 * - 几何与归属不进面板：`x` / `y` / `width` / `height` / `locked` 在画布上拖、在 toolbar 上锁，
 *   所以没有 structure 分区（旧结构尾巴已整段移除）。
 * - references 是固定骨架槽位（D-B03），footer 是生成动作区（D-B01/D-B02），都不走这里。
 *
 * 落点：本文件在 `model/`——它是纯派生，`ui/` 只消费结果，不在组件里算分区。
 */
export type PanelSection = 'editor' | 'params'

/** 分区渲染顺序：编辑区 → 参数区（对齐老 composer 自上而下的排布）。 */
export const PANEL_SECTION_ORDER: readonly PanelSection[] = ['editor', 'params']

/**
 * 字段 → 分区的**唯一映射表**（本文件一处，别处不再分发）：
 *
 * | 声明 domain | control | 呈现分区 |
 * | --- | --- | --- |
 * | content | text / longtext | editor（正文编辑区） |
 * | content | number | params（数量等生成参数，老 composer 底部参数簇） |
 * | setting | 任意可编辑 | params（模型 / 比例 / 种子 / 时长） |
 *
 * runtime / structural / `control === 'none'` 已被 `panelFieldsFor` 滤除；
 * 返回 undefined = 不进面板（防御式，不静默塞进某个分区）。
 */
/**
 * 数字输入类控件：content 域里这些控件进 params（数量等生成参数），其余 content 控件进 editor。
 * `number` 是普通数字输入，`stepper` 是「快捷胶囊 + 步进」数字选择器（生成张数）。
 */
const NUMERIC_CONTROLS: ReadonlySet<FieldDeclaration['control']> = new Set(['number', 'stepper'])

export function sectionFor(field: FieldDeclaration): PanelSection | undefined {
  if (field.domain === 'setting') return 'params'
  if (field.domain === 'content') return NUMERIC_CONTROLS.has(field.control) ? 'params' : 'editor'
  return undefined
}

/** 取某分区在该类型下的全部面板字段（过滤口径仍只走 `panelFieldsFor`）。 */
export function panelFieldsForSection(
  type: NodeType,
  section: PanelSection,
): readonly FieldDeclaration[] {
  return PANEL_DOMAINS.flatMap((domain) => panelFieldsFor(type, domain)).filter(
    (field) => sectionFor(field) === section,
  )
}

/**
 * 参数区折叠标题的文案 key（老 composer 的 parameters 手风琴带标题）。
 * 编辑区没有标题——老 composer 的 header 之下直接是编辑区，不另起"内容"小标题。
 */
export const PARAMS_LABEL_KEY: MessageKey = 'canvas.nodePanel.section.settings'
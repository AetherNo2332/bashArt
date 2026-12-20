/**
 * 画布编辑器引擎选择（纯函数：不引 React、不碰 DOM、不读 store）。
 *
 * `drawing_engine` 策略经公开读轴解析后注入画布会话；本模块只做引擎值 →
 * 编辑器实现的映射与 fail-closed 归一化，不在此处发起请求或改动画布文档数据。
 */

import type { CanvasDrawingEngine } from './ports'

/** 本仓当前实际打包的编辑器实现分支。 */
export type CanvasDrawingEditorKind =
  /** 自研 SVG 折线编辑器（与历史笔画数据兼容，默认分支）。 */
  | 'built-in-strokes'
  /** tldraw 编辑器：本轮尚未打包依赖，占位回退，不改变已有笔画。 */
  | 'tldraw-pending'

/**
 * 把策略引擎值映射到当前可渲染的编辑器分支。未知 / 缺省值在装配层已归一为
 * `excalidraw`；这里再兜底一次，保证坏值不会落到未打包的编辑器上。
 */
export function resolveDrawingEditor(engine: CanvasDrawingEngine): CanvasDrawingEditorKind {
  return engine === 'tldraw' ? 'tldraw-pending' : 'built-in-strokes'
}

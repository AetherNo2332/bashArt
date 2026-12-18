import type { PointerEvent as ReactPointerEvent, ReactElement } from 'react'
import { useT } from '@/i18n/react'
import { useElementSize } from '../hooks/use-element-size'
import { panelHasDomain } from '../model/panel-fields'
import {
  PANEL_MAX_BLOCK_INSET,
  panelWidthFor,
  placePanel,
  type PanelAnchorRect,
} from '../model/panel-geometry'
import { panelFieldsForSection } from '../model/panel-sections'
import { useCanvasStore } from '../model/store'
import type { FieldValue } from '../model/types'
import { NodePanelFooter } from './node-panel-footer'
import { NodePanelHeader } from './node-panel-header'
import { NodePromptPanel } from './node-prompt-panel'

/**
 * 浮动节点面板（老 composer 的新落点；本面板是唯一提示词 / 设置输入面，不建第二个 composer）。
 *
 * **宽度只有一个来源**：`model/panel-geometry.ts` 的 `panelWidthFor`
 * （= `clamp(节点屏宽 × 1.5, 680, 920)`，窄视口退化为 `视口宽 − 2×GAP`）；
 * 同一个返回值同时喂 `style.width` 与落位夹取，CSS 里不再写第二份 `clamp()`。
 *
 * **落位照老 composer**：节点下方居中，下方放不下且上方放得下时翻到上方（`placePanel`）。
 * 锚点由页面按"渲染几何 + 拖拽偏移 + 缩放预览"算好传入，所以拖动 / 缩放期间面板贴着节点走。
 *
 * **材质照老 `.canvas-node-composer`**：与节点同底（`bg-node`）、只靠 `--canvas-node-shadow`
 * 分层（无描边、无 backdrop 模糊）、圆角 `--r-lg`、内边距 `--space-3`、无入场动画——
 * 老面板是"立刻出现在节点旁边的一张卡片"，不是带位移缩放的浮层。
 *
 * **几何不进面板**：`x` / `y` / `width` / `height` / `locked` 在画布上拖、在 toolbar 上锁；
 * 面板正文只有 editor（正文），setting 参数字段移到 footer 的「生成设置」浮层
 * （老 composer 的 `canvas-settings-popover` 形态），字段全部来自声明派生。
 * 头部是拖动句柄（老 `.canvas-node-composer-header` 的 `cursor-grab`）：按住标题拖节点。
 */
export function NodePanelOverlay(props: {
  nodeId: string
  /** 绑定节点的屏幕矩形（容器内坐标，已含拖拽偏移 / 缩放预览）。 */
  anchor: PanelAnchorRect
  /** 面板所在容器的尺寸（= 面板绝对定位的包含块）。 */
  viewportSize: { width: number; height: number }
  onClose(): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  onClearField(nodeId: string, path: string): void
  /** 头部按下：老 composer 的头部就是节点拖动句柄；未下传时头部不可拖。 */
  onHeaderPointerDown?(event: ReactPointerEvent<HTMLElement>): void
}): ReactElement | null {
  const t = useT()
  const node = useCanvasStore((state) => state.document.nodes[props.nodeId])
  const { ref: panelRef, size } = useElementSize<HTMLDivElement>()

  if (!node) return null

  const width = panelWidthFor({
    nodeScreenWidth: props.anchor.width,
    viewportWidth: props.viewportSize.width,
  })

  // 落位只看宽度（已知）与实测高度（布局后才知道），纯函数在 model/panel-geometry。
  const { left, top } = placePanel({
    anchor: props.anchor,
    size: { width, height: size.height },
    viewport: props.viewportSize,
  })

  // 生成区只从声明派生：该类型有设定域字段 = 它是可生成的媒体节点。
  const generatable = panelHasDomain(node.type, 'setting')
  const paramsFields = panelFieldsForSection(node.type, 'params')

  return (
    <div
      ref={panelRef}
      data-node-panel
      role="dialog"
      aria-label={t('canvas.a11y.nodePanel')}
      className="absolute z-panel-floating flex flex-col overflow-hidden rounded-[var(--r-lg)] bg-node p-3 shadow-[var(--canvas-node-shadow)]"
      style={{
        left,
        top,
        width,
        maxHeight: `calc(100% - ${PANEL_MAX_BLOCK_INSET}px)`,
      }}
    >
      <NodePanelHeader
        type={node.type}
        onClose={props.onClose}
        onPointerDown={props.onHeaderPointerDown}
      />
      {/* 中段只剩编辑区：setting 字段已移到 footer 的生成设置浮层（老 composer 形态），
          不再占面板正文；被 maxHeight 夹住后自己滚动，header / footer 常驻（shrink-0）。 */}
      <div className="min-h-0 flex-1 overflow-y-auto">
        <NodePromptPanel node={node} panelWidth={width} onCommitField={props.onCommitField} />
      </div>
      <NodePanelFooter
        nodeId={node.id}
        nodeType={node.type}
        fields={paramsFields}
        panelWidth={width}
        onCommitField={props.onCommitField}
        generatable={generatable}
      />
    </div>
  )
}
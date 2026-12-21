import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { LazyMotion, MotionConfig, domAnimation } from 'motion/react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { SlotBindingReason } from '../model/constraint-slots'
import { useCanvasClipboard } from '../hooks/use-canvas-clipboard'

/** reason 码 → 声明文案 key（键名由 reason 码机械派生，无第二套规则）。 */
const rejectMessageKeys: Record<SlotBindingReason, MessageKey> = {
  self_loop: 'canvas.connection.reject.self_loop',
  target_missing_or_deleted: 'canvas.connection.reject.target_missing_or_deleted',
  node_locked: 'canvas.connection.reject.node_locked',
  slot_kind_not_accepted: 'canvas.connection.reject.slot_kind_not_accepted',
  offered_kind_unknown: 'canvas.connection.reject.offered_kind_unknown',
  slot_limit_reached: 'canvas.connection.reject.slot_limit_reached',
  duplicate_source: 'canvas.connection.reject.duplicate_source',
  cycle: 'canvas.connection.reject.cycle',
  role_not_allowed: 'canvas.connection.reject.role_not_allowed',
  source_type_not_allowed: 'canvas.connection.reject.source_type_not_allowed',
}
import { useCanvasCommands } from '../hooks/use-canvas-commands'
import { useCanvasContextMenu } from '../hooks/use-canvas-context-menu'
import { useCanvasKeyboard } from '../hooks/use-canvas-keyboard'
import { useCanvasModelCatalog } from '../hooks/use-canvas-model-catalog'
import { useCanvasMarquee } from '../hooks/use-canvas-marquee'
import { useCanvasSelection } from '../hooks/use-canvas-selection'
import { useCanvasSession } from '../hooks/use-canvas-session'
import { useCanvasViewport } from '../hooks/use-canvas-viewport'
import { useConflictActions } from '../hooks/use-conflict-actions'
import { useConnectionDrag } from '../hooks/use-connection-drag'
import { useContainerSize } from '../hooks/use-container-size'
import { useCreatedNodeSelection } from '../hooks/use-created-node-selection'
import { useFrameScheduler } from '../hooks/use-frame-scheduler'
import { useAutoDowngrade } from '../hooks/use-auto-downgrade'
import { useNodeDrag } from '../hooks/use-node-drag'
import { useNodePanel } from '../hooks/use-node-panel'
import { useNodeResize } from '../hooks/use-node-resize'
import { usePerfProbe } from '../hooks/use-perf-probe'
import { useViewportCommitted } from '../hooks/use-viewport-committed'
import { useThemeSignature } from '../hooks/use-theme-signature'
import { useViewportPreference } from '../hooks/use-viewport-preference'
import { declarationsFor } from '../model/field-declarations'
import { boundsOfNodes, boundsOfNodesById, nodeRect, screenToWorld } from '../model/geometry'
import type { CanvasSessionPorts } from '../model/ports'
import { descriptorFor } from '../model/registry'
import { useCanvasStore } from '../model/store'
import type { FieldRecord, FieldValue, KnownNodeType } from '../model/types'
import { NODE_HEADER_MIN_SCALE, type GridMode } from '../model/viewport'
import { CanvasMiniMapConnected } from './canvas-mini-map'
import { CanvasScene } from './canvas-scene'
import { CanvasToolbar } from './canvas-toolbar'
import { CanvasTopBar } from './canvas-top-bar'
import { CanvasViewport } from './canvas-viewport'
import { CanvasWorkspacePanel } from './canvas-workspace-panel'
import { CanvasZoomControls } from './canvas-zoom-controls'
import { ConflictBar } from './conflict-bar'
import { SettingNoticeBar } from './setting-notice-bar'
import { CanvasContextMenu } from './context-menu'
import { FloatingNodePanel } from './floating-node-panel'
import { PerfHud } from './perf-hud'
import { TextNodeEditorModal } from './text-node-editor-modal'

/** 空画布提示：自己订阅节点数，页面不因文档变化重渲染。 */
function CanvasEmptyHint() {
  const t = useT()
  const empty = useCanvasStore((state) => Object.keys(state.document.nodes).length === 0)
  if (!empty) return null
  return (
    <div className="pointer-events-none absolute inset-0 grid place-items-center">
      <p className="text-ui text-muted">{t('canvas.empty.hint')}</p>
    </div>
  )
}

/**
 * 画布页面：只做编排。
 * - 真源在 store，写入只经 commands，冲突动作只经 useConflictActions；
 * - 视口状态、框选、拖拽、缩放手势都在 hooks（页面不装窗口监听、不做几何换算）；
 * - 布局 = 全幅视口 + 浮层（顶栏 / 左轨 / dock / 缩放条 / 小地图 / 浮动节点面板）。
 * - 粒度边界：页面本身不订阅 nodes / edges / selection / 视口 committed pose；
 *   文档订阅在 `CanvasScene`（节点/边再按各自 id / 几何细分），视口百分比由 surface 直写 DOM，
 *   面板在打开时由 `FloatingNodePanel` 自订阅，因此单节点编辑、后端事件、平移/缩放
 *   都只触达真正受影响的那一块 UI。
 */
export function CanvasPage(props: {
  canvasId: string
  ports: CanvasSessionPorts
  /** 产品级控件（主题 / 语言等），由 app 装配层注入顶栏右簇。 */
  headerActions?: ReactNode
}) {
  const { canvasId, ports, headerActions } = props
  const t = useT()
  const { retry } = useCanvasSession(canvasId, ports)
  useCanvasModelCatalog(ports)
  const commands = useCanvasCommands(canvasId, ports)
  const conflicts = useConflictActions(canvasId, ports)

  const containerRef = useRef<HTMLDivElement | null>(null)
  const containerSize = useContainerSize(containerRef)
  // 视口相机本机偏好（不落库）：挂载注入初始 pose，提交帧写回；数据/主题变化不重置视口。
  const viewportPreference = useViewportPreference(ports, canvasId)
  const viewport = useCanvasViewport(containerRef, viewportPreference)
  // 性能探针：仅 `?canvasPerf=1` 时开启帧耗时采集（B4 HUD 消费快照）。
  usePerfProbe()
  const selectionApi = useCanvasSelection()
  const contextMenu = useCanvasContextMenu()
  const clipboard = useCanvasClipboard()
  const themeSignature = useThemeSignature()
  const [gridMode, setGridMode] = useState<GridMode>('dots')
  // 默认 hand：空白左键平移、按住修饰键框选（用户选定口径，对齐老项目 hand 工具的
  // resolveCanvasPointerIntent 分流）；点工具栏 select 后恢复无修饰框选。
  const [panMode, setPanMode] = useState<'select' | 'hand'>('hand')
  const panel = useNodePanel()
  const panelNodeId = panel.panelNodeId
  // 文本节点居中编辑弹窗：独立于 data-node-panel，双击文本节点打开（本地投影，不入库）。
  const [textEditorNodeId, setTextEditorNodeId] = useState<string | null>(null)
  const openTextEditor = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node || descriptorFor(node.type)?.editableContent !== true) return
      panel.close()
      setTextEditorNodeId(nodeId)
    },
    [panel.close],
  )
  const closeTextEditor = useCallback(() => setTextEditorNodeId(null), [])

  // 节点标题栏阈值：只订阅布尔标量，缩放不跨阈值时页面零提交。
  const showHeaders = useViewportCommitted(
    viewport.controller,
    (pose) => pose.scale >= NODE_HEADER_MIN_SCALE,
  )

  // 全画布共享唯一调度器（与视口表面 / 手势 hook 同一实例，D2）。
  const scheduler = useFrameScheduler()
  // 自动降级：滑动窗口 P95 连续超阈 → 降一档；手动切换后由 store 锁定，本会话不再自动改回。
  useAutoDowngrade(scheduler)

  const created = useCreatedNodeSelection(
    useCallback(
      (nodeId: string) => {
        selectionApi.selectSingle(nodeId)
        // 新建 / 粘贴 / 复制出来的节点：选中 + 绑面板（老 createNode 同口径）。
        panel.open(nodeId)
      },
      [panel.open, selectionApi],
    ),
  )

  const handleMarqueeSelect = useCallback(
    (ids: string[]) => {
      // hook 已按老项目四策略一次算出**最终选区**（replace/add/subtract/toggle 含按下锁定的
      // 初始快照），这里只做落盘 + 视觉收尾，禁止再做增量 patch——否则 subtract 会被二次扣减。
      // 空白单击（未拉出框）仅 replace 传空集：取消选择 + 关面板（老 `handleCanvasDeselect`）；
      // 其余策略传回初始选区快照（非空），不关面板。
      if (ids.length === 0) panel.close()
      selectionApi.selectMany(ids)
    },
    [panel.close, selectionApi],
  )

  const marquee = useCanvasMarquee({
    containerRef,
    viewport,
    onSelect: handleMarqueeSelect,
  })

  const drag = useNodeDrag({
    controller: viewport.controller,
    onCommit: commands.moveNodes,
    onActivate: panel.activate,
  })

  const handleResizeCommit = useCallback(
    (nodeId: string, next: { x: number; y: number; width: number; height: number }) =>
      commands.commitFields(nodeId, {
        x: next.x,
        y: next.y,
        width: next.width,
        height: next.height,
      }),
    [commands.commitFields],
  )

  const resize = useNodeResize({
    controller: viewport.controller,
    onCommit: handleResizeCommit,
  })

  // 连线预检被拒绝的临时提示：文案在渲染期经 useT 取译文，超时自动收起。
  const [rejectReason, setRejectReason] = useState<SlotBindingReason | null>(null)
  useEffect(() => {
    if (rejectReason === null) return
    const timer = window.setTimeout(() => setRejectReason(null), 2600)
    return () => window.clearTimeout(timer)
  }, [rejectReason])

  const connection = useConnectionDrag({
    controller: viewport.controller,
    origin: viewport.origin,
    onCommit: commands.connectSlot,
    onReject: setRejectReason,
  })

  const deleteSelection = useCallback(() => {
    const state = useCanvasStore.getState()
    if (state.selection.length === 0) return
    commands.deleteNodes(state.selection)
    selectionApi.clear()
    panel.close()
    setTextEditorNodeId((current) => (current !== null && state.selection.includes(current) ? null : current))
  }, [commands.deleteNodes, panel.close, selectionApi])

  useCanvasKeyboard({
    viewport,
    onDelete: (ids) => {
      commands.deleteNodes(ids)
      selectionApi.clear()
    },
    // Escape：先关浮层（右键菜单 → 文本编辑弹窗 → 浮动节点面板），都没有才清空选中。
    onEscape: () => {
      if (contextMenu.target !== null) {
        contextMenu.close()
        return
      }
      if (textEditorNodeId !== null) {
        closeTextEditor()
        return
      }
      if (panelNodeId !== null) {
        panel.close()
        return
      }
      selectionApi.clear()
    },
    onSelectAll: () => selectionApi.selectAll(Object.keys(useCanvasStore.getState().document.nodes)),
  })

  const createAt = useCallback(
    (type: KnownNodeType, world: { x: number; y: number }) => {
      const descriptor = descriptorFor(type)
      const width = descriptor?.defaultWidth ?? 340
      const height = descriptor?.defaultHeight ?? 240
      commands.createNode(type, { x: world.x - width / 2, y: world.y - height / 2, width, height })
      created.markPending()
    },
    [commands.createNode, created],
  )

  const createAtViewportCenter = useCallback(
    (type: KnownNodeType) => {
      // 事件换算读 live 位姿（双通道：交互侧换算世界坐标，命令只拿纯值）。
      const center = screenToWorld(viewport.controller.getPose(), viewport.origin, {
        clientX: viewport.origin.left + containerSize.width / 2,
        clientY: viewport.origin.top + containerSize.height / 2,
      })
      createAt(type, center)
    },
    [containerSize.height, containerSize.width, createAt, viewport.controller, viewport.origin],
  )

  const duplicateNode = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node) return
      const rect = nodeRect(node)
      // 按声明复制：只带 content / setting 域且 `user` 可写的字段；结构域与运行域不复制，
      // 复制出来的节点不归属任何容器（不带 scopeId）。
      const fields: FieldRecord = {}
      for (const declaration of declarationsFor(node.type)) {
        if (declaration.domain !== 'content' && declaration.domain !== 'setting') continue
        if (!declaration.writers.includes('user')) continue
        const value = node.settings[declaration.key] ?? node.fields[declaration.key]
        if (value === undefined) continue
        fields[declaration.key] = value
      }
      commands.createNode(node.type === 'unknown' ? 'text' : node.type, {
        x: rect.x + 24,
        y: rect.y + 24,
        width: rect.width,
        height: rect.height,
        fields,
      })
      created.markPending()
    },
    [commands.createNode, created],
  )

  // 工具条"查看"：把视口中心对到节点中心（命令本体是 viewport.centerOn，不另造一套）。
  const viewNode = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node) return
      const rect = nodeRect(node)
      viewport.centerOn({ x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 })
    },
    [viewport.centerOn],
  )

  const fitAll = useCallback(() => {
    viewport.fit(boundsOfNodes(Object.values(useCanvasStore.getState().document.nodes)))
  }, [viewport.fit])

  const fitSelectionNow = useCallback(() => {
    const { document, selection } = useCanvasStore.getState()
    const bounds = selection.length > 0 ? boundsOfNodesById(Object.values(document.nodes), selection) : null
    viewport.fitSelection(bounds)
  }, [viewport.fitSelection])

  const handleSelectNode = useCallback(
    (nodeId: string, mode: 'single' | 'toggle' | 'subtract') => {
      if (mode === 'single') {
        // 老 project.tsx/controller :187-190：无修饰点击**已在选区**的节点时保留整组，
        // 不清空——否则「点已选节点拖整组」会被折叠成单选。仅点击未选节点才清为单选。
        if (!useCanvasStore.getState().selection.includes(nodeId)) selectionApi.selectSingle(nodeId)
        return
      }
      // 多选 / 减选手势不绑面板，并先关掉已打开的那个（老 `handleNodeInteractionStart`）。
      panel.close()
      if (mode === 'toggle') selectionApi.toggle(nodeId)
      else selectionApi.subtract(nodeId)
    },
    [panel.close, selectionApi],
  )

  const handleNodeContextMenu = useCallback(
    (nodeId: string, clientX: number, clientY: number) => {
      // 右键节点：关面板（老同路径 `setDialogNodeId(null)`），只留右键菜单。
      panel.close()
      contextMenu.openNode(
        nodeId,
        screenToWorld(viewport.controller.getPose(), viewport.origin, { clientX, clientY }),
        { x: clientX, y: clientY },
      )
    },
    [contextMenu.openNode, panel.close, viewport.controller, viewport.origin],
  )

  const handleCommitField = useCallback(
    (nodeId: string, path: string, value: FieldValue) => commands.commitField(nodeId, path, value),
    [commands.commitField],
  )

  const handleClearField = useCallback(
    (nodeId: string, path: string) => commands.clearField(nodeId, path),
    [commands.clearField],
  )

  const handleDeleteNode = useCallback(
    (nodeId: string) => {
      commands.deleteNodes([nodeId])
      panel.closeIfNode(nodeId)
      setTextEditorNodeId((current) => (current === nodeId ? null : current))
    },
    [commands.deleteNodes, panel.closeIfNode],
  )

  const handleBackgroundContextMenu = useCallback(
    (world: { x: number; y: number }, client: { x: number; y: number }) => {
      contextMenu.openCanvas(world, client)
    },
    [contextMenu.openCanvas],
  )

  const handleCopyText = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      const content = node?.fields['content']
      if (typeof content === 'string') void clipboard.copyText(content)
    },
    [clipboard],
  )

  const handleMiniMapDrag = useCallback(
    (dxWorld: number, dyWorld: number) => {
      const liveScale = viewport.controller.getPose().scale
      viewport.panBy(-dxWorld * liveScale, -dyWorld * liveScale)
    },
    [viewport.controller, viewport.panBy],
  )

  return (
    <LazyMotion features={domAnimation} strict>
      <MotionConfig reducedMotion="user">
        <div data-canvas-root className="relative h-full min-h-0 overflow-hidden bg-canvas">
          <CanvasViewport
            viewport={viewport}
            gridMode={gridMode}
            panMode={panMode}
            marquee={marquee}
            onBackgroundContextMenu={handleBackgroundContextMenu}
          >
            <CanvasScene
              controller={viewport.controller}
              containerSize={containerSize}
              showHeaders={showHeaders}
              panelNodeId={panelNodeId}
              drag={drag}
              resize={resize}
              connection={connection}
              marqueeSurfaceRef={marquee.surfaceRef}
              guideXRef={drag.guideXRef}
              guideYRef={drag.guideYRef}
              onSelect={handleSelectNode}
              onOpenPanel={panel.open}
              onOpenTextEditor={openTextEditor}
              onContextMenu={handleNodeContextMenu}
              onCommitField={handleCommitField}
              onDeleteNode={handleDeleteNode}
              onDuplicateNode={duplicateNode}
              onViewNode={viewNode}
            />
          </CanvasViewport>

          <CanvasEmptyHint />

          <CanvasTopBar
            canvasId={canvasId}
            headerActions={headerActions}
            onCreateText={() => createAtViewportCenter('text')}
            onDeleteSelected={deleteSelection}
            onFitView={fitAll}
            onRetryConnection={retry}
          />

          <CanvasWorkspacePanel onCreate={createAtViewportCenter} />

          <CanvasToolbar
            controller={viewport.controller}
            panMode={panMode}
            onPanModeChange={setPanMode}
            onCreate={createAtViewportCenter}
            onDeleteSelected={deleteSelection}
            onZoomIn={viewport.zoomIn}
            onZoomOut={viewport.zoomOut}
            onReset={viewport.reset}
            onFit={fitAll}
            gridMode={gridMode}
            onGridModeChange={setGridMode}
          />

          <CanvasZoomControls
            controller={viewport.controller}
            gridMode={gridMode}
            onZoomIn={viewport.zoomIn}
            onZoomOut={viewport.zoomOut}
            onReset={viewport.reset}
            onFit={fitAll}
            onFitSelection={fitSelectionNow}
            onGridModeChange={setGridMode}
          />

          <CanvasMiniMapConnected
            controller={viewport.controller}
            containerSize={containerSize}
            themeSignature={themeSignature}
            onDragViewport={handleMiniMapDrag}
            onCenterAt={viewport.centerOn}
          />

          {panelNodeId === null ? null : (
            <FloatingNodePanel
              nodeId={panelNodeId}
              controller={viewport.controller}
              origin={viewport.origin}
              viewportSize={containerSize}
              drag={drag}
              resize={resize}
              onClose={panel.close}
              onCommitField={handleCommitField}
              onClearField={handleClearField}
            />
          )}

          {textEditorNodeId === null ? null : (
            <TextNodeEditorModal
              nodeId={textEditorNodeId}
              onClose={closeTextEditor}
              onCommitField={handleCommitField}
            />
          )}

          <CanvasContextMenu
            target={contextMenu.target}
            onClose={contextMenu.close}
            onDuplicate={duplicateNode}
            onDelete={deleteSelection}
            onCopyText={handleCopyText}
            onCreateAt={createAt}
          />

          {rejectReason !== null ? (
            <div
              role="status"
              className="pointer-events-none absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16))] left-1/2 z-panel -translate-x-1/2 rounded-lg border border-line bg-canvas-panel px-3 py-1.5 text-caption text-fg shadow-[var(--canvas-panel-shadow)]"
            >
              {t(rejectMessageKeys[rejectReason])}
            </div>
          ) : null}

          <ConflictBar conflicts={conflicts} />
          <SettingNoticeBar />

          <PerfHud />
        </div>
      </MotionConfig>
    </LazyMotion>
  )
}
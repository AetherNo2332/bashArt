import type {
  CanvasCreateResult,
  CanvasSummary,
  CanvasWriteResult,
} from './library'
import type {
  CanvasModelCapability,
  CanvasModelChoice,
} from './model-capability'
import type {
  CanvasView,
  ChangeBatch,
  Command,
  Cursor,
  FieldValue,
  HeadInfo,
  Receipt,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/providers/canvas-session.tsx` 注入。
 *
 * IO 名册：`fetch` / SSE / localforage / 文件下载 / `crypto.randomUUID` 一律不出现在
 * `features/**`，只能经这些端口注入（守卫 checks/io-roster）。
 */
export interface CanvasTransport {
  /** 读：字段装配出来的节点视图。 */
  read(canvasId: string, signal?: AbortSignal): Promise<CanvasView>
  /** 写：唯一写形状 Command。 */
  apply(canvasId: string, command: Command, signal?: AbortSignal): Promise<Receipt>
  /** 订阅：按不透明游标续读，断线重连带同一个游标，不从头重放。 */
  changes(canvasId: string, cursor: Cursor | null, signal: AbortSignal): AsyncIterable<ChangeBatch>
  /** 权威 head：零事件 ≠ 已追平，必须核对。 */
  head(canvasId: string, signal?: AbortSignal): Promise<HeadInfo>
}

/** 时钟与 OpID 生成器：让命令构造可单测（不直接摸 `crypto.randomUUID`）。 */
export interface CanvasClock {
  now(): number
  newOpId(): string
}

/** 导出未保存草稿的执行端口（下载属于 IO，不在业务组件里做）。 */
export interface CanvasFileSink {
  save(filename: string, content: string, mime: string): void
}

/**
 * 视口相机本机偏好（按账号 scope + canvasId 隔离，本机存储适配）。
 * 只存 raw 字符串；校验/序列化归 `model/viewport-preference.ts`。
 * 不是画布文档数据：不落库、不进历史/导出、不跨设备同步（设计 §3.1 澄清②）。
 */
export interface CanvasViewportPreferenceStore {
  load(scope: string, canvasId: string): string | null
  save(scope: string, canvasId: string, raw: string): void
}

/** 画布目录读轴：列出当前账号可见的画布摘要。 */
export interface CanvasLibraryReadPort {
  list(signal?: AbortSignal): Promise<CanvasSummary[]>
}

/** 画布目录命令轴：建档 / 重命名 / 删除；写操作返回可分类结果。 */
export interface CanvasLibraryCommandPort {
  create(title: string, signal?: AbortSignal): Promise<CanvasCreateResult>
  rename(canvasId: string, title: string, signal?: AbortSignal): Promise<CanvasWriteResult>
  remove(canvasId: string, signal?: AbortSignal): Promise<CanvasWriteResult>
}

export type CanvasLibraryStatus = 'ready' | 'unavailable'

/** 画布目录完整端口集；`status='unavailable'` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface CanvasLibraryPorts {
  status: CanvasLibraryStatus
  accountScope: string
  read: CanvasLibraryReadPort
  command: CanvasLibraryCommandPort
}

/**
 * 模型目录 / 模型能力读轴：数据归 logicalmodel 能力包所有，canvas 只消费。
 * - `listModels`：公共模型目录候选（节点 `model` 选择控件）；
 * - `capability`：某一模型当前发布修订的能力候选（ratio / resolution / quality …）。
 * 失败按 `Promise` reject 传播（调用方转 unavailable 态，不伪造候选）。
 */
export interface CanvasModelCatalogPort {
  listModels(signal?: AbortSignal): Promise<CanvasModelChoice[]>
  capability(modelRef: string, signal?: AbortSignal): Promise<CanvasModelCapability>
}

/**
 * 画布编辑器引擎选择。与 policysettings 公开读轴返回的 `DrawingEngine` 对齐；
 * 本域只持有窄字面量，归一化 / fail-closed 回退在装配层完成。
 */
export type CanvasDrawingEngine = 'excalidraw' | 'tldraw'

export interface CanvasSessionPorts {
  transport: CanvasTransport
  clock: CanvasClock
  files: CanvasFileSink
  viewportPreference: CanvasViewportPreferenceStore
  /** 账号 scope：本机偏好按账号隔离。 */
  accountScope: string
  /**
   * 默认画布编辑器引擎，由公开策略读轴解析；fail-closed 为 `excalidraw`。
   * 编辑器实现按此分支选择；未打包的引擎以占位回退呈现，不改变已有笔画数据。
   */
  drawingEngine: CanvasDrawingEngine
  /** 画布目录（列表页）端口；未接入时由页面缺省回退未接入占位。 */
  library?: CanvasLibraryPorts
  /** 模型目录与模型能力读轴（外部 logicalmodel 数据）；未接时面板不伪造候选。 */
  modelCatalog?: CanvasModelCatalogPort
}

export type FieldDraft = {
  nodeId: string
  path: string
  value: FieldValue
  /** 本地草稿所在 revision，用于"服务端已变"提示。 */
  baseRevision: number
  /** 已提交但尚未被权威事件安装的草稿（同 OpID 重试期间保持）。 */
  committedOpId?: string
}
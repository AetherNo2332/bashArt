import type {
  Settings,
  Context,
  Selection,
  Scope,
  Summary,
  StageKey,
  CastItem,
  DramaCanvasFocus,
  DramaDraft,
  DramaEpisode,
  DramaProject,
  DramaQuote,
  InboxItem,
  ModelOption,
  QueueItem,
} from './types'

/**
 * drama 域端口（纯类型声明）。IO（fetch / localStorage / localforage / EventSource）
 * 一律经此注入，业务组件不直接访问 services / 存储（守卫 G4）。
 *
 * 端口按能力轴拆分：一条轴一个可选接口，页面 props 按轴接收；缺省某轴即不可用，
 * 仍渲染完整外壳 / 空态 / disabled 占位，不造本地假成功链路（§7.12）。
 */

/** 写操作失败分类。`unavailable` = 该端口轴未接入；其余为业务失败。 */
export type DramaFailureReason =
  | 'unavailable'
  | 'unauthenticated'
  | 'denied'
  | 'featureDisabled'
  | 'validation'
  | 'conflict'
  | 'notFound'
  | 'insufficientBalance'
  | 'deferred'
  | 'tooLarge'
  | 'unknown'

/** 写操作失败结果（判别联合的失败分支）。 */
export interface DramaWriteFailure {
  ok: false
  reason: DramaFailureReason
  /** 调试用补充信息；不直接面向用户，用户文案归 messages。 */
  detail?: string
  projectId?: string
}

/** 项目命令写结果：成功带新项目 ID；失败按 reason 分类。 */
export type CreateProjectResult = { ok: true; projectId: string } | DramaWriteFailure

/** 项目读模型轴：列表 / 详情。 */
export interface DramaProjectReadPort {
  listProjects(signal?: AbortSignal): Promise<DramaProject[]>
  getProject(projectId: string, signal?: AbortSignal): Promise<DramaProject | null>
}

/** 剧集读模型轴。 */
export interface DramaEpisodeReadPort {
  listEpisodes(projectId: string, signal?: AbortSignal): Promise<DramaEpisode[]>
}

/** 设定读模型轴（角色 / 道具 / 场景 / 造型 / 音色）。 */
export interface DramaCastReadPort {
  listCast(projectId: string, kind: CastItem['kind']): Promise<CastItem[]>
}

/** 待处理收件箱读模型轴（eventbus 唤醒未接前为静态读模型占位）。 */
export interface DramaInboxReadPort {
  listInbox(projectId: string): Promise<InboxItem[]>
}

/** 任务队列读模型轴。 */
export interface DramaQueueReadPort {
  listQueue(projectId: string): Promise<QueueItem[]>
}

/** 模型目录轴（logicalmodel/provider 能力探测）。 */
export interface DramaModelCatalogPort {
  listModels(): Promise<ModelOption[]>
}

/** 积分报价轴。 */
export interface DramaQuotePort {
  estimateQuote(draft: DramaDraft): Promise<DramaQuote>
}

/** 项目命令写轴：创建工作。 */
export interface DramaProjectCommandPort {
  createProject(draft: DramaDraft, signal?: AbortSignal): Promise<CreateProjectResult>
}

/**
 * 制作台页面装配端口集：各读轴 / 命令轴按可选注入，缺省某轴即不可用。
 * 这是页面 DI 形状，不是新的能力轴；单轴接口仍归上面各自声明。
 */
export interface WorkCommand {
  start(id: string, signal?: AbortSignal): Promise<void>
  pause(id: string, signal?: AbortSignal): Promise<void>
  resume(id: string, signal?: AbortSignal): Promise<void>
  update(id: string, revision: number, settings: Settings, signal?: AbortSignal): Promise<void>
}
export interface EpisodeFlow {
  context(id: string, e: string, s: AbortSignal): Promise<Context>
  advance(id: string, e: string, stage: StageKey, s?: AbortSignal): Promise<void>
  confirm(id: string, e: string, scope: Scope, s?: AbortSignal): Promise<void>
  split(id: string, per: number, s?: AbortSignal): Promise<void>
  create(id: string, rows: Selection[], s?: AbortSignal): Promise<void>
  import(
    id: string,
    revision: number,
    content: string,
    title: string,
    s?: AbortSignal,
  ): Promise<void>
}
export type Dispatch = Record<
  'dispatch' | 'reconcile' | 'advance',
  (id: string, s?: AbortSignal) => Promise<Summary>
>
export interface DramaWorkspacePorts {
  userScope?: string
  workCommand?: WorkCommand
  episodeFlow?: EpisodeFlow
  dispatch?: Dispatch
  projectRead?: DramaProjectReadPort
  episodeRead?: DramaEpisodeReadPort
  castRead?: DramaCastReadPort
  inboxRead?: DramaInboxReadPort
  queueRead?: DramaQueueReadPort
  modelCatalog?: DramaModelCatalogPort
}

/**
 * 转画布交接动作回调（装配层注入，与 `onNavigate` 同口径）。
 * 交接是跨域动作，不属于数据读 / 生成写端口；回调缺失即该轴不可用。
 */
export type DramaCanvasHandoff = (focus: DramaCanvasFocus) => void

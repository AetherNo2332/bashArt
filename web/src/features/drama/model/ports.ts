import type {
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
 * 后端合同未对齐的能力，端口返回 null / 空数组 / 不可用结果，页面据此渲染外壳与空态；
 * 不造本地假成功提交链路（recon 02 §6：B-03 / B-04 / B-05 / B-06 / B-01·B-07·B-08）。
 */
export interface DramaPorts {
  /** 域整体是否接入；false 时所有写链路与候选列表按不可用处理。 */
  available: boolean

  /** 项目列表（B-06：drama module 读模型合同未定义；未接入返回空数组）。 */
  listProjects(): Promise<DramaProject[]>

  /** 项目详情；未接入返回 null。 */
  getProject(projectId: string): Promise<DramaProject | null>

  /** 剧集列表（B-06）；未接入返回空数组。 */
  listEpisodes(projectId: string): Promise<DramaEpisode[]>

  /** 设定条目（角色 / 道具 / 场景 / 造型 / 音色）；未接入返回空数组。 */
  listCast(projectId: string, kind: CastItem['kind']): Promise<CastItem[]>

  /** 待处理收件箱（B-02 eventbus 唤醒未接；静态读模型占位）。 */
  listInbox(projectId: string): Promise<InboxItem[]>

  /** 底部任务队列条；未接入返回空数组。 */
  listQueue(projectId: string): Promise<QueueItem[]>

  /** 模型目录候选（B-03：logicalmodel/provider 能力探测；未接入返回空数组）。 */
  listModels(): Promise<ModelOption[]>

  /** 积分报价预估（B-03：模型单价 / 能力矩阵；未接入返回不可用估算）。 */
  estimateQuote(draft: DramaDraft): Promise<DramaQuote>

  /** 创建项目（B-04 task 提交链路未接；未接入返回 null）。 */
  createProject(draft: DramaDraft): Promise<{ projectId: string } | null>

  /** 保存草稿；未接入返回 false。 */
  saveDraft(draft: DramaDraft): Promise<boolean>

  /** 删除项目（级联删除原文 / 剧本 / 分镜 / 成片记录）；未接入返回 false。 */
  deleteProject(projectId: string): Promise<boolean>

  /** 重命名剧集；未接入返回 false。 */
  renameEpisode(projectId: string, episodeId: string, title: string): Promise<boolean>

  /** 在指定剧集后插入一集（afterEpisodeId=null 表示追加到末尾）；未接入返回 false。 */
  addEpisode(projectId: string, afterEpisodeId: string | null): Promise<boolean>

  /** 删除剧集；未接入返回 false。 */
  deleteEpisode(projectId: string, episodeId: string): Promise<boolean>

  /** 转画布交接（B-01/B-07/B-08：canvas 三端口 + Surface=program 回写；未接入返回 null）。 */
  handoffToCanvas(focus: DramaCanvasFocus): Promise<{ canvasId: string } | null>
}

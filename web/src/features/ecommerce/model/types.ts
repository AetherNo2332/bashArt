/**
 * ecommerce 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 域不变量：一个商品 / 营销活动的资产流（场景 → 参考素材 → 需求 → 投放市场 →
 * 模型规格 → 文案视觉 → 确认 → 方向推荐 → 方案审阅 → 生成 → 交付）。
 * 跨域引用只经本域自持的窄 DTO，不深层 import assets 等其它域；
 * 真实目录 / 素材选择 / 提交生成由 `app/` 经端口注入（见 model/ports.ts）。
 */

/** 六档创作场景（结构枚举；标签与素材要求文案经目录端口 + i18n 派生）。 */
export type EcommerceSceneKind =
  | 'whiteBg'
  | 'single'
  | 'mainSub'
  | 'set'
  | 'detail'
  | 'marketing'

/** 六档场景结构清单（目录端口缺失时的外壳回退，不含业务文案真值）。 */
export const SCENE_KINDS: readonly EcommerceSceneKind[] = [
  'whiteBg',
  'single',
  'mainSub',
  'set',
  'detail',
  'marketing',
]

/** 八类参考素材角色。 */
export type EcommerceReferenceRole =
  | 'mainImage'
  | 'detail'
  | 'sku'
  | 'style'
  | 'logo'
  | 'packaging'
  | 'competitor'
  | 'model'

/** 参考方式三选：商品 / 风格 / 细节。 */
export type EcommerceReferenceMethod = 'product' | 'style' | 'detail'

/** 归一引用：resourceId 为唯一标识，version 为钉住版本（null = 未钉版本）。 */
export interface EcommerceReferenceRef {
  resourceId: string
  version: number | null
  label: string
}

export interface EcommerceReferenceItem {
  role: EcommerceReferenceRole
  refs: EcommerceReferenceRef[]
}

export interface EcommerceSceneOption {
  id: string
  kind: EcommerceSceneKind
  label: string
  note: string
}

export interface EcommercePlatformOption {
  id: string
  label: string
  regionIds: string[]
}

export interface EcommerceLanguageOption {
  id: string
  label: string
}

export interface EcommerceRegionOption {
  id: string
  label: string
}

export interface EcommerceModelOption {
  id: string
  label: string
}

export interface EcommerceRatioOption {
  id: string
  label: string
}

export interface EcommerceClarityOption {
  id: string
  label: string
}

export type EcommerceCreativeGroup =
  | 'tone'
  | 'fontStyle'
  | 'colorRhythm'
  | 'infoDensity'
  | 'layout'

export interface EcommerceCreativeOption {
  id: string
  label: string
  group: EcommerceCreativeGroup
}

/** 快捷短语候选：分组归 `group`，文案真值由目录端口注入。 */
export interface EcommercePhraseOption {
  id: string
  label: string
  group: string
}

export interface EcommerceCreativeOptions {
  tone: string | null
  fontStyle: string | null
  colorRhythm: string | null
  infoDensity: string | null
  layout: string | null
}

/** 提交前的表单草稿（本地形状，不直接落库）。 */
export interface EcommerceDraft {
  sceneId: string | null
  references: EcommerceReferenceItem[]
  referenceMethod: EcommerceReferenceMethod
  productName: string
  phrases: string[]
  prompt: string
  platformIds: string[]
  languageId: string | null
  regionIds: string[]
  modelId: string | null
  ratioId: string | null
  clarityId: string | null
  count: number
  modelPhotos: boolean
  creative: EcommerceCreativeOptions
}

/** 流程步骤：AI 策划流五步；直出模式三步。 */
export type EcommerceFlowStepId = 'material' | 'direction' | 'plan' | 'generate' | 'deliver'
export type EcommerceFlowMode = 'ai' | 'direct'

export type EcommerceOutputStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'

export interface EcommerceOutput {
  id: string
  thumbnailUrl: string | null
  status: EcommerceOutputStatus
}

export interface EcommerceRound {
  id: string
  createdAt: number
  outputs: EcommerceOutput[]
}

export interface EcommerceDirection {
  id: string
  title: string
  summary: string
}

export type EcommerceReviewStatus = 'pending' | 'revised' | 'excluded'

export interface EcommerceReviewItem {
  id: string
  prompt: string
  copy: string
  kind: string
  modelId: string
  status: EcommerceReviewStatus
}

export interface EcommerceProjectSummary {
  id: string
  title: string
  updatedAt: number
}

/** 报价读模型：known=false 表示报价暂不可用（B-03：模型能力目录未接）。 */
export interface EcommerceQuote {
  known: boolean
  credits: number | null
}

/** 从 URL 搜索串解析的外部入参（画布 Agent 节点跳入等；纯解析，路由读取在 app 层）。 */
export interface EcommerceUrlParams {
  projectId: string | null
  focus: string | null
  canvasId: string | null
  agentNodeId: string | null
  referenceIds: string[]
  imageModel: string | null
  newProject: boolean
}

/** 参考素材总量上限：可用槽位 = 24 减去已添加素材总数（模特图单独计数展示）。 */
export const MAX_TOTAL_REFERENCES = 24

/** 单次生成张数边界（观测口径：1–30）。 */
export const MIN_COUNT = 1
export const MAX_COUNT = 30

/** 商品名长度上限。 */
export const PRODUCT_NAME_MAX_LENGTH = 40

/** 八类参考角色（顺序即表单口径）。 */
export const REFERENCE_ROLES: readonly EcommerceReferenceRole[] = [
  'mainImage',
  'detail',
  'sku',
  'style',
  'logo',
  'packaging',
  'competitor',
  'model',
]

/** 参考方式三选。 */
export const REFERENCE_METHODS: readonly EcommerceReferenceMethod[] = ['product', 'style', 'detail']

/** AI 策划流五步。 */
export const FLOW_STEPS: readonly EcommerceFlowStepId[] = [
  'material',
  'direction',
  'plan',
  'generate',
  'deliver',
]

/** 直出模式三步。 */
export const DIRECT_FLOW_STEPS: readonly EcommerceFlowStepId[] = ['material', 'generate', 'deliver']

/** 文案与视觉创意分组（顺序即表单口径）。 */
export const CREATIVE_GROUPS: readonly EcommerceCreativeGroup[] = [
  'tone',
  'fontStyle',
  'colorRhythm',
  'infoDensity',
  'layout',
]

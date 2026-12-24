/**
 * skills 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 技能库 / 工作台 IDE / 插件中心共用一份目录投影；后端合同未对齐前，
 * 端口回退实现只返回空 / 不可用结果，页面据此渲染外壳与 disabled 占位。
 */

/** 技能库四范围（侦察 §2.A：public 广场 / mine 我的 / created 我创建的 / favorites 收藏）。 */
export type SkillScope = 'public' | 'mine' | 'created' | 'favorites'

/** 技能列表排序口径（mostAdded 最多加入 / latest 最新 / updated 更新）。 */
export type SkillSort = 'mostAdded' | 'latest' | 'updated'

/** 安装弹窗三来源：Markdown 文本 / ZIP 包 / GitHub 仓库。 */
export type SkillInstallMode = 'markdown' | 'zip' | 'github'

/** 工作台 IDE 视图：纯编辑 / 分栏 / 预览。 */
export type IdeViewMode = 'edit' | 'split' | 'preview'

/** 详情弹窗内文件视图：Markdown 预览 / 源码。 */
export type DetailFileView = 'markdown' | 'source'

/** 技能包内一个文件。 */
export interface SkillPackageFile {
  path: string
  content: string
  language: string
  sizeBytes: number
  modifiedAt: number
}

/** 一条技能目录条目。字段语义以 capability/skills 合同为准，wire 适配在 api/。 */
export interface SkillItem {
  id: string
  name: string
  author: string
  category: string
  /** 当前账号的个人库分类归属（user_skill_states.library_category_id）；空串=未分类。 */
  libraryCategoryId: string
  summary: string
  description: string
  kind: string
  isPrivate: boolean
  isAdded: boolean
  isFavorite: boolean
  likeCount: number
  addedCount: number
  isOwner: boolean
  createdAt: number
  updatedAt: number
  files: SkillPackageFile[]
}

/** 个人 / 平台分类（侦察 §2.A：新建时选个人或平台范围，admin 才可选平台）。 */
export interface SkillLibraryCategory {
  id: string
  name: string
  scope: 'personal' | 'platform'
  count: number
}

/** 个人库分类归属写入回执（服务端返回的有效 category id；空串表示清除）。 */
export interface SkillLibraryAssignment {
  libraryCategoryId: string
}

export type PluginStatus = 'enabled' | 'disabled'
export type PluginTrustLevel = 'trusted' | 'untrusted'
export type PluginSource = 'system' | 'official' | 'custom'

/** Manifest 声明的设置字段（纯声明；控件由前端按 kind 派生，不手写第二份清单）。 */
export interface PluginManifestField {
  key: string
  label: string
  kind: 'text' | 'textarea' | 'switch' | 'select' | 'number' | 'url'
  options: { value: string; label: string }[]
  required: boolean
  defaultValue: string | boolean | number | null
  placeholder: string
  help: string
}

/** 一条插件目录条目。 */
export interface PluginItem {
  id: string
  name: string
  version: string
  description: string
  source: PluginSource
  trusted: boolean
  status: PluginStatus
  categories: string[]
  contributionType: string
  entryPosition: string
  capabilityTags: string[]
  publishedAt: number | null
  updatedAt: number | null
  blockedReason: string | null
  manifestFields: PluginManifestField[]
}

/** 插件设置投影（只持有声明字段的值，不持有 File / blob）。 */
export interface PluginSettings {
  pluginId: string
  values: Record<string, string | boolean | number>
}

/** 安装请求草稿（提交前的本地形状；mode 决定哪一组字段生效）。 */
export interface SkillInstallDraft {
  mode: SkillInstallMode
  categoryId: string | null
  visibility: 'public' | 'private'
  markdown: string
  githubUrl: string
  githubRef: string
  githubSubdir: string
  autoSync: boolean
}

/** 技能编辑抽屉草稿。 */
export interface SkillEditorDraft {
  name: string
  categoryId: string | null
  summary: string
  instructions: string
}

/** 技能库筛选条件。 */
export interface SkillFilter {
  categoryId: string | null
  keyword: string
}

/** 插件中心筛选条件。 */
export interface PluginFilter {
  category: string | null
  status: PluginStatus | 'all'
  source: PluginSource | 'all'
  keyword: string
}

/** 全部技能范围（顺序即 rail 口径）。 */
export const SKILL_SCOPES: readonly SkillScope[] = ['public', 'mine', 'created', 'favorites']

/** 全部排序口径（顺序即下拉口径）。 */
export const SKILL_SORTS: readonly SkillSort[] = ['mostAdded', 'latest', 'updated']

/** 分页候选条数（侦察 §2.A：20 / 40 / 80）。 */
export const SKILL_PAGE_SIZES: readonly number[] = [20, 40, 80]

/** 插件中心分类标识（全部 / 文本 / 图片 / 视频 / 音频 / 支付 / 应用插件）。 */
export const PLUGIN_CATEGORIES: readonly string[] = [
  'all',
  'text',
  'image',
  'video',
  'audio',
  'payment',
  'app',
]

export function emptySkillFilter(): SkillFilter {
  return { categoryId: null, keyword: '' }
}

export function emptyPluginFilter(): PluginFilter {
  return { category: null, status: 'all', source: 'all', keyword: '' }
}

export function emptyInstallDraft(): SkillInstallDraft {
  return {
    mode: 'markdown',
    categoryId: null,
    visibility: 'private',
    markdown: '',
    githubUrl: '',
    githubRef: '',
    githubSubdir: '',
    autoSync: false,
  }
}

export function emptyEditorDraft(): SkillEditorDraft {
  return { name: '', categoryId: null, summary: '', instructions: '' }
}

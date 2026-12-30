/**
 * skills 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 技能库与工作台 IDE 共用一份目录投影；端口未接入时回退实现返回空 / 不可用结果。
 */

/** 技能库四范围（public 广场 / mine 我的 / created 我创建的 / favorites 收藏）。 */
export type SkillScope = 'public' | 'mine' | 'created' | 'favorites'

/** 技能生命周期状态（与后端 `capability/skills/api` 对齐）。 */
export type SkillStatus = 'draft' | 'published' | 'disabled'

/** 技能列表排序口径（updated 更新 / latest 最新）。 */
export type SkillSort = 'updated' | 'latest'

/** 安装弹窗四来源：Markdown 文本 / 从空白创建 / 本地 ZIP 包 / GitHub 仓库。 */
export type SkillInstallMode = 'markdown' | 'blank' | 'zip' | 'github'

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

/** 技能包的一条不可变历史版本摘要（最新在前）。 */
export interface SkillVersionSummary {
  id: string
  versionLabel: string
  summary: string
  createdAt: number
}

/** 一条技能目录条目。字段语义以 capability/skills 合同为准。 */
export interface SkillItem {
  id: string
  name: string
  /** 作者昵称投影（来自 identity）；缺失时为空串，由展示层回退，不暴露 owner UUID。 */
  author: string
  category: string
  /** 当前账号的个人库分类归属（user_skill_states.library_category_id）；空串=未分类。 */
  libraryCategoryId: string
  summary: string
  description: string
  kind: string
  status: SkillStatus
  isPrivate: boolean
  isAdded: boolean
  isFavorite: boolean
  likeCount: number
  addedCount: number
  isOwner: boolean
  /** 服务端乐观并发修订号；状态流转等 CAS 写操作的 expectedRevision 来源。 */
  revision: number
  /** 服务端不可变版本历史（最新在前）；目录列表项为空数组。 */
  versions: SkillVersionSummary[]
  createdAt: number
  updatedAt: number
  files: SkillPackageFile[]
}

/** 个人 / 平台分类。 */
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

/** 安装请求草稿（提交前的本地形状；mode 决定哪一组字段生效）。 */
export interface SkillInstallDraft {
  mode: SkillInstallMode
  categoryId: string | null
  name: string
  summary: string
  markdown: string
  zipFile: File | null
  zipSubdir: string
  splitZip?: boolean
  githubUrl: string
  githubRef: string
  githubSubdir: string
}

/** 本地 ZIP 归档内的一个候选技能根（多技能包检查清单行）。 */
export interface SkillZipBundleCandidate {
  path: string
  name: string
  slug: string
  summary: string
  fileCount: number
  totalBytes: number
  valid: boolean
  error: string
}

/** ZIP 归档检查预览：候选技能根清单。 */
export interface SkillZipBundlePreview {
  items: SkillZipBundleCandidate[]
}

/** 多技能包安装时单个候选技能的真实结果。 */
export interface SkillZipBundleInstallItem extends SkillZipBundleCandidate {
  skillId: string
  success: boolean
}

/** 多技能包安装逐项结果汇总（允许部分成功 / 部分失败）。 */
export interface SkillZipBundleInstallResult {
  items: SkillZipBundleInstallItem[]
  succeeded: number
  failed: number
}

/** 技能编辑抽屉草稿（仅元数据；指令正文归技能包文件，经工作台 IDE 保存）。 */
export interface SkillEditorDraft {
  name: string
  categoryId: string | null
  summary: string
}

/** 技能库筛选条件。 */
export interface SkillFilter {
  categoryId: string | null
  keyword: string
}

/** 全部技能范围（顺序即 rail 口径）。 */
export const SKILL_SCOPES: readonly SkillScope[] = ['public', 'mine', 'created', 'favorites']

/** 全部排序口径（顺序即下拉口径）。 */
export const SKILL_SORTS: readonly SkillSort[] = ['updated', 'latest']

/** 分页候选条数（20 / 40 / 80）。 */
export const SKILL_PAGE_SIZES: readonly number[] = [20, 40, 80]

export function emptySkillFilter(): SkillFilter {
  return { categoryId: null, keyword: '' }
}

export function emptyInstallDraft(): SkillInstallDraft {
  return {
    mode: 'markdown',
    categoryId: null,
    name: '',
    summary: '',
    markdown: '',
    zipFile: null,
    zipSubdir: '',
    githubUrl: '',
    githubRef: '',
    githubSubdir: '',
  }
}

export function emptyEditorDraft(): SkillEditorDraft {
  return { name: '', categoryId: null, summary: '' }
}

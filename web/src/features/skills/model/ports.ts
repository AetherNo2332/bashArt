import type {
  SkillEditorDraft,
  SkillItem,
  SkillInstallDraft,
  SkillLibraryAssignment,
  SkillLibraryCategory,
  SkillPackageFile,
  SkillScope,
  SkillStatus,
  SkillZipBundleInstallResult,
  SkillZipBundlePreview,
} from './types'

export interface SkillListQuery {
  scope: SkillScope
  keyword?: string
  categoryId?: string | null
  page?: number
  pageSize?: number
}

export interface SkillListResult {
  items: SkillItem[]
  total: number
  counts: Record<SkillScope, number>
}

export interface SkillFilesSnapshot {
  files: SkillPackageFile[]
  versionId: string
}

export interface SkillStatusUpdateResult {
  status: SkillStatus
  revision: number
}

/**
 * skills 域端口（纯类型声明）。IO 一律经此注入，
 * 业务组件不直接访问 services / localStorage / localforage（守卫 G4）。
 * 真实 wire 适配由 app 装配层注入。
 */
export interface SkillsPorts {
  /** 后端是否已接入；false 时页面渲染外壳 + disabled。 */
  available: boolean
  /** 账号语义 scope：账号切换后旧结果由消费方丢弃。 */
  accountScope: string

  /** 技能目录（按范围、关键词、分类、页码服务端查询；counts 独立于搜索 / 分类）。 */
  listSkills(query: SkillListQuery, signal?: AbortSignal): Promise<SkillListResult>
  /** 技能详情 + 文件清单；未接入或不存在返回 null。 */
  getSkillDetail(skillId: string, signal?: AbortSignal): Promise<SkillItem | null>
  /** 安装技能（Markdown / Blank / GitHub）；未接入返回 null。 */
  installSkill(
    draft: SkillInstallDraft,
    signal?: AbortSignal,
  ): Promise<{ skillId: string } | null>
  /** 上传本地 ZIP 压缩包安装技能；未接入返回 null。 */
  installSkillZip(
    file: File,
    options?: { categoryId?: string | null; path?: string; name?: string; summary?: string; collection?: boolean },
    signal?: AbortSignal,
  ): Promise<{ skillId: string } | null>
  /**
   * 检查本地 ZIP 归档内的候选技能根（先 inspect 再安装，不做盲目单次上传）。
   * 返回候选路径 / 名称 / 文件数 / 字节数 / 有效性 / 无效原因。
   */
  inspectSkillZipBundle(
    file: File,
    options?: { path?: string },
    signal?: AbortSignal,
  ): Promise<SkillZipBundlePreview>
  /**
   * 安装本地 ZIP 归档中选中的候选技能根（paths 取自 inspect 返回的候选 path）。
   * 每个候选独立成功 / 失败，结果逐项返回，不因单项失败回滚其他项。
   */
  installSkillZipBundle(
    file: File,
    options: {
      paths: readonly string[]
      path?: string
      categoryId?: string | null
      tags?: readonly string[]
    },
    signal?: AbortSignal,
  ): Promise<SkillZipBundleInstallResult>
  /** 编辑已有技能的元数据（名称 / 简介 / 分类）；未接入返回 false。 */
  updateSkill(
    skillId: string,
    draft: SkillEditorDraft,
    signal?: AbortSignal,
  ): Promise<boolean>
  /** 作者发布 / 撤回自己的 user scope 技能（expectedRevision CAS）；未接入拒绝。 */
  updateSkillStatus(
    skillId: string,
    status: SkillStatus,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<SkillStatusUpdateResult>
  /** 删除技能（仅 owner）；未接入抛出不可用错误。 */
  deleteSkill(skillId: string, signal?: AbortSignal): Promise<void>
  /** 收藏 / 取消收藏。 */
  toggleFavorite(skillId: string, favorite: boolean, signal?: AbortSignal): Promise<boolean>
  /** 加入 / 移除技能。 */
  toggleAdded(skillId: string, added: boolean, signal?: AbortSignal): Promise<boolean>
  /**
   * 设置 / 清除个人库分类归属（categoryId 为空串即清除）。
   * 成功后返回服务端回执；失败抛出分类化错误。
   */
  setLibraryCategory(
    skillId: string,
    categoryId: string,
    signal?: AbortSignal,
  ): Promise<SkillLibraryAssignment>
  /** 个人 / 平台分类清单。 */
  listCategories(scope: SkillScope, signal?: AbortSignal): Promise<SkillLibraryCategory[]>
  /** 新建个人库分类。 */
  createCategory(name: string, signal?: AbortSignal): Promise<SkillLibraryCategory>
  /** 删除个人库分类。 */
  deleteCategory(categoryId: string, signal?: AbortSignal): Promise<void>

  /** 工作台 IDE：读取技能包文件及对应基线版本（原子快照）。 */
  readSkillFiles(skillId: string, signal?: AbortSignal): Promise<SkillFilesSnapshot>
  /** 工作台 IDE：只读读取指定历史版本的文件快照（不改变当前版本）。 */
  readSkillVersionFiles(
    skillId: string,
    versionId: string,
    signal?: AbortSignal,
  ): Promise<SkillFilesSnapshot>
  /** 工作台 IDE：批量保存（带 baseVersionId 乐观并发）；冲突时 conflict=true。 */
  saveSkillFiles(
    skillId: string,
    files: SkillPackageFile[],
    baseVersionId: string,
    signal?: AbortSignal,
  ): Promise<{ revision: string; conflict: boolean } | null>
}

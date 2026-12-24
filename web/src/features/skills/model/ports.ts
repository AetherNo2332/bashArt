import type {
  PluginItem,
  PluginSettings,
  SkillEditorDraft,
  SkillItem,
  SkillInstallDraft,
  SkillLibraryAssignment,
  SkillLibraryCategory,
  SkillPackageFile,
  SkillScope,
} from './types'

/**
 * skills 域端口（纯类型声明）。IO（fetch / 持久化 / 网络）一律经此注入，
 * 业务组件不直接访问 services / localStorage / localforage（守卫 G4）。
 *
 * 后端合同未对齐的能力（B-05：capability/skills、tools 不存在；B-06：业务域 module 缺失），
 * 端口回退实现返回 null / 空数组 / 不可用结果，页面据此渲染外壳、disabled 占位与缺口文案；
 * 不造本地假成功提交链路。真实 wire 适配由 app 装配层注入。
 */
export interface SkillsPorts {
  /** 后端是否已接入；false 时页面渲染外壳 + disabled + 缺口文案。 */
  available: boolean
  /** 账号语义 scope：账号切换后旧结果由消费方丢弃。 */
  accountScope: string

  /** 技能目录（按范围读取；计数独立于搜索 / 分类）。 */
  listSkills(scope: SkillScope, signal?: AbortSignal): Promise<SkillItem[]>
  /** 技能详情 + 文件清单；未接入返回 null。 */
  getSkillDetail(skillId: string, signal?: AbortSignal): Promise<SkillItem | null>
  /** 安装技能（Markdown / ZIP / GitHub 三来源）；未接入返回 null。 */
  installSkill(
    draft: SkillInstallDraft,
    signal?: AbortSignal,
  ): Promise<{ skillId: string } | null>
  /** 编辑已有技能的元数据与指令；未接入返回 false。 */
  updateSkill(
    skillId: string,
    draft: SkillEditorDraft,
    signal?: AbortSignal,
  ): Promise<boolean>
  /** 收藏 / 取消收藏；未接入返回当前态不变。 */
  toggleFavorite(skillId: string, favorite: boolean, signal?: AbortSignal): Promise<boolean>
  /** 加入 / 移除技能；未接入返回当前态不变。 */
  toggleAdded(skillId: string, added: boolean, signal?: AbortSignal): Promise<boolean>
  /**
   * 设置 / 清除个人库分类归属（categoryId 为空串即清除）。
   * 成功后返回服务端回执；失败抛出分类化错误（不伪造成成功）。
   */
  setLibraryCategory(skillId: string, categoryId: string, signal?: AbortSignal): Promise<SkillLibraryAssignment>
  /** 个人 / 平台分类清单。 */
  listCategories(scope: SkillScope, signal?: AbortSignal): Promise<SkillLibraryCategory[]>

  /** 工作台 IDE：读取技能包文件。 */
  readSkillFiles(skillId: string, signal?: AbortSignal): Promise<SkillPackageFile[]>
  /** 工作台 IDE：批量保存（带 baseVersionId 乐观并发）；冲突时 conflict=true。 */
  saveSkillFiles(
    skillId: string,
    files: SkillPackageFile[],
    baseVersionId: string,
    signal?: AbortSignal,
  ): Promise<{ revision: string; conflict: boolean } | null>

  /** 插件目录。 */
  listPlugins(signal?: AbortSignal): Promise<PluginItem[]>
  /** 插件启用 / 停用；未接入返回当前态不变。 */
  setPluginEnabled(pluginId: string, enabled: boolean, signal?: AbortSignal): Promise<boolean>
  /** 插件 manifest 设置保存；未接入返回 false。 */
  savePluginSettings(settings: PluginSettings, signal?: AbortSignal): Promise<boolean>
}

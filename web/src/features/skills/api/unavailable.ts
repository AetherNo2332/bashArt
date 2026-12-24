import type { SkillsPorts } from '../model/ports'
import type {
  PluginItem,
  PluginSettings,
  SkillEditorDraft,
  SkillItem,
  SkillInstallDraft,
  SkillLibraryCategory,
  SkillPackageFile,
} from '../model/types'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailableSkillsPortError extends Error {
  constructor(public readonly port: string) {
    super(`skills port unavailable: ${port}`)
    this.name = 'UnavailableSkillsPortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailableSkillsPortError(port))
}

/**
 * 缺省端口：后端合同未接入时的回退实现（B-05：capability/skills、tools 不存在；B-06：业务域 module 缺失）。
 *
 * 读类方法返回空数组 / null；写类 / 保存类方法拒绝，由 UI 标注缺口。
 * 真实端口由 app 装配层注入实现了 `SkillsPorts` 的适配器替换本回退。
 */
export function createUnavailableSkillsPorts(): SkillsPorts {
  const emptySkills = (): Promise<SkillItem[]> => Promise.resolve([])
  const emptyCategories = (): Promise<SkillLibraryCategory[]> => Promise.resolve([])
  const emptyFiles = (): Promise<SkillPackageFile[]> => Promise.resolve([])
  const emptyPlugins = (): Promise<PluginItem[]> => Promise.resolve([])

  return {
    available: false,
    accountScope: 'unauthenticated',
    listSkills: emptySkills,
    getSkillDetail: () => Promise.resolve(null),
    installSkill: (_draft: SkillInstallDraft) => rejectUnavailable('installSkill'),
    updateSkill: (_skillId: string, _draft: SkillEditorDraft) => rejectUnavailable('updateSkill'),
    toggleFavorite: (_skillId: string, favorite: boolean) => Promise.resolve(favorite),
    toggleAdded: (_skillId: string, added: boolean) => Promise.resolve(added),
    setLibraryCategory: () => rejectUnavailable('setLibraryCategory'),
    listCategories: emptyCategories,
    readSkillFiles: emptyFiles,
    saveSkillFiles: () => rejectUnavailable('saveSkillFiles'),
    listPlugins: emptyPlugins,
    setPluginEnabled: (_pluginId: string, enabled: boolean) => Promise.resolve(enabled),
    savePluginSettings: (_settings: PluginSettings) => Promise.resolve(false),
  }
}

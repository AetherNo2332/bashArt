import type { SkillFilesSnapshot, SkillListResult, SkillsPorts } from '../model/ports'
import type {
  SkillEditorDraft,
  SkillInstallDraft,
  SkillLibraryCategory,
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
 * 缺省端口：未注入真实适配器时的回退实现。
 * 读类方法返回空结果 / null；写类方法拒绝，不造假成功回执。
 */
export function createUnavailableSkillsPorts(): SkillsPorts {
  const emptyList = (): Promise<SkillListResult> =>
    Promise.resolve({
      items: [],
      total: 0,
      counts: { public: 0, mine: 0, created: 0, favorites: 0 },
    })
  const emptyCategories = (): Promise<SkillLibraryCategory[]> => Promise.resolve([])
  const emptyFiles = (): Promise<SkillFilesSnapshot> => Promise.resolve({ files: [], versionId: '' })

  return {
    available: false,
    accountScope: 'unauthenticated',
    listSkills: emptyList,
    getSkillDetail: () => Promise.resolve(null),
    installSkill: (_draft: SkillInstallDraft) => rejectUnavailable('installSkill'),
    installSkillZip: () => rejectUnavailable('installSkillZip'),
    inspectSkillZipBundle: () => rejectUnavailable('inspectSkillZipBundle'),
    installSkillZipBundle: () => rejectUnavailable('installSkillZipBundle'),
    updateSkill: (_skillId: string, _draft: SkillEditorDraft) => rejectUnavailable('updateSkill'),
    updateSkillStatus: () => rejectUnavailable('updateSkillStatus'),
    deleteSkill: () => rejectUnavailable('deleteSkill'),
    toggleFavorite: (_skillId: string, favorite: boolean) => Promise.resolve(favorite),
    toggleAdded: (_skillId: string, added: boolean) => Promise.resolve(added),
    setLibraryCategory: () => rejectUnavailable('setLibraryCategory'),
    listCategories: emptyCategories,
    createCategory: () => rejectUnavailable('createCategory'),
    deleteCategory: () => rejectUnavailable('deleteCategory'),
    readSkillFiles: emptyFiles,
    readSkillVersionFiles: emptyFiles,
    saveSkillFiles: () => rejectUnavailable('saveSkillFiles'),
  }
}

/**
 * skills 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/skills'`。
 */

export { SkillsPage, SkillIdePage } from './ui'
export type { SkillsPageProps, SkillIdePageProps } from './ui'
export { createUnavailableSkillsPorts, UnavailableSkillsPortError } from './api'

export { EXT_TO_LANGUAGE, languageFromPath, mimeTypeFromLanguage } from './model'
export type { SkillFilesSnapshot, SkillsPorts } from './model'
export type {
  SkillItem,
  SkillInstallMode,
  SkillLibraryAssignment,
  SkillLibraryCategory,
  SkillListQuery,
  SkillListResult,
  SkillPackageFile,
  SkillScope,
  SkillSort,
  SkillStatus,
  SkillStatusUpdateResult,
  SkillVersionSummary,
  IdeViewMode,
} from './model'

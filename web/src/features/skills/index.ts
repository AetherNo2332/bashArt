/**
 * skills 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/skills'`。
 */

export { SkillsPage, SkillIdePage, PluginsPage } from './ui'
export type { SkillsPageProps, SkillIdePageProps, PluginsPageProps } from './ui'
export { createUnavailableSkillsPorts, UnavailableSkillsPortError } from './api'

export type { SkillsPorts } from './model'
export type {
  PluginItem,
  PluginManifestField,
  PluginSettings,
  PluginSource,
  PluginStatus,
  SkillItem,
  SkillInstallMode,
  SkillLibraryAssignment,
  SkillLibraryCategory,
  SkillPackageFile,
  SkillScope,
  SkillSort,
  IdeViewMode,
} from './model'

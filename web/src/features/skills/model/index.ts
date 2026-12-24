/**
 * skills 域模型层出口：纯类型、端口声明与纯函数。
 * 不持有 React / IO / 兄弟层依赖（守卫 G3）。
 */

export type { SkillsPorts } from './ports'
export type {
  PluginFilter,
  PluginItem,
  PluginManifestField,
  PluginSettings,
  PluginSource,
  PluginStatus,
  SkillEditorDraft,
  SkillFilter,
  SkillInstallDraft,
  SkillInstallMode,
  SkillItem,
  SkillLibraryAssignment,
  SkillLibraryCategory,
  SkillPackageFile,
  SkillScope,
  SkillSort,
  DetailFileView,
  IdeViewMode,
} from './types'
export {
  PLUGIN_CATEGORIES,
  SKILL_PAGE_SIZES,
  SKILL_SCOPES,
  SKILL_SORTS,
  emptyEditorDraft,
  emptyInstallDraft,
  emptyPluginFilter,
  emptySkillFilter,
} from './types'

export {
  filterPlugins,
  filterSkills,
  matchesKeyword,
  paginateSkills,
  pluginMatchesKeyword,
  sortSkills,
} from './filters'
export type { SkillPage } from './filters'
export { buildFileTree, defaultSelectedPath, filterFileTree } from './file-tree'
export type { FileTreeNode } from './file-tree'
export { formatCompactCount, normalizeCategory, uniqueCategories } from './catalog'
export { emptyPluginSettings, normalizeManifestFields } from './manifest'
export { matchShortcut, SHORTCUTS } from './shortcuts'
export type { ShortcutEvent, ShortcutId, ShortcutBinding } from './shortcuts'
export {
  beginSubmit,
  detectConflict,
  dismissConflict,
  initialConflictState,
  isFlightActive,
  requestConfirm,
  settleSubmit,
} from './conflict'
export type { ConflictResolution, ConflictState, ConflictStatus } from './conflict'

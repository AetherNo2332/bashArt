/**
 * skills 域模型层出口：纯类型、端口声明与纯函数。
 * 不持有 React / IO / 兄弟层依赖（守卫 G3）。
 */

export type {
  SkillFilesSnapshot,
  SkillsPorts,
  SkillListQuery,
  SkillListResult,
  SkillStatusUpdateResult,
} from './ports'
export type {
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
  SkillStatus,
  SkillVersionSummary,
  DetailFileView,
  IdeViewMode,
} from './types'
export {
  SKILL_PAGE_SIZES,
  SKILL_SCOPES,
  SKILL_SORTS,
  emptyEditorDraft,
  emptyInstallDraft,
  emptySkillFilter,
} from './types'

export { sortSkills } from './filters'
export { EXT_TO_LANGUAGE, languageFromPath, mimeTypeFromLanguage } from './language'
export { buildFileTree, defaultSelectedPath, filterFileTree } from './file-tree'
export type { FileTreeNode } from './file-tree'
export { formatCompactCount, normalizeCategory, uniqueCategories } from './catalog'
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

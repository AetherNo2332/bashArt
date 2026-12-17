/**
 * shortplay 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/shortplay'`，不得深层 import。
 */

export { ShortplaysPage, NewShortplayPage, ShortplayDetailPage } from './ui'
export type {
  ShortplaysPageProps,
  NewShortplayPageProps,
  ShortplayDetailPageProps,
} from './ui'

export { createUnavailableShortplayPorts, UnavailablePortError } from './api'

export type { ShortplayPorts } from './model/ports'

export type {
  AspectRatio,
  AssetJobStatus,
  AssetKind,
  AssetSummary,
  DetailTab,
  EpisodeDraft,
  EpisodeSummary,
  LanguageOption,
  ModelChoice,
  ModelSlotOption,
  ReferenceSchemeOption,
  ShortplayDetail,
  ShortplayDraft,
  ShortplayProject,
  ShortplaySettings,
  StyleOption,
} from './model/types'

export { ASPECT_RATIO_VALUES, MAX_SCRIPT_CHARS, MODEL_SLOT_COUNT } from './model/types'

export {
  appendEpisode,
  ASSET_KIND_ORDER,
  canSubmit,
  createDraft,
  defaultSettings,
  draftIssues,
  emptyEpisode,
  episodeIssues,
  groupAssets,
  isAspectRatio,
  isScriptOverLimit,
  jobStatusTone,
  normalizeSettings,
  patchEpisode,
  removeEpisode,
  scriptLength,
  scriptRemaining,
  selectAspect,
  selectLanguage,
  selectStyle,
  settingsEqual,
  setDraftName,
} from './model/rules'
export type { AssetTone, DraftIssue, EpisodeIssue } from './model/rules'

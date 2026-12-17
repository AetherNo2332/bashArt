import type { MediaSyncMode, MediaSyncState } from './types'

/** 同步能力是否可用：端口未接入（B-04）时不可用，规则面板只读。 */
export function syncAvailable(state: MediaSyncState): boolean {
  return state.available
}

/** 当前生效的同步级别；未开启返回 null。 */
export function activeSyncMode(state: MediaSyncState): MediaSyncMode | null {
  return state.mode
}

/** 规则可否保存：能力可用且选择了级别。 */
export function canSaveSync(state: MediaSyncState, mode: MediaSyncMode | null): boolean {
  return state.available && mode !== null
}

/** 媒体同步三级规则的覆盖层级（面板分区派生用，不做按 mode 文案分派）。 */
export type SyncRuleLevel = 'project' | 'canvas' | 'single'

export function syncRuleLevels(): readonly SyncRuleLevel[] {
  return ['project', 'canvas', 'single']
}

export interface SyncActionAvailability {
  /** 补传：本机有缓存、云端无副本时可补传。 */
  backfill: boolean
  /** 删除云端副本：云端已有副本时可删除。 */
  deleteCopy: boolean
}

/** 补传 / 删除副本的可用性纯判定；能力未接入时两项均不可用。 */
export function syncActions(state: MediaSyncState): SyncActionAvailability {
  return {
    backfill: state.available && state.localOnly,
    deleteCopy: state.available && !state.localOnly,
  }
}

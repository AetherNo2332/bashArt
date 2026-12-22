import type { Context, DramaProjectStatus, Settings } from './types'
import { STAGE_KEYS } from './types'

/**
 * 生命周期不变量：项目级与集级工作流的「下一步可执行动作」派生。
 *
 * 拥有的不变量：给定当前项目状态 / 集阶段，唯一推出还能做哪一步（推进阶段、确认范围）。
 */

/** 项目状态 → 可执行的下一步动作；completed 无下一步。 */
export function lifecycle(status: DramaProjectStatus) {
  return ({ draft: 'start', running: 'pause', paused: 'resume', completed: null } as const)[status]
}

/** 集级推进：下一阶段键 + 确认范围（episode / sample）。 */
export function episodeActions(mode: Settings['mode'], episode: Context['episode']) {
  const index = STAGE_KEYS.indexOf(episode.stage)
  const scope =
    episode.stage !== 'confirm'
      ? undefined
      : mode === 'episode_confirm'
        ? 'episode'
        : mode === 'sample_confirm' && episode.index === 1
          ? 'sample'
          : undefined
  return { next: index < 0 ? undefined : STAGE_KEYS[index + 1], scope } as const
}

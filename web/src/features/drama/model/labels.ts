import type { DramaProjectStatus } from './types'

export const errorKeys = {
  featureDisabled: 'drama.error.featureDisabled',
  conflict: 'drama.error.conflict',
  insufficientBalance: 'drama.error.insufficientBalance',
  unauthenticated: 'drama.error.unauthenticated',
  denied: 'drama.error.denied',
  notFound: 'drama.error.notFound',
  deferred: 'drama.error.deferred',
  validation: 'drama.error.validation',
  tooLarge: 'drama.error.tooLarge',
  unavailable: 'drama.error.unavailable',
  unknown: 'drama.error.unknown',
} as const
export const stageKeys = {
  script: 'drama.stage.script',
  prompt: 'drama.stage.prompt',
  confirm: 'drama.stage.confirm',
  video: 'drama.stage.video',
  render: 'drama.stage.render',
  done: 'drama.stage.done',
} as const
export const confirmKeys = {
  sample: 'drama.confirm.sample',
  episode: 'drama.confirm.episode',
} as const
export const issueKeys = {
  titleEmpty: 'drama.create.issue.titleEmpty',
  sourceEmpty: 'drama.create.issue.sourceEmpty',
  invalidSplit: 'drama.create.issue.invalidSplit',
  invalidTitle: 'drama.create.issue.invalidTitle',
} as const
export const reviewKeys = {
  sample: 'drama.create.review.sample',
  promptPerEpisode: 'drama.create.review.promptPerEpisode',
  automatic: 'drama.create.review.automatic',
} as const
export const workModeKeys = {
  sample_confirm: 'drama.create.review.sample',
  episode_confirm: 'drama.create.review.promptPerEpisode',
  auto: 'drama.create.review.automatic',
} as const
export const actionKeys = {
  clip: 'drama.clip',
  final: 'drama.final',
  current: 'drama.current',
  stale: 'drama.stale',
  start: 'drama.start',
  pause: 'drama.pause',
  resume: 'drama.resume',
  dispatch: 'drama.dispatch',
  reconcile: 'drama.reconcile',
  advance: 'drama.advance',
} as const

/** 项目状态 → 文案键。 */
export function projectStatusKey(status: DramaProjectStatus) {
  return (
    {
      running: 'drama.status.running',
      paused: 'drama.status.paused',
      draft: 'drama.status.draft',
      completed: 'drama.status.completed',
    } as const
  )[status]
}

export {
  createChannelAdminAdapter,
  type ChannelAdminAdapterDeps,
  type ChannelAdminError,
  type ChannelAdminErrorCode,
} from './adapter'
export type { ChannelAdminPort } from './ports'
export type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  AdminRecentFailureDTO,
  ProbeResultDTO,
  UpstreamCandidateDTO,
} from './contracts'

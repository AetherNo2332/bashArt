import type { Channel, ChannelModel, ChannelWrite, PriceTier } from './contracts'

export interface ChannelAdminPort {
  listChannels(includeDisabled?: boolean, signal?: AbortSignal): Promise<Channel[]>
  createChannel(channel: ChannelWrite, signal?: AbortSignal): Promise<Channel>
  updateChannel(id: string, channel: ChannelWrite, signal?: AbortSignal): Promise<Channel>
  deleteChannel(id: string, signal?: AbortSignal): Promise<{ status: string }>
  setConcurrencyLimit(id: string, limit: number, signal?: AbortSignal): Promise<Channel>
  createChannelModel(model: ChannelModel, signal?: AbortSignal): Promise<ChannelModel>
  deleteChannelModel(id: string, signal?: AbortSignal): Promise<{ status: string }>
  createPriceTier(tier: PriceTier, signal?: AbortSignal): Promise<PriceTier>
  deletePriceTier(id: string, signal?: AbortSignal): Promise<{ status: string }>
}

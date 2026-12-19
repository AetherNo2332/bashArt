import type { PolicySettingRecord, PolicySettingStored } from './contracts'

export interface PolicySettingsPort {
  get(key: string, signal?: AbortSignal): Promise<PolicySettingRecord>
  put(
    key: string,
    value: unknown,
    expectedRevision?: number,
    signal?: AbortSignal,
  ): Promise<PolicySettingStored>
}

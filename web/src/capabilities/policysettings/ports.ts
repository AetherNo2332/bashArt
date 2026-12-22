/**
 * policysettings 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type {
  DrawingEngine,
  FeaturesProjection,
  MaskedPlatformStorageConfig,
  PlatformStorageConfigInput,
  PlatformStorageProbeVerdict,
  PolicySetting,
  PolicySettingStored,
  PublicAppearance,
} from './contracts'

/**
 * 管理面轴：后台读写系统设置（`/admin/settings`）。
 *
 * 缺省语义（与后端 `Store.Get` 一致）：key 尚无行是“数据缺失”而不是失败——
 * `get` 在 404 / `policysettings.missing` 时解析为 `null`；其余失败抛分类化
 * `PolicySettingsError`，不用 boolean / 含糊 null 掩盖。
 */
export interface PolicySettingsAdminPort {
  /** 读取一条设置；未设置（404 / missing）返回 `null`。 */
  get(key: string, signal?: AbortSignal): Promise<PolicySetting | null>

  /**
   * 写入一条设置；`rawJSONValue` 为原始 JSON 值，`expectedRevision` 为读到的乐观
   * 并发令牌（缺省表示不校验）。成功返回存储后的 key 与新 revision。
   */
  set(
    key: string,
    rawJSONValue: unknown,
    expectedRevision?: number,
    signal?: AbortSignal,
  ): Promise<PolicySettingStored>
}

/**
 * 公开匿名读轴：外观投影、特性开关投影、默认画布引擎（`/public/*` 与 `/features`）。
 * 欢迎页门禁没有独立读轴，消费方只读 `/features` 的 `welcomeEnabled`。
 */
export interface PolicySettingsPublicPort {
  /**
   * 站点外观投影（`/public/appearance`）。
   * 失败 / 缺行返回安全空外观（全空串 / 布尔 false），不抛错、不伪造品牌。
   */
  getPublicAppearance(signal?: AbortSignal): Promise<PublicAppearance>

  /**
   * 特性开关投影（`/features`）。
   * 失败 / 缺行返回 `configured:false` 且全部开关 false（fail-closed 隐藏入口）。
   */
  getFeatures(signal?: AbortSignal): Promise<FeaturesProjection>

  /**
   * 默认画布引擎；不可用 / 缺行 / 坏值按 `excalidraw`（fail-closed）处理。
   * 消费方据此选择画布编辑器实现，不在本地猜测其它默认值。
   */
  drawingEngine(signal?: AbortSignal): Promise<DrawingEngine>
}

/**
 * 平台存储配置管理面轴（`/admin/settings/storage`）：masked 读、CAS 保存、草稿自检。
 * 凭据只经提交草稿下行，读轴永不回显；`expectedRevision` 为读到的 CAS 令牌。
 */
export interface PlatformStorageAdminPort {
  /** 读取平台存储 masked 配置；缺行投影为零值，失败抛分类化错误。 */
  getConfig(signal?: AbortSignal): Promise<MaskedPlatformStorageConfig>

  /**
   * CAS 保存平台存储配置；`expectedRevision` 为读到的乐观并发令牌，冲突由后端判 409。
   * 成功返回保存后的 masked 投影（新 revision 与自检结论）。
   */
  saveConfig(
    input: PlatformStorageConfigInput,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<MaskedPlatformStorageConfig>

  /** 草稿自检：用提交草稿合并既有凭证跑一轮写 → 读回 → 删，结论不落库。 */
  testConfig(
    input: PlatformStorageConfigInput,
    signal?: AbortSignal,
  ): Promise<PlatformStorageProbeVerdict>
}

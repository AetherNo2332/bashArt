import type { AdminConfig, AdminNavConfig, ConfigField } from '../types'

/** F 组（系统设置）：设置中心外壳。 */

const ARK_FIELDS: readonly ConfigField[] = [
  { key: 'group', labelKey: 'admin.field.group', kind: 'text', placeholderKey: 'admin.field.group.placeholder' },
  { key: 'session', labelKey: 'admin.field.session', kind: 'text', placeholderKey: 'admin.field.session.placeholder' },
  { key: 'reviewEnabled', labelKey: 'admin.field.reviewEnabled', kind: 'switch' },
  { key: 'grantEnabled', labelKey: 'admin.field.grantEnabled', kind: 'switch' },
]

/**
 * 自动退款开关：`auto_refund_enabled` 是内置 bool 标量键，billing 维护扫描每次读取；
 * 缺行 / 畸形 / 读取失败在后端 fail-closed 为关闭。
 */
const AUTO_REFUND_FIELDS: readonly ConfigField[] = [
  {
    key: 'autoRefundEnabled',
    labelKey: 'admin.field.autoRefundEnabled',
    kind: 'switch',
    hintKey: 'admin.field.autoRefundEnabled.hint',
  },
]

/**
 * 用户自带 S3 开关：`allow_user_s3` 是独立的 bool 内置键，与 `storage.system` 对象
 * 形状分开；凭证仍只走环境变量，不在此表单录入。
 */
const STORAGE_ACCESS_FIELDS: readonly ConfigField[] = [
  { key: 'allowUserS3', labelKey: 'admin.field.allowUserS3', kind: 'switch' },
]

/**
 * 访问设置字段，对齐 policysettings 键目录：
 * - 标量键：`sms_email_registration` / `require_email_on_register` /
 *   `verification_code_enabled` / `login_mode` / `agreement_title` /
 *   `agreement_content` / `linuxdo_enabled`；
 *   (`email_domain_whitelist` 现并入 M 组 mail-settings 同页)
 * - Linux.do 连接对象：`linuxdo_oauth`（嵌套字段经 `linuxdo_oauth.<field>` 声明）；
 * - 客户端 secret 只存不回显：密码型字段留空表示保持既有 secret，仅在用户输入时下发。
 */
const ACCESS_FIELDS: readonly ConfigField[] = [
  { key: 'registrationEnabled', labelKey: 'admin.field.registrationEnabled', kind: 'switch', policyKey: 'sms_email_registration' },
  { key: 'requireEmail', labelKey: 'admin.field.requireEmail', kind: 'switch', policyKey: 'require_email_on_register' },
  {
    key: 'useVerificationCode',
    labelKey: 'admin.field.useVerificationCode',
    kind: 'switch',
    policyKey: 'verification_code_enabled',
    hintKey: 'admin.field.useVerificationCode.hint',
  },
  {
    key: 'loginMode',
    labelKey: 'admin.field.loginMode',
    kind: 'select',
    policyKey: 'login_mode',
    options: [
      { value: 'modal', labelKey: 'admin.field.loginMode.modal' },
      { value: 'page', labelKey: 'admin.field.loginMode.page' },
    ],
  },
  { key: 'agreementTitle', labelKey: 'admin.field.agreementTitle', kind: 'text', policyKey: 'agreement_title' },
  { key: 'agreementContent', labelKey: 'admin.field.agreementContent', kind: 'textarea', policyKey: 'agreement_content' },
  { key: 'linuxdoEnabled', labelKey: 'admin.field.linuxdoEnabled', kind: 'switch', policyKey: 'linuxdo_enabled' },
  {
    key: 'linuxdoClientAuthMethod',
    labelKey: 'admin.field.linuxdoClientAuthMethod',
    kind: 'select',
    policyKey: 'linuxdo_oauth.client_auth_method',
    options: [
      { value: 'client_secret_post', labelKey: 'admin.field.linuxdoClientAuthMethod.client_secret_post' },
      { value: 'client_secret_basic', labelKey: 'admin.field.linuxdoClientAuthMethod.client_secret_basic' },
    ],
  },
  { key: 'linuxdoClientId', labelKey: 'admin.field.linuxdoClientId', kind: 'text', policyKey: 'linuxdo_oauth.client_id' },
  {
    key: 'linuxdoClientSecret',
    labelKey: 'admin.field.linuxdoClientSecret',
    kind: 'password',
    policyKey: 'linuxdo_oauth.client_secret',
    placeholderKey: 'admin.field.linuxdoClientSecret.placeholder',
    hintKey: 'admin.field.linuxdoClientSecret.hint',
  },
  { key: 'linuxdoAuthorizationUrl', labelKey: 'admin.field.linuxdoAuthorizationUrl', kind: 'text', policyKey: 'linuxdo_oauth.authorization_url' },
  { key: 'linuxdoTokenUrl', labelKey: 'admin.field.linuxdoTokenUrl', kind: 'text', policyKey: 'linuxdo_oauth.token_url' },
  { key: 'linuxdoUserInfoUrl', labelKey: 'admin.field.linuxdoUserInfoUrl', kind: 'text', policyKey: 'linuxdo_oauth.user_info_url' },
  { key: 'linuxdoRedirectUrl', labelKey: 'admin.field.linuxdoRedirectUrl', kind: 'text', policyKey: 'linuxdo_oauth.redirect_url' },
  { key: 'linuxdoScopes', labelKey: 'admin.field.linuxdoScopes', kind: 'text', policyKey: 'linuxdo_oauth.scopes' },
  { key: 'linuxdoSubjectField', labelKey: 'admin.field.linuxdoSubjectField', kind: 'text', policyKey: 'linuxdo_oauth.subject_field' },
  { key: 'linuxdoUsernameField', labelKey: 'admin.field.linuxdoUsernameField', kind: 'text', policyKey: 'linuxdo_oauth.username_field' },
  { key: 'linuxdoDisplayNameField', labelKey: 'admin.field.linuxdoDisplayNameField', kind: 'text', policyKey: 'linuxdo_oauth.display_name_field' },
  { key: 'linuxdoEmailField', labelKey: 'admin.field.linuxdoEmailField', kind: 'text', policyKey: 'linuxdo_oauth.email_field' },
  { key: 'linuxdoAvatarField', labelKey: 'admin.field.linuxdoAvatarField', kind: 'text', policyKey: 'linuxdo_oauth.avatar_field' },
]

const AGENT_FIELDS: readonly ConfigField[] = [
  { key: 'slotCount', labelKey: 'admin.field.slotCount', kind: 'number', min: 0, max: 64 },
  { key: 'residentEnabled', labelKey: 'admin.field.residentEnabled', kind: 'switch' },
  { key: 'canvasLimit', labelKey: 'admin.field.canvasLimit', kind: 'number', min: 1, max: 1000 },
  { key: 'dynamicSubagents', labelKey: 'admin.field.dynamicSubagents', kind: 'switch' },
  { key: 'webSearch', labelKey: 'admin.field.webSearch', kind: 'switch' },
  { key: 'defaultSkills', labelKey: 'admin.field.defaultSkills', kind: 'text', placeholderKey: 'admin.field.defaultSkills.placeholder' },
]

const FEATURES_FIELDS: readonly ConfigField[] = [
  { key: 'welcomeEnabled', labelKey: 'admin.field.welcomeEnabled', kind: 'switch' },
  { key: 'shortDramaEnabled', labelKey: 'admin.field.shortDramaEnabled', kind: 'switch' },
  { key: 'taskCenterEnabled', labelKey: 'admin.field.taskCenterEnabled', kind: 'switch' },
  { key: 'creditsEnabled', labelKey: 'admin.field.creditsEnabled', kind: 'switch' },
  { key: 'customChannelsEnabled', labelKey: 'admin.field.customChannelsEnabled', kind: 'switch' },
  { key: 'frontendModelsEnabled', labelKey: 'admin.field.frontendModelsEnabled', kind: 'switch' },
  { key: 'pluginCenterEnabled', labelKey: 'admin.field.pluginCenterEnabled', kind: 'switch' },
  { key: 'systemPluginsVisibleToUsers', labelKey: 'admin.field.systemPluginsVisibleToUsers', kind: 'switch' },
  { key: 'inspirationSourcesVisible', labelKey: 'admin.field.inspirationSourcesVisible', kind: 'switch' },
  { key: 'timelineTranscriptionEnabled', labelKey: 'admin.field.timelineTranscriptionEnabled', kind: 'switch' },
  { key: 'imageWorkbenchEnabled', labelKey: 'admin.field.imageWorkbenchEnabled', kind: 'switch' },
  { key: 'videoWorkbenchEnabled', labelKey: 'admin.field.videoWorkbenchEnabled', kind: 'switch' },
  { key: 'ecommerceEnabled', labelKey: 'admin.field.ecommerceEnabled', kind: 'switch' },
  { key: 'ecommerceVideoEnabled', labelKey: 'admin.field.ecommerceVideoEnabled', kind: 'switch' },
]

const DRAWING_ENGINE_FIELDS: readonly ConfigField[] = [
  {
    key: 'defaultEngine',
    labelKey: 'admin.field.defaultEngine',
    kind: 'select',
    options: [
      { value: 'excalidraw', labelKey: 'admin.field.engine.excalidraw' },
      { value: 'tldraw', labelKey: 'admin.field.engine.tldraw' },
    ],
  },
]

/**
 * 站点外观字段，对齐后端 `site_appearance` 公开安全投影形状；主题态只归 theme-provider，
 * 本表单不暴露任何皮肤主题选项（主题纪律：token 只在 styles.css）。
 */
const APPEARANCE_FIELDS: readonly ConfigField[] = [
  { key: 'brandName', labelKey: 'admin.field.brandName', kind: 'text', placeholderKey: 'admin.field.brandName.placeholder' },
  { key: 'loginTitle', labelKey: 'admin.field.loginTitle', kind: 'text', placeholderKey: 'admin.field.loginTitle.placeholder' },
  { key: 'loginDescription', labelKey: 'admin.field.loginDescription', kind: 'textarea', placeholderKey: 'admin.field.loginDescription.placeholder' },
  { key: 'logoLight', labelKey: 'admin.field.logoLight', kind: 'text', placeholderKey: 'admin.field.logoLight.placeholder' },
  { key: 'logoDark', labelKey: 'admin.field.logoDark', kind: 'text', placeholderKey: 'admin.field.logoDark.placeholder' },
  { key: 'loginVideo', labelKey: 'admin.field.loginVideo', kind: 'text', placeholderKey: 'admin.field.loginVideo.placeholder' },
  { key: 'loginPoster', labelKey: 'admin.field.loginPoster', kind: 'text', placeholderKey: 'admin.field.loginPoster.placeholder' },
  { key: 'loginAutoplay', labelKey: 'admin.field.loginAutoplay', kind: 'switch' },
  { key: 'seoTitle', labelKey: 'admin.field.seoTitle', kind: 'text', placeholderKey: 'admin.field.seoTitle.placeholder' },
  { key: 'seoDescription', labelKey: 'admin.field.seoDescription', kind: 'textarea', placeholderKey: 'admin.field.seoDescription.placeholder' },
  { key: 'seoKeywords', labelKey: 'admin.field.seoKeywords', kind: 'text', placeholderKey: 'admin.field.seoKeywords.placeholder' },
  { key: 'footerCopyright', labelKey: 'admin.field.footerCopyright', kind: 'text', placeholderKey: 'admin.field.footerCopyright.placeholder' },
  { key: 'icpEnabled', labelKey: 'admin.field.icpEnabled', kind: 'switch' },
  { key: 'icpNumber', labelKey: 'admin.field.icpNumber', kind: 'text', placeholderKey: 'admin.field.icpNumber.placeholder' },
  { key: 'purchaseLink', labelKey: 'admin.field.purchaseLink', kind: 'text', placeholderKey: 'admin.field.purchaseLink.placeholder' },
]

export const SETTINGS_CONFIGS: readonly AdminNavConfig[] = [
  // ── F 系统设置 ────────────────────────────────────────────────────────────
  {
    id: 'settings',
    group: 'F',
    route: '/admin/settings',
    titleKey: 'admin.config.settings.title',
    descriptionKey: 'admin.config.settings.description',
    // 设置中心外壳：16 项系统设置由 SettingsCenter 按子域分组承载，
    // 各项声明仍留在 ADMIN_CONFIGS 作为单一真源，仅从导航派生集中排除（见文件末尾）。
    kind: 'settings-center',
    port: 'getPolicySetting',
  },
]

export const SETTINGS_EMBEDDED_CONFIGS: readonly AdminConfig[] = [
  {
    id: 'appearance',
    group: 'F',
    titleKey: 'admin.config.appearance.title',
    descriptionKey: 'admin.config.appearance.description',
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'site_appearance',
    fields: APPEARANCE_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'drawing-engine',
    group: 'F',
    titleKey: 'admin.config.drawing-engine.title',
    descriptionKey: 'admin.config.drawing-engine.description',
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'drawing_engine',
    fields: DRAWING_ENGINE_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'features',
    group: 'F',
    titleKey: 'admin.config.features.title',
    descriptionKey: 'admin.config.features.description',
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'feature_availability',
    fields: FEATURES_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'agent',
    group: 'F',
    titleKey: 'admin.config.agent.title',
    descriptionKey: 'admin.config.agent.description',
    kind: 'form',
    // 真实缺口：agent 设置尚无后端合同，保存动作保持声明禁用。
    gap: 'B-05',
    gapLabelKey: 'admin.gap.B-05',
    port: 'getPolicySetting',
    fields: AGENT_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default', disabled: true }],
  },
  {
    id: 'access',
    group: 'F',
    titleKey: 'admin.config.access.title',
    descriptionKey: 'admin.config.access.description',
    kind: 'form',
    port: 'getPolicySetting',
    fields: ACCESS_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'storage',
    group: 'F',
    titleKey: 'admin.config.storage.title',
    descriptionKey: 'admin.config.storage.description',
    // 平台存储配置（后端 B9b）：masked 读 / CAS 保存 / 草稿自检，独立面板承载专用表单。
    kind: 'platform-storage',
    port: 'getPlatformStorageConfig',
  },
  {
    id: 'storage-quota',
    group: 'F',
    titleKey: 'admin.config.storage-quota.title',
    descriptionKey: 'admin.config.storage-quota.description',
    // 存储配额策略（storagequota 能力包）：策略文档读取 / CAS 保存 / 恢复默认，独立面板承载专用表单。
    kind: 'storage-quota-policy',
    port: 'getStorageQuotaPolicy',
  },
  {
    id: 'task-policy',
    group: 'F',
    titleKey: 'admin.config.task-policy.title',
    descriptionKey: 'admin.config.task-policy.description',
    // 任务运行策略（task 能力包）：task.policy 文档读取 / CAS 保存 / 恢复默认，独立面板承载专用表单；
    // 字段清单与区间 / 默认值由能力包元数据声明，注册表只声明页面形态与取数端口。
    kind: 'task-policy',
    port: 'getTaskPolicy',
  },
  {
    id: 'identity-policy',
    group: 'F',
    titleKey: 'admin.config.identity-policy.title',
    descriptionKey: 'admin.config.identity-policy.description',
    // 身份运行策略（identity 能力包）：identity.policy 文档读取 / CAS 保存 / 恢复默认，独立面板承载专用表单；
    // 字段清单与区间 / 默认值由能力包元数据声明，注册表只声明页面形态与取数端口。
    kind: 'identity-policy',
    port: 'getIdentityPolicy',
  },
  {
    id: 'assets-policy',
    group: 'F',
    titleKey: 'admin.config.assets-policy.title',
    descriptionKey: 'admin.config.assets-policy.description',
    // 资产运行策略（assets 能力包）：assets.policy 文档读取 / CAS 保存 / 恢复默认，独立面板承载专用表单；
    // 字段清单与区间 / 默认值 / 可空性由能力包元数据声明，注册表只声明页面形态与取数端口。
    kind: 'assets-policy',
    port: 'getAssetsPolicy',
  },
  {
    id: 'storage-access',
    group: 'F',
    titleKey: 'admin.config.storage-access.title',
    descriptionKey: 'admin.config.storage-access.description',
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'allow_user_s3',
    fields: STORAGE_ACCESS_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'ark-private-assets',
    group: 'F',
    titleKey: 'admin.config.ark-private-assets.title',
    descriptionKey: 'admin.config.ark-private-assets.description',
    kind: 'form',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'getPolicySetting',
    fields: ARK_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default', disabled: true }],
  },
  {
    id: 'response-interception',
    group: 'F',
    titleKey: 'admin.config.response-interception.title',
    descriptionKey: 'admin.config.response-interception.description',
    // 响应拦截（policysettings `response_interception` 键）：开关 + 有序规则数组的读 /
    // CAS 写由策略端点承载，独立面板渲染行内规则表与本地预览；字段形状归能力包
    // `capabilities/policysettings/policy.ts`，注册表只声明页面形态与取数端口。
    kind: 'response-interception',
    port: 'getPolicySetting',
    policyKey: 'response_interception',
  },
  {
    id: 'billing-auto-refund',
    group: 'F',
    titleKey: 'admin.config.billing-auto-refund.title',
    descriptionKey: 'admin.config.billing-auto-refund.description',
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'auto_refund_enabled',
    fields: AUTO_REFUND_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
]

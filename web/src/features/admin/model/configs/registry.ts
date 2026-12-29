import type { AdminConfig, ConfigColumn, ConfigField } from '../types'

/**
 * 后台配置对象注册表（声明单一真源）。
 *
 * 每条声明：路由模板 / 所属组 / 文案 key / 页面形态 / 后端缺口 / 端口方法 / 字段 / 列 / 动作。
 * 路由解析、侧栏导航、表单与列表渲染器全部从本表派生；老地址重定向不迁（侦察报告 §7）。
 *
 * 缺口标注对齐侦察报告 §6；只有真实缺后端 / 断链的配置对象才声明 `gap` + `gapLabelKey`，
 * PageFrame 仅对它们渲染缺口 Notice。已接通读 / 写 / 导出轴的对象不声明 gap，
 * 避免误导性的“能力包已就位”占位提示常驻在可用页面上：
 *  - capability：现有能力包（identity/audit/billing/policysettings/assets）可接；
 *  - B-03：渠道 / 模型目录（provider/logicalmodel）缺；
 *  - B-04：任务（task）缺，明细恢复不可用；
 *  - B-05：技能 / 工具（skills/tools）缺；
 *  - B-06：对应业务 module / 专属 capability 缺，先占位。
 */

// ── 列定义（跨配置复用）─────────────────────────────────────────────────────
const COL_NAME: ConfigColumn = { key: 'name', labelKey: 'admin.column.name' }
const COL_TITLE: ConfigColumn = { key: 'title', labelKey: 'admin.column.title' }
const COL_STATUS: ConfigColumn = { key: 'status', labelKey: 'admin.column.status', toneKey: 'badge' }
const COL_TIME: ConfigColumn = { key: 'time', labelKey: 'admin.column.time' }
const COL_DESC: ConfigColumn = { key: 'description', labelKey: 'admin.column.description' }
const COL_MODEL: ConfigColumn = { key: 'model', labelKey: 'admin.column.model' }
const COL_USER: ConfigColumn = { key: 'user', labelKey: 'admin.column.user' }
const COL_KIND: ConfigColumn = { key: 'kind', labelKey: 'admin.column.kind' }
const COL_GROUP: ConfigColumn = { key: 'group', labelKey: 'admin.column.group' }
const COL_ROLE: ConfigColumn = { key: 'role', labelKey: 'admin.column.role' }
const COL_RATE: ConfigColumn = { key: 'rate', labelKey: 'admin.column.rate' }
const COL_IS_DEFAULT: ConfigColumn = { key: 'isDefault', labelKey: 'admin.column.isDefault' }
const COL_OVERRIDES: ConfigColumn = { key: 'overrideCount', labelKey: 'admin.column.overrideCount' }
const COL_USERS: ConfigColumn = { key: 'userCount', labelKey: 'admin.column.userCount' }
const COL_CHANNELS: ConfigColumn = { key: 'channelIds', labelKey: 'admin.column.channel' }
const COL_DEVICE: ConfigColumn = { key: 'device', labelKey: 'admin.column.device' }
const COL_PROTOCOL: ConfigColumn = { key: 'protocol', labelKey: 'admin.column.protocol' }
const COL_CHANNEL: ConfigColumn = { key: 'channel', labelKey: 'admin.column.channel' }
const COL_MODEL_SCOPE: ConfigColumn = { key: 'scope', labelKey: 'admin.column.scope' }
const COL_ORDER: ConfigColumn = { key: 'order', labelKey: 'admin.column.order' }
const COL_NOTICE_TYPE: ConfigColumn = { key: 'noticeType', labelKey: 'admin.column.noticeType', toneKey: 'badge' }
const COL_LINK: ConfigColumn = { key: 'link', labelKey: 'admin.column.link' }
const COL_SORT_ORDER: ConfigColumn = { key: 'sortOrder', labelKey: 'admin.column.sortOrder' }
const COL_STARTS_AT: ConfigColumn = { key: 'startsAt', labelKey: 'admin.column.startsAt' }
const COL_ENDS_AT: ConfigColumn = { key: 'endsAt', labelKey: 'admin.column.endsAt' }
const COL_AMOUNT: ConfigColumn = { key: 'amount', labelKey: 'admin.column.amount' }
const COL_REFERRER: ConfigColumn = { key: 'referrerName', labelKey: 'admin.column.referrerName' }
const COL_REFERRED: ConfigColumn = { key: 'referredName', labelKey: 'admin.column.referredName' }
const COL_ORDER_CREDITS: ConfigColumn = { key: 'orderCredits', labelKey: 'admin.column.orderCredits' }
const COL_RECHARGE_CENTS: ConfigColumn = { key: 'rechargeCents', labelKey: 'admin.column.rechargeCents' }
const COL_CODE: ConfigColumn = { key: 'code', labelKey: 'admin.column.code' }
const COL_CODE_SUFFIX: ConfigColumn = { key: 'codeSuffix', labelKey: 'admin.column.codeSuffix' }
const COL_EXPIRES_AT: ConfigColumn = { key: 'expiresAt', labelKey: 'admin.column.expiresAt' }
const COL_SIZE: ConfigColumn = { key: 'size', labelKey: 'admin.column.size' }
const COL_OBJECT_KEY: ConfigColumn = { key: 'objectKey', labelKey: 'admin.column.objectKey' }
const COL_SPEC: ConfigColumn = { key: 'spec', labelKey: 'admin.column.spec' }
const COL_ID: ConfigColumn = { key: 'id', labelKey: 'admin.column.id' }
const COL_RECIPIENT: ConfigColumn = { key: 'recipient', labelKey: 'admin.column.recipient' }
const COL_STAGE: ConfigColumn = { key: 'stage', labelKey: 'admin.column.stage' }
const COL_DURATION: ConfigColumn = { key: 'durationMs', labelKey: 'admin.column.durationMs' }
const COL_SMTP_HOST: ConfigColumn = { key: 'smtpHost', labelKey: 'admin.column.smtpHost' }
const COL_LOCATION: ConfigColumn = { key: 'storageLocation', labelKey: 'admin.column.location' }
const COL_DAY: ConfigColumn = { key: 'day', labelKey: 'admin.column.day' }
const COL_CHECKED: ConfigColumn = { key: 'checked', labelKey: 'admin.column.checked' }
const COL_MISMATCHED: ConfigColumn = { key: 'mismatched', labelKey: 'admin.column.mismatched' }
const COL_PAYMENT_METHODS: ConfigColumn = { key: 'paymentMethods', labelKey: 'admin.column.paymentMethods' }
const COL_VERSION: ConfigColumn = { key: 'version', labelKey: 'admin.column.version' }
const COL_STOCK: ConfigColumn = { key: 'stock', labelKey: 'admin.column.stock' }
const COL_PRICE: ConfigColumn = { key: 'price', labelKey: 'admin.column.price' }

const PAYMENT_SETTINGS_FIELDS: readonly ConfigField[] = [
  { key: 'defaultCurrency', labelKey: 'admin.field.defaultCurrency', kind: 'text', required: true },
  {
    key: 'usdCnyRateMicros',
    labelKey: 'admin.field.usdCnyRateMicros',
    kind: 'number',
    required: true,
    min: 1,
    hintKey: 'admin.field.usdCnyRateMicros.hint',
  },
]

// ── 表单字段定义 ────────────────────────────────────────────────────────────

const SKILL_EDIT_FIELDS: readonly ConfigField[] = [
  { key: 'name', labelKey: 'admin.field.name', kind: 'text', required: true, placeholderKey: 'admin.field.name.placeholder' },
  { key: 'summary', labelKey: 'admin.field.summary', kind: 'textarea', placeholderKey: 'admin.field.summary.placeholder' },
  { key: 'category', labelKey: 'admin.field.category', kind: 'select', options: [] },
  { key: 'instructions', labelKey: 'admin.field.instructions', kind: 'textarea', placeholderKey: 'admin.field.instructions.placeholder' },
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

/**
 * Agent 运行策略字段，对齐 agentgateway 能力包的 `agent.policy` 文档（wire snake_case 键）。
 * 表单 field key 即 wire 键：通用表单按 key 原样读写，不做 camelCase 翻译。
 *
 * 上下界镜像 `backend/capability/agentgateway/api/policy.go` 的常量（注释标出常量名，
 * 改服务端区间时必须同步本表；前端只做即时输入范围提示，服务端 Validate 仍是裁决方）。
 * `max_tokens_per_step` / `context_window` 是平台上限与未声明模型兜底值；旧 `defaultSkills`
 * 等占位字段已移除，默认技能改由 `/admin/skill-curation` 的「Agent 默认技能」页维护，
 * 链接经声明式 `hintLink` 由 ConfigForm 通用渲染。
 * `max_read_calls_per_run` 是单次运行的文件读取调用预算（`skill.file.read`），默认 20；
 * 旧 7 字段行缺该键时按 `allowEmpty` 留空显示，保存时不下发该键，由后端回落默认 20。
 */
const AGENT_FIELDS: readonly ConfigField[] = [
  {
    key: 'max_steps_per_turn',
    labelKey: 'admin.field.agent.maxStepsPerTurn',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxStepsPerTurn
    max: 100, // agentgatewayapi.MaxMaxStepsPerTurn
    hintKey: 'admin.field.agent.maxStepsPerTurn.hint',
    allowEmpty: true,
  },
  {
    key: 'max_tool_calls_per_step',
    labelKey: 'admin.field.agent.maxToolCallsPerStep',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxToolCallsPerStep
    max: 64, // agentgatewayapi.MaxMaxToolCallsPerStep
    hintKey: 'admin.field.agent.maxToolCallsPerStep.hint',
    allowEmpty: true,
  },
  {
    key: 'max_queue_per_session',
    labelKey: 'admin.field.agent.maxQueuePerSession',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxQueuePerSession
    max: 100, // agentgatewayapi.MaxMaxQueuePerSession
    hintKey: 'admin.field.agent.maxQueuePerSession.hint',
    allowEmpty: true,
  },
  {
    key: 'max_queue_per_user',
    labelKey: 'admin.field.agent.maxQueuePerUser',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxQueuePerUser
    max: 200, // agentgatewayapi.MaxMaxQueuePerUser
    hintKey: 'admin.field.agent.maxQueuePerUser.hint',
    allowEmpty: true,
  },
  {
    key: 'max_tokens_per_step',
    labelKey: 'admin.field.agent.maxTokensPerStep',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxTokensPerStep
    max: 131072, // agentgatewayapi.MaxMaxTokensPerStep
    hintKey: 'admin.field.agent.maxTokensPerStep.hint',
    allowEmpty: true,
  },
  {
    key: 'max_cost_microcredits',
    labelKey: 'admin.field.agent.maxCostMicrocredits',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxCostMicrocredits
    max: 1000000000, // agentgatewayapi.MaxMaxCostMicrocredits
    hintKey: 'admin.field.agent.maxCostMicrocredits.hint',
    allowEmpty: true,
  },
  {
    key: 'context_window',
    labelKey: 'admin.field.agent.contextWindow',
    kind: 'number',
    min: 1, // agentgatewayapi.MinContextWindow
    max: 4194304, // agentgatewayapi.MaxContextWindow
    hintKey: 'admin.field.agent.contextWindow.hint',
    allowEmpty: true,
    hintLink: { to: '/admin/skill-curation?tab=defaults', labelKey: 'admin.field.agent.contextWindow.link' },
  },
  {
    key: 'max_read_calls_per_run',
    labelKey: 'admin.field.agent.maxReadCallsPerRun',
    kind: 'number',
    min: 1, // agentgatewayapi.MinMaxReadCallsPerRun
    max: 200, // agentgatewayapi.MaxMaxReadCallsPerRun
    hintKey: 'admin.field.agent.maxReadCallsPerRun.hint',
    allowEmpty: true,
  },
]

/**
 * 访问设置字段，对齐 policysettings 键目录：
 * - 标量键：`sms_email_registration` / `require_email_on_register` /
 *   `verification_code_enabled` / `login_mode` / `agreement_title` /
 *   `agreement_content` / `linuxdo_enabled` / `email_domain_whitelist`；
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
  { key: 'allowedDomains', labelKey: 'admin.field.allowedDomains', kind: 'text', policyKey: 'email_domain_whitelist' },
]

const EMAIL_FIELDS: readonly ConfigField[] = [
  { key: 'enabled', labelKey: 'admin.field.mailEnabled', kind: 'switch' },
  { key: 'host', labelKey: 'admin.field.smtpHost', kind: 'text', required: true, placeholderKey: 'admin.field.smtpHost.placeholder' },
  { key: 'port', labelKey: 'admin.field.smtpPort', kind: 'number', min: 1, max: 65535 },
  { key: 'username', labelKey: 'admin.field.smtpUser', kind: 'text', placeholderKey: 'admin.field.smtpUser.placeholder' },
  { key: 'password', labelKey: 'admin.field.smtpPassword', kind: 'text', placeholderKey: 'admin.field.smtpPassword.placeholder' },
  {
    key: 'encryption',
    labelKey: 'admin.field.mailEncryption',
    kind: 'select',
    options: [
      { value: 'none', labelKey: 'admin.mail.encryption.none' },
      { value: 'starttls', labelKey: 'admin.mail.encryption.starttls' },
      { value: 'tls', labelKey: 'admin.mail.encryption.tls' },
    ],
  },
  { key: 'fromEmail', labelKey: 'admin.field.sender', kind: 'text', placeholderKey: 'admin.field.sender.placeholder' },
  { key: 'fromName', labelKey: 'admin.field.mailFromName', kind: 'text', placeholderKey: 'admin.field.mailFromName.placeholder' },
]

/**
 * 用户自带 S3 开关：`allow_user_s3` 是独立的 bool 内置键，与 `storage.system` 对象
 * 形状分开；凭证仍只走环境变量，不在此表单录入。
 */
const STORAGE_ACCESS_FIELDS: readonly ConfigField[] = [
  { key: 'allowUserS3', labelKey: 'admin.field.allowUserS3', kind: 'switch' },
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
 * 推广返佣设置，对齐 affiliate 注册在 policysettings 的三个键：
 * `affiliate.enabled`（bool）、`affiliate.mode`（all | assigned）、`affiliate.rate_bps`（0–5000）。
 * 适配器逐键 CAS 搬运；模式与上限校验由后端 KeySpec 裁决。
 */
const REFERRAL_SETTINGS_FIELDS: readonly ConfigField[] = [
  {
    key: 'affiliateEnabled',
    labelKey: 'admin.field.affiliateEnabled',
    kind: 'switch',
    hintKey: 'admin.field.affiliateEnabled.hint',
  },
  {
    key: 'affiliateMode',
    labelKey: 'admin.field.affiliateMode',
    kind: 'select',
    options: [
      { value: 'all', labelKey: 'admin.field.affiliateMode.all' },
      { value: 'assigned', labelKey: 'admin.field.affiliateMode.assigned' },
    ],
  },
  {
    key: 'affiliateRateBps',
    labelKey: 'admin.field.affiliateRateBps',
    kind: 'number',
    min: 0,
    max: 5000,
    hintKey: 'admin.field.affiliateRateBps.hint',
  },
]

const ARK_FIELDS: readonly ConfigField[] = [
  { key: 'group', labelKey: 'admin.field.group', kind: 'text', placeholderKey: 'admin.field.group.placeholder' },
  { key: 'session', labelKey: 'admin.field.session', kind: 'text', placeholderKey: 'admin.field.session.placeholder' },
  { key: 'reviewEnabled', labelKey: 'admin.field.reviewEnabled', kind: 'switch' },
  { key: 'grantEnabled', labelKey: 'admin.field.grantEnabled', kind: 'switch' },
]

// 系统性能没有配置字段：observability 能力包只提供只读快照（无写端点、无缓存清理端点）。

// ── 配置对象注册表 ──────────────────────────────────────────────────────────

export const ADMIN_CONFIGS: readonly AdminConfig[] = [
  // ── H 分析看板 ────────────────────────────────────────────────────────────
  {
    id: 'overview',
    group: 'H',
    route: '/admin',
    titleKey: 'admin.config.overview.title',
    descriptionKey: 'admin.config.overview.description',
    kind: 'overview',
    port: 'getAnalyticsOverview',
  },
  {
    id: 'logs',
    group: 'H',
    route: '/admin/logs',
    titleKey: 'admin.config.logs.title',
    descriptionKey: 'admin.config.logs.description',
    kind: 'logs',
    port: 'listAnalyticsLogs',
    columns: [COL_TIME, COL_MODEL, COL_USER, COL_CHANNEL, COL_KIND, COL_STATUS],
  },

  // ── A 用户 / 权限 ─────────────────────────────────────────────────────────
  {
    id: 'users',
    group: 'A',
    route: '/admin/users',
    titleKey: 'admin.config.users.title',
    descriptionKey: 'admin.config.users.description',
    kind: 'list',
    port: 'listUsers',
    columns: [COL_NAME, COL_ROLE, COL_STATUS, COL_GROUP, COL_TIME],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', disabled: false },
      { key: 'disable', labelKey: 'admin.action.disable', variant: 'danger', disabled: false },
      { key: 'bulkDisable', labelKey: 'admin.action.bulkDisable', variant: 'ghost', disabled: false },
    ],
  },
  {
    id: 'user-groups',
    group: 'A',
    route: '/admin/user-groups',
    titleKey: 'admin.config.user-groups.title',
    descriptionKey: 'admin.config.user-groups.description',
    kind: 'list',
    port: 'listUserGroups',
    columns: [COL_NAME, COL_RATE, COL_IS_DEFAULT, COL_OVERRIDES, COL_USERS, COL_CHANNELS],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createUserGroup' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editUserGroup' },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteUserGroup' },
    ],
  },
  {
    id: 'login-logs',
    group: 'A',
    route: '/admin/login-logs',
    titleKey: 'admin.config.login-logs.title',
    descriptionKey: 'admin.config.login-logs.description',
    kind: 'list',
    port: 'listLoginLogs',
    columns: [COL_USER, COL_STATUS, COL_DEVICE, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'actorUserId',
        labelKey: 'admin.column.user',
        kind: 'text',
        paramKey: 'actorUserId',
        placeholderKey: 'admin.users.searchPlaceholder',
      },
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.users.searchPlaceholder',
      },
      {
        key: 'ip',
        labelKey: 'admin.column.ip',
        kind: 'text',
        paramKey: 'ip',
        placeholderKey: 'admin.column.ip',
      },
    ],
  },
  {
    id: 'email-logs',
    group: 'A',
    route: '/admin/email-logs',
    titleKey: 'admin.config.email-logs.title',
    descriptionKey: 'admin.config.email-logs.description',
    kind: 'list',
    port: 'listEmailLogs',
    columns: [
      COL_RECIPIENT,
      COL_KIND,
      COL_STATUS,
      COL_STAGE,
      COL_DURATION,
      COL_SMTP_HOST,
      COL_TIME,
    ],
  },
  {
    id: 'feedbacks',
    group: 'A',
    route: '/admin/feedbacks',
    titleKey: 'admin.config.feedbacks.title',
    descriptionKey: 'admin.config.feedbacks.description',
    // 反馈收件箱（feedback 能力包）：管理端分页读 + 行内处置（改状态 / 写备注），独立面板承载；
    // 筛选词表与列由面板与能力包投影派生，注册表只声明页面形态与取数端口。
    kind: 'feedback-inbox',
    port: 'listFeedbacks',
  },

  // ── B 渠道 / 模型 ──────────────────────────────────────────────────────────
  {
    id: 'channels',
    group: 'B',
    route: '/admin/channels',
    titleKey: 'admin.config.channels.title',
    descriptionKey: 'admin.config.channels.description',
    kind: 'list',
    port: 'listChannels',
    columns: [COL_NAME, COL_PROTOCOL, COL_STATUS, COL_TIME],
    rowActions: [
      { key: 'moveUp', labelKey: 'admin.action.moveUp', variant: 'ghost', intent: 'reorderChannelUp' },
      { key: 'moveDown', labelKey: 'admin.action.moveDown', variant: 'ghost', intent: 'reorderChannelDown' },
      { key: 'fetchUpstream', labelKey: 'admin.action.fetchUpstream', variant: 'outline', intent: 'fetchUpstream' },
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editChannel' },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteChannel' },
    ],
    // 新建 / 编辑 / 删除已接通；配置文件导入 / 导出已接通（导出 JSON、导入兼容格式）。
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createChannel' },
      { key: 'export', labelKey: 'admin.action.export', variant: 'ghost', intent: 'exportChannelsConfig' },
      { key: 'import', labelKey: 'admin.action.import', variant: 'ghost', intent: 'importChannelsConfig' },
    ],
  },
  {
    id: 'models',
    group: 'B',
    route: '/admin/models',
    titleKey: 'admin.config.models.title',
    descriptionKey: 'admin.config.models.description',
    kind: 'list',
    port: 'listModels',
    columns: [COL_NAME, COL_MODEL_SCOPE, COL_STATUS, COL_TIME],
    rowActions: [
      { key: 'moveUp', labelKey: 'admin.action.moveUp', variant: 'ghost', intent: 'reorderChannelUp' },
      { key: 'moveDown', labelKey: 'admin.action.moveDown', variant: 'ghost', intent: 'reorderChannelDown' },
      { key: 'toggle', labelKey: 'admin.action.enable', variant: 'outline', intent: 'toggleChannelModel' },
      { key: 'probe', labelKey: 'admin.action.probe', variant: 'ghost', intent: 'probeChannelModel' },
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editChannelModel' },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteChannelModel' },
    ],
    actions: [{ key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createChannelModel' }],
  },
  {
    id: 'logical-models',
    group: 'B',
    route: '/admin/logical-models',
    titleKey: 'admin.config.logical-models.title',
    descriptionKey: 'admin.config.logical-models.description',
    // 逻辑模型目录由 LogicalModelsPane 专有面板承载：模型 / 修订 / 供应线路 / 价格 SKU
    // 都在面板内的编辑器闭环完成，注册表只保留页面形态与目录读端口，不重复声明被面板覆盖的通用动作。
    kind: 'list',
    port: 'listLogicalModels',
    columns: [
      COL_NAME,
      COL_CODE,
      { key: 'capability', labelKey: 'admin.column.capability' },
      COL_STATUS,
      COL_TIME,
    ],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createLogicalModel' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editLogicalModel' },
      { key: 'archive', labelKey: 'admin.common.delete', variant: 'danger', intent: 'archiveLogicalModel' },
    ],
  },

  {
    id: 'provider-catalog',
    group: 'B',
    route: '/admin/provider-catalog',
    titleKey: 'admin.config.provider-catalog.title',
    descriptionKey: 'admin.config.provider-catalog.description',
    // 服务商目录向导（providercatalog 能力包）：三步 pick / connect / pricing 由专有面板承载；
    // 目录读 / 校验 / 安装由该面板自身的 hook 经 ProviderCatalogPorts 调用，壳层不重复取数。
    // port 指向渠道列表读轴：安装完成后由 onReload 真实刷新渠道列表，再回到向导合适状态。
    kind: 'provider-catalog',
    port: 'listChannels',
  },
  {
    id: 'model-defaults',
    group: 'B',
    route: '/admin/model-defaults',
    titleKey: 'admin.config.model-defaults.title',
    descriptionKey: 'admin.config.model-defaults.description',
    // 系统默认模型（logicalmodel 能力包）：`/admin/model-defaults` 的 system 作用域读 / 按槽位 CAS 写，
    // 独立面板承载槽位表单；槽位轴与模型候选由能力包投影派生，注册表只声明页面形态与取数端口。
    kind: 'model-defaults',
    port: 'getModelDefaults',
  },

  // ── C 支付 / 额度 ─────────────────────────────────────────────────────────
  {
    id: 'payments',
    group: 'C',
    route: '/admin/payments',
    titleKey: 'admin.config.payments.title',
    descriptionKey: 'admin.config.payments.description',
    kind: 'list',
    // 订单读轴、三条导出与查单 / 关单 / 退款写面均已接通 payment 能力包，不再声明缺口。
    port: 'listPayments',
    columns: [COL_ORDER, COL_USER, COL_AMOUNT, COL_STATUS, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.logs.filter.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.logs.filter.keywordPlaceholder',
      },
    ],
    rowActions: [
      { key: 'queryOrder', labelKey: 'admin.action.queryOrder', variant: 'outline', intent: 'queryPaymentOrder' },
      { key: 'closeOrder', labelKey: 'admin.action.closeOrder', variant: 'danger', intent: 'closePaymentOrder' },
      {
        key: 'refundOrder',
        labelKey: 'admin.action.refund',
        variant: 'danger',
        intent: 'refundPaymentOrder',
        // 仅可退款状态展示退款：已支付可发起、退款中可重试、已退款幂等回放；pending/closed/failed 不可退款。
        showWhenStatus: ['paid', 'refunding', 'refunded'],
      },
    ],
    actions: [
      {
        key: 'exportOrders',
        labelKey: 'admin.action.exportOrders',
        variant: 'outline',
        intent: 'exportPaymentOrders',
      },
    ],
  },
  {
    id: 'payment-reconciliations',
    group: 'C',
    route: '/admin/payment-reconciliations',
    titleKey: 'admin.config.payment-reconciliations.title',
    descriptionKey: 'admin.config.payment-reconciliations.description',
    kind: 'list',
    // 批次读轴 / 明细抽屉 / 导出与手动对账写面均已接通，不再声明缺口。
    port: 'listPaymentReconciliations',
    columns: [COL_DAY, COL_CHECKED, COL_MISMATCHED, COL_STATUS, COL_TIME],
    actions: [
      {
        key: 'runReconciliation',
        labelKey: 'admin.action.runReconciliation',
        variant: 'default',
        intent: 'runPaymentReconciliation',
      },
      {
        key: 'exportRuns',
        labelKey: 'admin.action.exportRuns',
        variant: 'outline',
        intent: 'exportPaymentRuns',
      },
    ],
    detail: {
      port: 'listPaymentReconciliationItems',
      titleKey: 'admin.reconciliation.detail.title',
      rowIdKey: 'id',
      columns: [
        COL_ORDER,
        COL_KIND,
        COL_ID,
        COL_TIME,
        { key: 'memo', labelKey: 'admin.column.memo' },
      ],
    },
  },
  {
    id: 'payment-channels',
    group: 'C',
    route: '/admin/payment-channels',
    titleKey: 'admin.config.payment-channels.title',
    descriptionKey: 'admin.config.payment-channels.description',
    kind: 'list',
    // 渠道目录（字段声明 / 支付方式 / 能力 / 过期策略）与脱敏配置全由后端 manifest 派生。
    port: 'listPaymentChannelConfigs',
    columns: [COL_CHANNEL, COL_STATUS, COL_PAYMENT_METHODS, COL_VERSION, COL_TIME],
    actions: [
      {
        key: 'refreshCatalog',
        labelKey: 'admin.action.refreshPaymentChannelCatalog',
        variant: 'ghost',
        intent: 'refreshPaymentChannelCatalog',
      },
    ],
    rowActions: [
      {
        key: 'configure',
        labelKey: 'admin.action.configurePaymentChannel',
        variant: 'outline',
        intent: 'editPaymentChannelConfig',
      },
      {
        key: 'enable',
        labelKey: 'admin.action.enable',
        variant: 'outline',
        intent: 'enablePaymentChannel',
      },
      {
        key: 'probe',
        labelKey: 'admin.action.probe',
        variant: 'ghost',
        intent: 'probePaymentChannel',
      },
    ],
  },
  {
    id: 'payment-products',
    group: 'C',
    route: '/admin/payment-products',
    titleKey: 'admin.config.payment-products.title',
    descriptionKey: 'admin.config.payment-products.description',
    kind: 'list',
    // 商品目录读面已接通（GET /payment/admin/products，分页 + active / keyword 筛选）；
    // 后端 Product 无 CreatedAt / UpdatedAt，故不声明时间列，改列价格 / 库存 / 上下架状态。
    // 写面（新建 / 更新 / 启停）按后端既有路由保持可用。
    port: 'listPaymentProducts',
    columns: [COL_NAME, COL_KIND, COL_PRICE, COL_STOCK, COL_STATUS],
    actions: [
      {
        key: 'new',
        labelKey: 'admin.action.createPaymentProduct',
        variant: 'default',
        intent: 'createPaymentProduct',
      },
    ],
    rowActions: [
      {
        key: 'edit',
        labelKey: 'admin.common.edit',
        variant: 'outline',
        intent: 'updatePaymentProduct',
      },
      {
        key: 'activate',
        labelKey: 'admin.action.activate',
        variant: 'outline',
        intent: 'activatePaymentProduct',
      },
    ],
  },
  {
    id: 'payment-settings',
    group: 'C',
    route: '/admin/payment-settings',
    titleKey: 'admin.config.payment-settings.title',
    descriptionKey: 'admin.config.payment-settings.description',
    kind: 'form',
    port: 'getPaymentSettings',
    fields: PAYMENT_SETTINGS_FIELDS,
    actions: [
      {
        key: 'save',
        labelKey: 'admin.action.updatePaymentSettings',
        variant: 'default',
        intent: 'updatePaymentSettings',
      },
    ],
  },
  {
    id: 'credit-operations',
    group: 'C',
    route: '/admin/credit-operations',
    titleKey: 'admin.config.credit-operations.title',
    descriptionKey: 'admin.config.credit-operations.description',
    kind: 'list',
    // 订单读轴：行内结算 / 退款作用于账单订单；跨用户流水读轴 listCreditOperations 仍保留。
    port: 'listBillingOrders',
    columns: [COL_ORDER, COL_USER, COL_KIND, COL_MODEL, COL_AMOUNT, COL_STATUS, COL_TIME],
    rowActions: [
      { key: 'settle', labelKey: 'admin.action.settle', variant: 'outline', intent: 'resolveBillingOrder' },
      { key: 'refund', labelKey: 'admin.action.refund', variant: 'danger', intent: 'resolveBillingOrder' },
    ],
    actions: [
      { key: 'bulkResolve', labelKey: 'admin.action.bulkResolve', variant: 'outline', intent: 'resolveBillingOrdersBatch' },
      { key: 'grant', labelKey: 'admin.action.adjustCredit', variant: 'default', intent: 'grantCredits' },
    ],
  },
  {
    id: 'redemption-codes',
    group: 'C',
    route: '/admin/redemption-codes',
    titleKey: 'admin.config.redemption-codes.title',
    descriptionKey: 'admin.config.redemption-codes.description',
    kind: 'list',
    port: 'listRedemptionCodes',
    columns: [COL_CODE, COL_AMOUNT, COL_STATUS, COL_EXPIRES_AT, COL_TIME],
    actions: [
      { key: 'batch', labelKey: 'admin.action.newBatch', variant: 'default', intent: 'createRedeemBatch' },
    ],
    rowActions: [
      { key: 'disable', labelKey: 'admin.action.disable', variant: 'danger', intent: 'disableRedemptionBatch' },
    ],
    detail: {
      port: 'listRedeemCodes',
      titleKey: 'admin.redeem.detail.title',
      rowIdKey: 'code',
      columns: [
        COL_CODE_SUFFIX,
        COL_AMOUNT,
        COL_STATUS,
        { key: 'redeemedBy', labelKey: 'admin.column.redeemedBy' },
        COL_EXPIRES_AT,
        COL_TIME,
      ],
    },
  },
  {
    id: 'referral',
    group: 'C',
    route: '/admin/referral',
    titleKey: 'admin.config.referral.title',
    descriptionKey: 'admin.config.referral.description',
    kind: 'list',
    port: 'listAffiliateCommissions',
    columns: [COL_REFERRER, COL_REFERRED, COL_ORDER_CREDITS, COL_RATE, COL_AMOUNT, COL_RECHARGE_CENTS, COL_TIME],
  },

  // ── D 技能 / 扩展 ─────────────────────────────────────────────────────────
  {
    id: 'workbench-tools',
    group: 'D',
    route: '/admin/workbench-tools',
    titleKey: 'admin.config.workbench-tools.title',
    descriptionKey: 'admin.config.workbench-tools.description',
    kind: 'list',
    // 管理员全量工具目录（含 disabled）经 workbench 能力包 `/api/workbench/admin/tools` 接通。
    port: 'listWorkbenchTools',
    columns: [COL_NAME, COL_KIND, COL_STATUS],
  },
  {
    id: 'skills',
    group: 'D',
    route: '/admin/skills',
    titleKey: 'admin.config.skills.title',
    descriptionKey: 'admin.config.skills.description',
    kind: 'list',
    port: 'listSkills',
    columns: [COL_NAME, COL_KIND, COL_STATUS, COL_TIME],
  },
  {
    id: 'skill-edit',
    group: 'D',
    route: '/admin/skills/:skillId/edit',
    titleKey: 'admin.config.skill-edit.title',
    descriptionKey: 'admin.config.skill-edit.description',
    kind: 'form',
    port: 'getAdminSkill',
    fields: SKILL_EDIT_FIELDS,
    actions: [
      { key: 'save', labelKey: 'admin.common.save', variant: 'default' },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger' },
    ],
  },
  {
    id: 'skill-curation',
    group: 'D',
    route: '/admin/skill-curation',
    titleKey: 'admin.config.skill-curation.title',
    descriptionKey: 'admin.config.skill-curation.description',
    kind: 'list',
    port: 'listSkillCategories',
    columns: [COL_NAME, COL_KIND, COL_DESC],
  },

  // ── F 系统设置 ────────────────────────────────────────────────────────────
  {
    id: 'appearance',
    group: 'F',
    route: '/admin/settings/appearance',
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
    route: '/admin/settings/drawing-engine',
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
    route: '/admin/settings/features',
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
    route: '/admin/settings/agent',
    titleKey: 'admin.config.agent.title',
    descriptionKey: 'admin.config.agent.description',
    kind: 'form',
    // agent 运行预算（agentgateway 能力包）：agent.policy 文档 8 字段（含单次运行文件读取调用预算），
    // 通用表单按 wire 键透传读写；缺省字段留空，由后端回落默认。
    port: 'getPolicySetting',
    policyKey: 'agent.policy',
    fields: AGENT_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'access',
    group: 'F',
    route: '/admin/settings/access',
    titleKey: 'admin.config.access.title',
    descriptionKey: 'admin.config.access.description',
    kind: 'form',
    port: 'getPolicySetting',
    fields: ACCESS_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'email',
    group: 'F',
    route: '/admin/settings/email',
    titleKey: 'admin.config.email.title',
    descriptionKey: 'admin.config.email.description',
    kind: 'form',
    port: 'getEmailConfig',
    fields: EMAIL_FIELDS,
    actions: [
      { key: 'save', labelKey: 'admin.common.save', variant: 'default' },
      { key: 'test', labelKey: 'admin.action.testMail', variant: 'outline', intent: 'sendTestEmail' },
    ],
  },
  {
    id: 'storage',
    group: 'F',
    route: '/admin/settings/storage',
    titleKey: 'admin.config.storage.title',
    descriptionKey: 'admin.config.storage.description',
    // 平台存储配置（后端 B9b）：masked 读 / CAS 保存 / 草稿自检，独立面板承载专用表单。
    kind: 'platform-storage',
    port: 'getPlatformStorageConfig',
  },
  {
    id: 'storage-quota',
    group: 'F',
    route: '/admin/settings/storage-quota',
    titleKey: 'admin.config.storage-quota.title',
    descriptionKey: 'admin.config.storage-quota.description',
    // 存储配额策略（storagequota 能力包）：策略文档读取 / CAS 保存 / 恢复默认，独立面板承载专用表单。
    kind: 'storage-quota-policy',
    port: 'getStorageQuotaPolicy',
  },
  {
    id: 'task-policy',
    group: 'F',
    route: '/admin/settings/task-policy',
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
    route: '/admin/settings/identity-policy',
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
    route: '/admin/settings/assets-policy',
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
    route: '/admin/settings/storage-access',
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
    route: '/admin/settings/ark-private-assets',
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
    route: '/admin/settings/response-interception',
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
    route: '/admin/settings/billing-auto-refund',
    titleKey: 'admin.config.billing-auto-refund.title',
    descriptionKey: 'admin.config.billing-auto-refund.description',
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'auto_refund_enabled',
    fields: AUTO_REFUND_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'referral-settings',
    group: 'F',
    route: '/admin/settings/referral',
    titleKey: 'admin.config.referral-settings.title',
    descriptionKey: 'admin.config.referral-settings.description',
    kind: 'form',
    // 多键投影（affiliate.enabled / affiliate.mode / affiliate.rate_bps）；scope 由适配器按 id 分派。
    port: 'getPolicySetting',
    fields: REFERRAL_SETTINGS_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
  },
  {
    id: 'affiliate-policy',
    group: 'C',
    route: '/admin/settings/affiliate-policy',
    titleKey: 'admin.config.affiliate-policy.title',
    descriptionKey: 'admin.config.affiliate-policy.description',
    // 赠送策略（affiliate 能力包）：注册 / 签到赠送额度编辑、CAS 保存与恢复默认，独立面板承载；
    // 策略键与校验由能力包合同自持，注册表只声明页面形态与取数端口。
    kind: 'affiliate-policy',
    port: 'getAffiliateBonusPolicy',
  },
  {
    id: 'system-performance',
    group: 'F',
    route: '/admin/settings/system-performance',
    titleKey: 'admin.config.system-performance.title',
    descriptionKey: 'admin.config.system-performance.description',
    // 系统性能（observability 能力包）：只读快照（进程 / 装配摘要 / 数据库连接池 / Redis），
    // 独立面板承载；后端没有写端点与缓存清理端点，故不声明字段与动作。
    kind: 'system-performance',
    port: 'getSystemPerformance',
  },

  // ── G 公告 / 资源 / 记忆 ──────────────────────────────────────────────────
  {
    id: 'announcements',
    group: 'G',
    route: '/admin/announcements',
    titleKey: 'admin.config.announcements.title',
    descriptionKey: 'admin.config.announcements.description',
    kind: 'list',
    port: 'listAnnouncements',
    columns: [COL_TITLE, COL_STATUS, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.logs.filter.keywordPlaceholder',
      },
      {
        key: 'status',
        labelKey: 'admin.column.status',
        kind: 'select',
        paramKey: 'status',
        options: [
          { value: 'active', labelKey: 'admin.status.active' },
          { value: 'closed', labelKey: 'admin.status.closed' },
        ],
      },
    ],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createAnnouncement' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editAnnouncement' },
      {
        key: 'close',
        labelKey: 'admin.common.close',
        variant: 'outline',
        intent: 'closeAnnouncement',
        hideWhenStatus: 'closed',
      },
    ],
  },
  {
    id: 'banner-announcements',
    group: 'G',
    route: '/admin/banner-announcements',
    titleKey: 'admin.config.banner-announcements.title',
    descriptionKey: 'admin.config.banner-announcements.description',
    kind: 'list',
    port: 'listBannerAnnouncements',
    columns: [COL_NOTICE_TYPE, COL_TITLE, COL_LINK, COL_SORT_ORDER, COL_STARTS_AT, COL_ENDS_AT, COL_STATUS, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.logs.filter.keywordPlaceholder',
      },
      {
        key: 'status',
        labelKey: 'admin.column.status',
        kind: 'select',
        paramKey: 'status',
        options: [
          { value: 'active', labelKey: 'admin.status.active' },
          { value: 'inactive', labelKey: 'admin.status.inactive' },
        ],
      },
    ],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createBanner' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editBanner' },
      {
        key: 'delete',
        labelKey: 'admin.common.delete',
        variant: 'danger',
        intent: 'deleteBanner',
      },
    ],
  },
  {
    id: 'agent-lessons',
    group: 'G',
    route: '/admin/agent-lessons',
    titleKey: 'admin.config.agent-lessons.title',
    descriptionKey: 'admin.config.agent-lessons.description',
    kind: 'list',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'listAgentLessons',
    columns: [COL_USER, COL_TITLE, COL_TIME],
  },
  {
    id: 'resources',
    group: 'G',
    route: '/admin/resources',
    titleKey: 'admin.config.resources.title',
    descriptionKey: 'admin.config.resources.description',
    kind: 'list',
    port: 'listStorageResources',
    // 列键与端口投影出的 AdminRow 键一一对应（id / objectKey / user / kind / spec 派生 / status /
    // provider / bucket / mimeType / storageLocation / size / time）。
    columns: [
      COL_ID,
      COL_OBJECT_KEY,
      COL_USER,
      COL_KIND,
      COL_SPEC,
      COL_STATUS,
      { key: 'provider', labelKey: 'admin.column.provider' },
      { key: 'bucket', labelKey: 'admin.column.bucket' },
      { key: 'mimeType', labelKey: 'admin.column.mimeType' },
      COL_LOCATION,
      COL_SIZE,
      COL_TIME,
    ],
    // 端口已接 `deleteStorageResources`；行选择 / 全选 / 半选 / 二次确认与
    // deleted / failed / referenced 仲裁摘要在 `storage-resources-panel` 内完成，
    // 动作 intent 供声明驱动动作框架识别；未选择时按钮保持禁用，不造假删除链路。
    actions: [
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteStorageResources' },
    ],
  },
  {
    id: 'user-storage',
    group: 'G',
    route: '/admin/user-storage',
    titleKey: 'admin.config.user-storage.title',
    descriptionKey: 'admin.config.user-storage.description',
    kind: 'list',
    port: 'getUserStorageOverview',
    // 面板独立挂载：按用户 ID 查用量 / 额度账本，发放与撤销在 `user-storage-panel` 内完成；
    // 行选择 / 二次确认 / 分类化失败均收敛在面板与 hook，不在这里声明通用列表列。
  },
]

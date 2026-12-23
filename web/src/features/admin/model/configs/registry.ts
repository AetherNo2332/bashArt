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
const COL_CURRENCY: ConfigColumn = { key: 'currency', labelKey: 'admin.column.currency' }
const COL_DEVICE: ConfigColumn = { key: 'device', labelKey: 'admin.column.device' }
const COL_PROTOCOL: ConfigColumn = { key: 'protocol', labelKey: 'admin.column.protocol' }
const COL_CHANNEL: ConfigColumn = { key: 'channel', labelKey: 'admin.column.channel' }
const COL_MODEL_SCOPE: ConfigColumn = { key: 'scope', labelKey: 'admin.column.scope' }
const COL_ORDER: ConfigColumn = { key: 'order', labelKey: 'admin.column.order' }
const COL_AMOUNT: ConfigColumn = { key: 'amount', labelKey: 'admin.column.amount' }
const COL_CODE: ConfigColumn = { key: 'code', labelKey: 'admin.column.code' }
const COL_CODE_SUFFIX: ConfigColumn = { key: 'codeSuffix', labelKey: 'admin.column.codeSuffix' }
const COL_EXPIRES_AT: ConfigColumn = { key: 'expiresAt', labelKey: 'admin.column.expiresAt' }
const COL_SIZE: ConfigColumn = { key: 'size', labelKey: 'admin.column.size' }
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

const ECOMMERCE_AGENT_FIELDS: readonly ConfigField[] = [
  { key: 'stageModel', labelKey: 'admin.field.stageModel', kind: 'select', options: [] },
  { key: 'checklist', labelKey: 'admin.field.checklist', kind: 'textarea', placeholderKey: 'admin.field.checklist.placeholder' },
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

const RUNTIME_POLICY_FIELDS: readonly ConfigField[] = [
  {
    key: 'upstreamRequestTimeoutSeconds',
    policyKey: 'request.upstream_request_timeout_seconds',
    labelKey: 'admin.field.runtimePolicy.upstreamRequestTimeoutSeconds',
    hintKey: 'admin.field.runtimePolicy.upstreamRequestTimeoutSeconds.hint',
    kind: 'number',
    min: 10,
    max: 600,
  },
  {
    key: 'requestMaxErrorBodyKB',
    policyKey: 'request.max_error_body_kb',
    labelKey: 'admin.field.runtimePolicy.requestMaxErrorBodyKB',
    hintKey: 'admin.field.runtimePolicy.requestMaxErrorBodyKB.hint',
    kind: 'number',
    min: 4,
    max: 1024,
  },
  {
    key: 'taskExecutionTimeoutSeconds',
    policyKey: 'task.execution_timeout_seconds',
    labelKey: 'admin.field.runtimePolicy.taskExecutionTimeoutSeconds',
    hintKey: 'admin.field.runtimePolicy.taskExecutionTimeoutSeconds.hint',
    kind: 'number',
    min: 10,
    max: 3600,
  },
  {
    key: 'taskMaxConcurrency',
    policyKey: 'task.max_concurrency',
    labelKey: 'admin.field.runtimePolicy.taskMaxConcurrency',
    hintKey: 'admin.field.runtimePolicy.taskMaxConcurrency.hint',
    kind: 'number',
    min: 1,
    max: 999,
  },
  {
    key: 'agentMaxStepsPerTurn',
    policyKey: 'task.agent_max_steps_per_turn',
    labelKey: 'admin.field.runtimePolicy.agentMaxStepsPerTurn',
    hintKey: 'admin.field.runtimePolicy.agentMaxStepsPerTurn.hint',
    kind: 'number',
    min: 1,
    max: 100,
  },
  {
    key: 'agentMaxToolCallsPerStep',
    policyKey: 'task.agent_max_tool_calls_per_step',
    labelKey: 'admin.field.runtimePolicy.agentMaxToolCallsPerStep',
    hintKey: 'admin.field.runtimePolicy.agentMaxToolCallsPerStep.hint',
    kind: 'number',
    min: 1,
    max: 64,
  },
  {
    key: 'agentMaxQueuePerSession',
    policyKey: 'task.agent_max_queue_per_session',
    labelKey: 'admin.field.runtimePolicy.agentMaxQueuePerSession',
    hintKey: 'admin.field.runtimePolicy.agentMaxQueuePerSession.hint',
    kind: 'number',
    min: 1,
    max: 100,
  },
  {
    key: 'agentMaxQueuePerUser',
    policyKey: 'task.agent_max_queue_per_user',
    labelKey: 'admin.field.runtimePolicy.agentMaxQueuePerUser',
    hintKey: 'admin.field.runtimePolicy.agentMaxQueuePerUser.hint',
    kind: 'number',
    min: 1,
    max: 200,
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

const AGENT_FIELDS: readonly ConfigField[] = [
  { key: 'slotCount', labelKey: 'admin.field.slotCount', kind: 'number', min: 0, max: 64 },
  { key: 'residentEnabled', labelKey: 'admin.field.residentEnabled', kind: 'switch' },
  { key: 'canvasLimit', labelKey: 'admin.field.canvasLimit', kind: 'number', min: 1, max: 1000 },
  { key: 'dynamicSubagents', labelKey: 'admin.field.dynamicSubagents', kind: 'switch' },
  { key: 'webSearch', labelKey: 'admin.field.webSearch', kind: 'switch' },
  { key: 'defaultSkills', labelKey: 'admin.field.defaultSkills', kind: 'text', placeholderKey: 'admin.field.defaultSkills.placeholder' },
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

const INTERCEPTION_FIELDS: readonly ConfigField[] = [
  { key: 'interceptEnabled', labelKey: 'admin.field.interceptEnabled', kind: 'switch' },
  { key: 'rules', labelKey: 'admin.field.rules', kind: 'json', placeholderKey: 'admin.field.rules.placeholder' },
]

const SYSTEM_UPDATE_FIELDS: readonly ConfigField[] = [
  { key: 'updateChannel', labelKey: 'admin.field.updateChannel', kind: 'select', options: [] },
  { key: 'autoUpdate', labelKey: 'admin.field.autoUpdate', kind: 'switch' },
]

const SYSTEM_PERFORMANCE_FIELDS: readonly ConfigField[] = [
  { key: 'cpuLimit', labelKey: 'admin.field.cpuLimit', kind: 'number', min: 0, max: 100 },
  { key: 'memoryLimit', labelKey: 'admin.field.memoryLimit', kind: 'number', min: 0, max: 100 },
  { key: 'cacheEnabled', labelKey: 'admin.field.cacheEnabled', kind: 'switch' },
  { key: 'queueLimit', labelKey: 'admin.field.queueLimit', kind: 'number', min: 0, max: 10000 },
]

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
    columns: [COL_NAME, COL_RATE, COL_CURRENCY],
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
    kind: 'list',
    port: 'listFeedbacks',
    columns: [COL_TITLE, COL_KIND, COL_STATUS, COL_TIME],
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
      { key: 'publish', labelKey: 'admin.logicalModel.action.publish', variant: 'outline', intent: 'publishLogicalRevision' },
      { key: 'routes', labelKey: 'admin.logicalModel.action.routes', variant: 'ghost', intent: 'manageLogicalRoutes' },
      { key: 'skus', labelKey: 'admin.logicalModel.action.skus', variant: 'ghost', intent: 'manageLogicalSkus' },
      { key: 'archive', labelKey: 'admin.common.delete', variant: 'danger', intent: 'archiveLogicalModel' },
    ],
  },

  // ── C 支付 / 额度 ─────────────────────────────────────────────────────────
  {
    id: 'payments',
    group: 'C',
    route: '/admin/payments',
    titleKey: 'admin.config.payments.title',
    descriptionKey: 'admin.config.payments.description',
    kind: 'list',
    // 订单读轴、三条导出与查单 / 关单写面均已接通 payment 能力包，不再声明缺口。
    port: 'listPayments',
    columns: [COL_ORDER, COL_USER, COL_AMOUNT, COL_STATUS, COL_TIME],
    rowActions: [
      { key: 'queryOrder', labelKey: 'admin.action.queryOrder', variant: 'outline', intent: 'queryPaymentOrder' },
      { key: 'closeOrder', labelKey: 'admin.action.closeOrder', variant: 'danger', intent: 'closePaymentOrder' },
    ],
    actions: [
      {
        key: 'exportOrders',
        labelKey: 'admin.action.exportOrders',
        variant: 'outline',
        intent: 'exportPaymentOrders',
      },
      {
        key: 'exportReconciliation',
        labelKey: 'admin.action.exportReconciliation',
        variant: 'outline',
        intent: 'exportPaymentReconciliation',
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
    // 后端仅提供商品写路由（POST /products、PUT /products/{id}、POST /products/{id}/active），
    // 无商品列表 GET；读轴诚实标记为缺口，不伪造商品目录。
    gap: 'B-06',
    gapLabelKey: 'admin.gap.paymentProductsRead',
    port: 'listPaymentProducts',
    columns: [COL_NAME, COL_KIND, COL_AMOUNT, COL_CURRENCY, COL_STOCK, COL_STATUS, COL_TIME],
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
    columns: [COL_ORDER, COL_USER, COL_KIND, COL_AMOUNT, COL_STATUS, COL_TIME],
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
    columns: [COL_USER, COL_KIND, COL_AMOUNT, COL_TIME],
  },

  // ── D 技能 / 扩展 ─────────────────────────────────────────────────────────
  {
    id: 'plugins',
    group: 'D',
    route: '/admin/plugins',
    titleKey: 'admin.config.plugins.title',
    descriptionKey: 'admin.config.plugins.description',
    kind: 'list',
    gap: 'B-05',
    gapLabelKey: 'admin.gap.B-05',
    port: 'listPlugins',
    columns: [COL_NAME, COL_KIND, COL_STATUS, COL_TIME],
  },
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
    id: 'pose-library',
    group: 'D',
    route: '/admin/pose-library',
    titleKey: 'admin.config.pose-library.title',
    descriptionKey: 'admin.config.pose-library.description',
    kind: 'list',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'listPoseLibrary',
    columns: [COL_NAME, COL_STATUS, COL_TIME],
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
  {
    id: 'prompt-templates',
    group: 'D',
    route: '/admin/prompt-templates',
    titleKey: 'admin.config.prompt-templates.title',
    descriptionKey: 'admin.config.prompt-templates.description',
    kind: 'list',
    gap: 'B-05',
    gapLabelKey: 'admin.gap.B-05',
    port: 'listPromptTemplates',
    columns: [COL_TITLE, COL_KIND, COL_TIME],
  },

  // ── E 电商配置 ─────────────────────────────────────────────────────────────
  {
    id: 'ecommerce-agent',
    group: 'E',
    route: '/admin/ecommerce/agent',
    titleKey: 'admin.config.ecommerce-agent.title',
    descriptionKey: 'admin.config.ecommerce-agent.description',
    kind: 'form',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'getEcommerceAgentConfig',
    fields: ECOMMERCE_AGENT_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default', disabled: true }],
  },
  {
    id: 'ecommerce-library',
    group: 'E',
    route: '/admin/ecommerce/library',
    titleKey: 'admin.config.ecommerce-library.title',
    descriptionKey: 'admin.config.ecommerce-library.description',
    kind: 'list',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'listEcommerceKnowledge',
    columns: [COL_TITLE, COL_KIND, COL_STATUS, COL_TIME],
  },
  {
    id: 'library-skills',
    group: 'E',
    route: '/admin/library/skills',
    titleKey: 'admin.config.library-skills.title',
    descriptionKey: 'admin.config.library-skills.description',
    kind: 'list',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'listEcommerceSkills',
    columns: [COL_NAME, COL_KIND, COL_STATUS],
  },
  {
    id: 'library-categories',
    group: 'E',
    route: '/admin/library/categories',
    titleKey: 'admin.config.library-categories.title',
    descriptionKey: 'admin.config.library-categories.description',
    kind: 'list',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'listEcommerceCategories',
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
    id: 'runtime-policy',
    group: 'F',
    route: '/admin/settings/runtime-policy',
    titleKey: 'admin.config.runtime-policy.title',
    descriptionKey: 'admin.config.runtime-policy.description',
    kind: 'form',
    // 后端 SeedDefaults 已写入四组空对象的合法默认行；表单读到即可编辑保存。
    port: 'getPolicySetting',
    policyKey: 'runtime_policy',
    fields: RUNTIME_POLICY_FIELDS,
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
    kind: 'form',
    port: 'getPolicySetting',
    policyKey: 'response_interception',
    fields: INTERCEPTION_FIELDS,
    actions: [{ key: 'save', labelKey: 'admin.common.save', variant: 'default' }],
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
    id: 'system-update',
    group: 'F',
    route: '/admin/settings/system-update',
    titleKey: 'admin.config.system-update.title',
    descriptionKey: 'admin.config.system-update.description',
    kind: 'form',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'getPolicySetting',
    fields: SYSTEM_UPDATE_FIELDS,
    actions: [
      { key: 'check', labelKey: 'admin.action.checkUpdate', variant: 'outline', disabled: true },
      { key: 'rollback', labelKey: 'admin.action.rollback', variant: 'ghost', disabled: true },
    ],
  },
  {
    id: 'system-performance',
    group: 'F',
    route: '/admin/settings/system-performance',
    titleKey: 'admin.config.system-performance.title',
    descriptionKey: 'admin.config.system-performance.description',
    kind: 'form',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'getPolicySetting',
    fields: SYSTEM_PERFORMANCE_FIELDS,
    actions: [{ key: 'clearCache', labelKey: 'admin.action.clearCache', variant: 'outline', disabled: true }],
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
    columns: [COL_TITLE, COL_STATUS, COL_TIME],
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
    // 列键与端口投影出的 AdminRow 键一一对应（id / user / kind / storageLocation / size / time）。
    columns: [COL_ID, COL_USER, COL_KIND, COL_LOCATION, COL_SIZE, COL_TIME],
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

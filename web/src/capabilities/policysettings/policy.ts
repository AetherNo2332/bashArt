/**
 * policysettings 管理员设置键的形状元数据（`/admin/settings` 多键投影 + CAS 写）。
 *
 * 口径：
 * - 一条键的形状（表单行键 ↔ 后端 JSON 键 ↔ 值类别）只在这里声明一次；
 *   装配层（`app/adapters/admin-capability-ports.ts`）只按 scope 查表并调用本文件的通用
 *   搬运函数，不再写 key → 形状的硬编码分支（守卫 G44 的判据即「适配器里出现按 key 分派」）；
 * - 只含 policysettings 自己持有形状的键：`storage.system` / `allow_user_s3` /
 *   `response_interception` / `site_appearance`。其它能力包自持的键（如 billing 的
 *   `auto_refund_enabled`）在自己的 `policy.ts` 声明并由装配层合并；
 * - 未登记形状的键（`drawing_engine` / `feature_availability` 等扁平同名键）由装配层按
 *   「wire 对象同名搬运」处理，不进本表。
 */

/**
 * 一个字段在后端 JSON 里的值类别：字符串 / 布尔 / 以 JSON 文本编辑的数组 /
 * 结构化嵌套对象（版本更新公告子结构，由专用面板在草稿行内承载对象）。
 */
export type PolicyShapeFieldKind = 'string' | 'bool' | 'jsonArray' | 'updates'

/** 一条字段的形状：表单草稿行键 ↔ 后端 JSON 键 + 值类别。 */
export interface PolicyShapeField {
  /** 表单草稿行键（与注册表 `fields[].key` 同名）。 */
  rowKey: string
  /** 后端 JSON 键。 */
  wireKey: string
  kind: PolicyShapeFieldKind
}

/** 对象型复合键：后端值是一个 JSON 对象，逐字段搬运。 */
export interface ObjectPolicyShape {
  /** 后端 policysettings 键（也是适配器的 scope）。 */
  scope: string
  mode: 'object'
  fields: readonly PolicyShapeField[]
}

/** 标量布尔键：后端值就是 JSON boolean 标量，不能包成对象。 */
export interface ScalarBoolPolicyShape {
  scope: string
  mode: 'scalar-bool'
  /** 承载该标量的表单行键。 */
  rowKey: string
}

/** 一条策略键的形状。 */
export type PolicyShape = ObjectPolicyShape | ScalarBoolPolicyShape

/** 表单草稿行可承载的值（与 admin 域 `AdminRow` 的值域相同，避免本包依赖 features 类型）。 */
export type PolicyShapeValue = string | number | boolean | null | Record<string, unknown> | PolicyShapeValue[]

/** 表单草稿行：行键 → 值，另含 `revision`（写轴 CAS 令牌）。 */
export type PolicyShapeRow = Record<string, PolicyShapeValue>

/** `storage.system` `{bucket, endpoint?, cdn_base_url?}` ↔ 表单草稿行（空串不下发）。 */
export const STORAGE_SYSTEM_SHAPE: ObjectPolicyShape = {
  scope: 'storage.system',
  mode: 'object',
  fields: [
    { rowKey: 'bucket', wireKey: 'bucket', kind: 'string' },
    { rowKey: 'endpoint', wireKey: 'endpoint', kind: 'string' },
    { rowKey: 'cdnBaseUrl', wireKey: 'cdn_base_url', kind: 'string' },
  ],
}

/** `allow_user_s3` 内置键是标量 bool，与 `storage.system` 的对象形状分开。 */
export const ALLOW_USER_S3_SHAPE: ScalarBoolPolicyShape = {
  scope: 'allow_user_s3',
  mode: 'scalar-bool',
  rowKey: 'allowUserS3',
}

/**
 * `response_interception`：开关 + 规则数组；规则在管理面行里仍以 JSON 文本承载
 * （`kind: 'jsonArray'` 是端口边界的值类别），管理面面板在其上渲染规则表与本地预览。
 */
export const RESPONSE_INTERCEPTION_SHAPE: ObjectPolicyShape = {
  scope: 'response_interception',
  mode: 'object',
  fields: [
    { rowKey: 'interceptEnabled', wireKey: 'enabled', kind: 'bool' },
    { rowKey: 'rules', wireKey: 'rules', kind: 'jsonArray' },
  ],
}

/** `site_appearance` 整包：品牌文案 / 引用 / SEO 投影；空串不下发，布尔原样投影。 */
export const SITE_APPEARANCE_SHAPE: ObjectPolicyShape = {
  scope: 'site_appearance',
  mode: 'object',
  fields: [
    { rowKey: 'brandName', wireKey: 'brand_name', kind: 'string' },
    { rowKey: 'loginTitle', wireKey: 'login_title', kind: 'string' },
    { rowKey: 'loginDescription', wireKey: 'login_description', kind: 'string' },
    { rowKey: 'logoLight', wireKey: 'logo_light', kind: 'string' },
    { rowKey: 'logoDark', wireKey: 'logo_dark', kind: 'string' },
    { rowKey: 'loginVideo', wireKey: 'login_video', kind: 'string' },
    { rowKey: 'loginPoster', wireKey: 'login_poster', kind: 'string' },
    { rowKey: 'loginAutoplay', wireKey: 'login_autoplay', kind: 'bool' },
    { rowKey: 'seoTitle', wireKey: 'seo_title', kind: 'string' },
    { rowKey: 'seoDescription', wireKey: 'seo_description', kind: 'string' },
    { rowKey: 'seoKeywords', wireKey: 'seo_keywords', kind: 'string' },
    { rowKey: 'footerCopyright', wireKey: 'footer_copyright', kind: 'string' },
    { rowKey: 'icpEnabled', wireKey: 'icp_enabled', kind: 'bool' },
    { rowKey: 'icpNumber', wireKey: 'icp_number', kind: 'string' },
    { rowKey: 'purchaseLink', wireKey: 'purchase_link', kind: 'string' },
    { rowKey: 'updates', wireKey: 'updates', kind: 'updates' },
  ],
}

/** policysettings 自持形状的键（顺序即键目录顺序；装配层再合并其它能力包的形状）。 */
export const POLICY_SETTING_SHAPES: readonly PolicyShape[] = [
  STORAGE_SYSTEM_SHAPE,
  ALLOW_USER_S3_SHAPE,
  RESPONSE_INTERCEPTION_SHAPE,
  SITE_APPEARANCE_SHAPE,
]

/** 后端 JSON 值投影为普通对象；非对象 / 数组 / null 退化为空对象（与既有读轴行为一致）。 */
function shapeRecord(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

/** 表单里的规则数组以 JSON 文本编辑；空串 / 解析失败 / 非数组一律按空数组下发。 */
function parseJsonArray(text: unknown): unknown[] {
  if (typeof text !== 'string' || text.trim() === '') return []
  try {
    const parsed: unknown = JSON.parse(text)
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

/**
 * 读轴：后端值 → 表单草稿行（含 `revision`）。
 * 字符串缺省为 `''`、布尔缺省为 `false`、数组缺省为 `'[]'`——表单控件不出现 undefined 态。
 */
export function policyShapeToRow(
  shape: PolicyShape,
  value: unknown,
  revision: number,
): PolicyShapeRow {
  if (shape.mode === 'scalar-bool') {
    return { [shape.rowKey]: value === true, revision }
  }
  const raw = shapeRecord(value)
  const row: PolicyShapeRow = {}
  for (const field of shape.fields) {
    const current = raw[field.wireKey]
    if (field.kind === 'bool') {
      row[field.rowKey] = current === true
      continue
    }
    if (field.kind === 'jsonArray') {
      row[field.rowKey] = JSON.stringify(Array.isArray(current) ? current : [])
      continue
    }
    if (field.kind === 'updates') {
      row[field.rowKey] =
        typeof current === 'object' && current !== null && !Array.isArray(current)
          ? (current as Record<string, unknown>)
          : null
      continue
    }
    row[field.rowKey] = typeof current === 'string' ? current : ''
  }
  row.revision = revision
  return row
}

/**
 * 写轴：表单草稿行 → 后端 JSON 值。
 * 字符串 trim 后为空则不下发（保留后端既有值），布尔与数组始终下发；
 * 标量布尔键直接返回 boolean 标量，不包对象。
 */
export function policyShapeToValue(shape: PolicyShape, draft: PolicyShapeRow): unknown {
  if (shape.mode === 'scalar-bool') return draft[shape.rowKey] === true
  const value: Record<string, unknown> = {}
  for (const field of shape.fields) {
    if (field.kind === 'bool') {
      value[field.wireKey] = draft[field.rowKey] === true
      continue
    }
    if (field.kind === 'jsonArray') {
      value[field.wireKey] = parseJsonArray(draft[field.rowKey])
      continue
    }
    if (field.kind === 'updates') {
      const current = draft[field.rowKey]
      if (typeof current === 'object' && current !== null && !Array.isArray(current)) {
        value[field.wireKey] = current
      }
      continue
    }
    const current = draft[field.rowKey]
    const text = typeof current === 'string' ? current.trim() : ''
    if (text) value[field.wireKey] = text
  }
  return value
}

/**
 * protocol 能力包 wire 合同（协议目录出口）。
 *
 * 这里只声明线上 JSON 形状，不含目录归属 / 能力规格规则；适配器负责解码与错误分类。
 * 字段名对齐后端 `api.Metadata` 的 json tag：可见字段均为单词小写，
 * camelCase 与 snake_case 同形，后端补 tag / 改名时需同步本文件。
 *
 * 后端 `json:"-"` 的内部字段（LegacyAliases / UnavailableReason / Execution /
 * RequiresPublicMediaURLs / DetachedPolling / IdempotentCreate）不下发，前端不声明。
 */

/** 一个已安装协议适配器在目录中的可见元数据（`GET /admin/protocols` 行，后端 `api.Metadata`）。 */
export interface ProtocolMetadataDTO {
  /** 协议 id，注册唯一键（json:"id"）。 */
  id: string
  /** 协议版本（json:"version"）。 */
  version: string
  /** 展示名（json:"name"）。 */
  name: string
  /** 供应商 / 厂商标识（json:"vendor"）。 */
  vendor: string
  /** 描述（json:"description,omitempty"，可能缺省）。 */
  description?: string
  /** 该协议服务的生成能力轴集合，如 text/image/video/audio（json:"categories"）。 */
  categories: string[]
  /** 该协议可选用的消费面集合，如 admin.system-channel（json:"scopes"）。 */
  scopes: string[]
  /** 是否启用（json:"enabled"）。 */
  enabled: boolean
  /** 协议级能力规格声明（json:"capabilities,omitempty"，后端本轮随目录补下发）。 */
  capabilities?: ProtocolCapabilitySpecDTO
}

/**
 * 能力字段声明：描述能力规格里某个字段用什么控件、属于哪种语义、值域与默认值。
 * wire 形状对齐后端下发的 `capabilities` 内每字段（camelCase 同形）。
 * 前端能力编辑器只按 `control` / `kind` 派生控件与文案，不按字段名分派。
 */
export interface ProtocolFieldSpecDTO {
  control: 'select' | 'multiselect' | 'switch' | 'number' | 'text'
  kind:
    | 'ratio'
    | 'resolution'
    | 'voice'
    | 'quality'
    | 'duration'
    | 'reference'
    | 'count'
    | 'parameter'
    | 'context_window'
    | 'max_output_tokens'
  values?: string[]
  default?: unknown
  min?: number
  max?: number
  step?: number
  /** 数字控件是否只接受整数（json:"integer,omitempty"）。 */
  integer?: boolean
  required?: boolean
}

/**
 * 协议级能力规格声明：后端随协议目录每行 `capabilities` 下发。
 * 标量字段（含根级 `context_window` / `max_output_tokens`，json 键为 snake_case）
 * + 两个命名映射（references / parameters），映射值同为该声明形状。
 */
export interface ProtocolCapabilitySpecDTO {
  ratios?: ProtocolFieldSpecDTO
  resolutions?: ProtocolFieldSpecDTO
  durations?: ProtocolFieldSpecDTO
  voices?: ProtocolFieldSpecDTO
  quality?: ProtocolFieldSpecDTO
  maxOutputs?: ProtocolFieldSpecDTO
  /** 模型上下文窗口上限（tokens）；缺省 / 留空表示回落平台默认。 */
  context_window?: ProtocolFieldSpecDTO
  /** 模型单次输出上限（tokens）；缺省 / 留空表示回落平台默认。 */
  max_output_tokens?: ProtocolFieldSpecDTO
  references?: Record<string, ProtocolFieldSpecDTO>
  parameters?: Record<string, ProtocolFieldSpecDTO>
}

/**
 * 协议目录查询条件：空值 / 未定义 / 空串由适配器省略，不下发查询串。
 * 参数名对齐后端 `GET /admin/protocols?surface=&capability=`。
 */
export interface ProtocolListQuery {
  surface?: string
  capability?: string
}

export type ProtocolErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'route'
  | 'method'
  | 'conflict'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface ProtocolError {
  kind: ProtocolErrorCode
  status: number
  /** 后端原始 wire code；网络失败时为空串。 */
  code: string
  message: string
}

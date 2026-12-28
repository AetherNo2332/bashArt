/**
 * identity 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts` / `policy.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 服务端专用合同不暴露在前端端口：`TargetAuthorizer`（目标授权 / 控制令牌）、
 * `WorkerGrantManager`（运行 / 任务租约）、`PrincipalIssuer` 的进程内解析，
 * 属服务端装配链路，前端不调用。
 */

import type { IdentityPolicy, IdentityPolicySnapshot } from './policy'
import type {
  AdminUserCreateRequest,
  AdminUserDetailWire,
  AdminUserPageWire,
  AdminUserQuery,
  AdminUserUpdateRequest,
  AvatarPreset,
  BulkDisableResultWire,
  IdentityActivityMetricsWire,
  ChangeEmailRequest,
  ChangePasswordRequest,
  IdentityAuthURL,
  IdentityChallenge,
  IdentityProfile,
  IdentitySession,
  LoginRequest,
  LoginWithCodeRequest,
  OAuthBeginRequest,
  OAuthCompleteRequest,
  PublicAuthSettings,
  RegisterRequest,
  RequestCodeRequest,
  ResetPasswordRequest,
  VerifyEmailRequest,
} from './contracts'

/** 账号会话轴：注册 / 登录 / 登出 / 验证码登录。 */
export interface AccountSessionPort {
  /** 自助注册（首账号引导管理员；其余普通用户）。成功返回 201 会话。 */
  register(req: RegisterRequest, signal?: AbortSignal): Promise<IdentitySession>
  /** 密码登录。失败语义统一（不区分账号是否存在），401 分类为 unauthenticated。 */
  login(req: LoginRequest, signal?: AbortSignal): Promise<IdentitySession>
  /** 登出：吊销当前账号全部会话，清空会话 Cookie。204。 */
  logout(signal?: AbortSignal): Promise<void>
  /** 验证码登录（purpose `login`）。 */
  loginWithCode(req: LoginWithCodeRequest, signal?: AbortSignal): Promise<IdentitySession>
}

/** 凭证与验证码轴：下发验证码 / 改密 / 改邮箱 / 邮箱验证 / 重置密码。 */
export interface CredentialPort {
  /** 下发一次性验证码；账号绑定用途（change_email / 已登录 verify_email）带会话。202。 */
  requestCode(req: RequestCodeRequest, signal?: AbortSignal): Promise<IdentityChallenge>
  /** 改密：吊销现有会话并返回本设备新会话。 */
  changePassword(req: ChangePasswordRequest, signal?: AbortSignal): Promise<IdentitySession>
  /** 改邮箱：凭当前密码或五分钟内重认证会话 + 账号绑定验证码。204。 */
  changeEmail(req: ChangeEmailRequest, signal?: AbortSignal): Promise<void>
  /** 验证当前账号邮箱（账号绑定验证码）。204。 */
  verifyEmail(req: VerifyEmailRequest, signal?: AbortSignal): Promise<void>
  /** 找回密码：凭目标 + 验证码换新密码，吊销全部会话。204。 */
  resetPassword(req: ResetPasswordRequest, signal?: AbortSignal): Promise<void>
}

/** 资料与头像轴：读取资料、读取 / 上传 / 选择预设 / 恢复默认头像。 */
export interface ProfilePort {
  /** 读取当前账号资料投影（self only）。 */
  getProfile(signal?: AbortSignal): Promise<IdentityProfile>
  /** 读取本人头像 PNG 字节；未存储头像时 404 分类为 avatar_missing。 */
  getAvatar(signal?: AbortSignal): Promise<ArrayBuffer>
  /** 上传头像（原始 PNG 字节），返回新版本号；后端清空既有预设。 */
  updateAvatar(body: Uint8Array, signal?: AbortSignal): Promise<{ avatar_version: number }>
  /** 选择闭集内预设头像；上传图由后端删除，返回更新后的资料投影。 */
  selectAvatarPreset(preset: AvatarPreset, signal?: AbortSignal): Promise<IdentityProfile>
  /** 恢复默认预设头像；返回更新后的资料投影。 */
  resetAvatar(signal?: AbortSignal): Promise<IdentityProfile>
}

/** OAuth 联邦登录轴：发起 PKCE 流程、凭回调 code 完成会话。 */
export interface OAuthPort {
  /** 发起联邦登录，返回提供商跳转 URL 与一次性 state。 */
  begin(req: OAuthBeginRequest, signal?: AbortSignal): Promise<IdentityAuthURL>
  /** 完成联邦登录：消费一次性 state，交换 code 并解析为会话。 */
  complete(req: OAuthCompleteRequest, signal?: AbortSignal): Promise<IdentitySession>
}

/** 公开登录配置轴：读取无需会话的策略 / 协议 / 第三方登录快照（GET /identity/settings）。 */
export interface PublicSettingsPort {
  /** 读取公开登录配置快照；wire→DTO 翻译由适配器完成，失败为分类化 IdentityError。 */
  getPublicSettings(signal?: AbortSignal): Promise<PublicAuthSettings>
}

/**
 * 管理面目录轴：后台用户列表 / 详情 / 新建 / 编辑 / 停用 / 批量停用。
 * actor 身份由后端 admin 门禁解析，请求体不能指定操作者。
 */
export interface AdminDirectoryPort {
  /** 分页读取用户目录；空筛选不下发对应 query 参数。 */
  listUsers(query?: AdminUserQuery, signal?: AbortSignal): Promise<AdminUserPageWire>
  /** 读取单个账号详情（含联邦绑定）。 */
  getUserDetail(userId: string, signal?: AbortSignal): Promise<AdminUserDetailWire>
  /** 新建受管账号，返回创建后的详情。 */
  createUser(req: AdminUserCreateRequest, signal?: AbortSignal): Promise<AdminUserDetailWire>
  /** 编辑受管账号目录字段（显示名 / 角色 / 状态 / 分组 / 推广人）。204。 */
  updateUser(userId: string, req: AdminUserUpdateRequest, signal?: AbortSignal): Promise<void>
  /** 停用单个账号并吊销其会话。204。 */
  disableUser(userId: string, signal?: AbortSignal): Promise<void>
  /** 批量停用；回执区分已停用与跳过目标。 */
  bulkDisableUsers(userIds: string[], signal?: AbortSignal): Promise<BulkDisableResultWire>
}

/** 策略管理轴：`identity.policy` 文档的读取 / CAS 保存 / 恢复默认（非管理员 403 `identity.denied`）。 */
export interface IdentityPolicyAdminPort {
  /** `GET /identity/admin/policy`：读取归一化策略文档与 revision。 */
  getPolicy(signal?: AbortSignal): Promise<IdentityPolicySnapshot>
  /** `PUT /identity/admin/policy`：按 expected_revision 做 CAS 保存，返回新快照。 */
  savePolicy(
    draft: IdentityPolicy,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<IdentityPolicySnapshot>
  /** `POST /identity/admin/policy/reset`：按 expected_revision 恢复内置默认策略，返回新快照。 */
  resetPolicy(expectedRevision: number, signal?: AbortSignal): Promise<IdentityPolicySnapshot>
}

/**
 * 管理面活跃指标只读轴：概览登录活跃聚合（DAU / WAU / MAU + 逐日趋势）。
 * 口径为登录活跃（登录成功 / 创建会话），不是业务真实使用活跃。
 */
export interface IdentityActivityAdminPort {
  /**
   * `GET /identity/admin/activity`。`days` 省略 / 0 走后端默认窗口（30 天）；
   * 仅合法 1..90 下发，非法由后端 400，未接线 / 读库失败由后端 503。
   */
  getActivityMetrics(days?: number, signal?: AbortSignal): Promise<IdentityActivityMetricsWire>
}

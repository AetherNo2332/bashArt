/**
 * assets 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts` / `policy.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 管理面分三条链路：
 * - 后台资源管理轴（§3.3：`/assets/admin/resources` 列表 / 统计 / 删除）已纳入
 *   客户端端口 `AssetAdminPort`，由 admin 域经装配注入；
 * - 管理员策略轴（`assets.policy`：`/assets/admin/policy*` 读取 / CAS 保存 / 恢复默认）
 *   纳入 `AssetsPolicyAdminPort`；
 * - 额度授予（`/grants`）、卸载 / 探测回填等受信运维链路不在前端暴露。
 */

import type {
  AddRepresentationRequest,
  AddVersionRequest,
  AdminDeleteResult,
  AdminDeletionJobPage,
  AdminJobFilter,
  AdminOffloadJobPage,
  AdminResourceFilter,
  AdminResourcePage,
  AdminStorageProbe,
  AdminStorageStats,
  AssetsAsset,
  AssetsAssetFolder,
  AssetsAssetRepresentation,
  AssetsAssetVersion,
  AssetsChunkState,
  AssetsDeleteResult,
  AssetsDescriptor,
  AssetsFolderFilter,
  AssetsFolderPage,
  AssetsProbeInfo,
  AssetsResourceFilter,
  AssetsResourcePage,
  AssetsResourceScope,
  AssetsReservation,
  AssetsRestoreResult,
  AssetsResolvedURL,
  AssetsResource,
  AssetsTrashResult,
  CompleteUploadRequest,
  CreateAssetRequest,
  CreateFolderRequest,
  RegisterResourceRequest,
  ReserveUploadRequest,
  SaveUserOSSRequest,
  UserOSSConfig,
  UserOSSSettingsView,
  UserOSSTestResult,
} from './contracts'
import type { AssetsPolicy, AssetsPolicySnapshot } from './policy'

/**
 * 资源访问轴：签出稳定读 URL、回读密封描述符、删除资源、取消未完成上传。
 * 不回传裸 storageKey；URL 签名由后端完成。
 */
export interface AssetResourcePort {
  /** 按资源 ID + 模式签出稳定读 URL（`mode` 如 `file` / `playback`）。 */
  resolve(resourceId: string, mode: string, signal?: AbortSignal): Promise<AssetsResolvedURL>
  /** 按密封 token 回读描述符（校验签名 URL 指向的资源与模式）。 */
  resolveDescriptor(token: string, signal?: AbortSignal): Promise<AssetsDescriptor>
  /** 删除一个本人资源；引用占用 / 物理删除失败 / 缺失分别分类为 referenced / unavailable / not_found。 */
  remove(resourceId: string, signal?: AbortSignal): Promise<AssetsDeleteResult>
  /** 取消上传：释放预留；无预留时为空操作，204。 */
  releaseUpload(uploadKey: string, signal?: AbortSignal): Promise<void>
}

/**
 * 资源列表轴（PR#40）：本人活跃资源分页列表与回收站分页列表。
 * 调用方路由始终把所有者绑定为当前会话用户；`scope` 过滤只缩小本人行。
 */
export interface AssetResourceListPort {
  /**
   * `GET /assets/resources`：默认 state=active，按 filter 分页 / 排序。
   * 方法名带 `Own` 以避免与 `AssetAdminPort.listResources`（跨用户管理面）冲突。
   */
  listOwnResources(filter?: AssetsResourceFilter, signal?: AbortSignal): Promise<AssetsResourcePage>
  /** `GET /assets/trash`：只列回收站行（含 deletion pending 行）；state 由后端强制。 */
  listTrash(filter?: AssetsResourceFilter, signal?: AbortSignal): Promise<AssetsResourcePage>
}

/**
 * 回收站生命周期轴（PR#40）：移入回收站 / 还原 / 彻底删除。
 * 三个写操作都返回逐 ID 分类结果（Outcomes + 各分组数组），不把部分失败压成 boolean；
 * 传输 / 鉴权失败才抛分类化 `AssetsError`。
 */
export interface AssetRecycleBinPort {
  /** `POST /assets/resources/trash`：移入回收站（软删除，仍占配额）。 */
  trash(resourceIds: string[], signal?: AbortSignal): Promise<AssetsTrashResult>
  /** `POST /assets/resources/restore`：还原；`deletion_pending` 行归 Failed。 */
  restore(resourceIds: string[], signal?: AbortSignal): Promise<AssetsRestoreResult>
  /** `DELETE /assets/resources/purge`：彻底删除（配额守卫豁免，超限也可回收）。 */
  purge(resourceIds: string[], signal?: AbortSignal): Promise<AssetsDeleteResult>
}

/** 目录文件夹列表轴（PR#40）：`GET /assets/catalog/folders` 分页。 */
export interface AssetFolderListPort {
  listFolders(filter?: AssetsFolderFilter, signal?: AbortSignal): Promise<AssetsFolderPage>
}

/** 资源 ownership scope 轴（PR#40）：绑定 / 解绑不透明 scope（不是内容引用）。 */
export interface AssetScopePort {
  /** `POST /assets/resources/{id}/scopes`，201 返回后端 trim 后的 `{scope}`。 */
  bindScope(resourceId: string, scope: AssetsResourceScope, signal?: AbortSignal): Promise<AssetsResourceScope>
  /** `DELETE /assets/resources/{id}/scopes?scope_type=&scope_id=`，204；缺失绑定为幂等 no-op。 */
  unbindScope(resourceId: string, scope: AssetsResourceScope, signal?: AbortSignal): Promise<void>
}

/** 摄入轴：预留 / 分片 / 完成 / 直传登记。 */
export interface AssetIngestPort {
  /** 预留上传额度（幂等于 upload_key）。201。 */
  reserve(req: ReserveUploadRequest, signal?: AbortSignal): Promise<AssetsReservation>
  /** 上传一个分片（原始字节；query 携带 upload_key / index / total_size）。200。 */
  uploadChunk(
    req: { uploadKey: string; totalSize: number },
    index: number,
    body: Uint8Array,
    signal?: AbortSignal,
  ): Promise<AssetsChunkState>
  /** 合并分片并登记资源。201。 */
  complete(req: CompleteUploadRequest, signal?: AbortSignal): Promise<AssetsResource>
  /** 直传 / 服务端落库登记资源。201。 */
  register(req: RegisterResourceRequest, signal?: AbortSignal): Promise<AssetsResource>
}

/** 目录轴：文件夹 / 素材 / 版本 / 派生资源的创建与读取。 */
export interface AssetCatalogPort {
  createFolder(req: CreateFolderRequest, signal?: AbortSignal): Promise<AssetsAssetFolder>
  createAsset(req: CreateAssetRequest, signal?: AbortSignal): Promise<AssetsAsset>
  getAsset(assetId: string, signal?: AbortSignal): Promise<AssetsAsset>
  /** 为素材追加一个绑定本人资源的新版本。201。 */
  addVersion(assetId: string, req: AddVersionRequest, signal?: AbortSignal): Promise<AssetsAssetVersion>
  /** 钉住版本：校验版本存在并携带资源，返回版本及其派生资源。200。 */
  pinVersion(assetId: string, version: number, signal?: AbortSignal): Promise<AssetsAssetVersion>
  /** 为版本追加一个派生资源。201。 */
  addRepresentation(
    versionId: string,
    req: AddRepresentationRequest,
    signal?: AbortSignal,
  ): Promise<AssetsAssetRepresentation>
}

/** 探测轴：对原始媒体字节做纯解析（无 ffmpeg / shell）。 */
export interface AssetProbePort {
  probe(body: Uint8Array, signal?: AbortSignal): Promise<AssetsProbeInfo>
}

/**
 * 后台资源管理轴（§3.3）：跨用户查询资源、读取存储统计、仲裁批量删除。
 * 写操作返回分类仲裁结果（`Deleted / Failed / Referenced`），不用 boolean 含糊表达失败。
 */
export interface AssetAdminPort {
  /** 分页查询资源；筛选条件缺省由后端兜底。 */
  listResources(query?: AdminResourceFilter, signal?: AbortSignal): Promise<AdminResourcePage>
  /** 读取存储容量与分布统计。 */
  storageStats(signal?: AbortSignal): Promise<AdminStorageStats>
  /** 按 ID 批量删除（走既有删除仲裁；被引用归 `Referenced`，失败归 `Failed`）。 */
  deleteResources(ids: string[], signal?: AbortSignal): Promise<AdminDeleteResult>
  /**
   * 平台存储连接自检：对当前活动驱动跑一轮写 → 读回 → 删，返回结论；
   * 探测对象与结论不持久化。读回不匹配以 `OK=false` 上报，后端故障抛分类错误。
   */
  testPlatformStorage(signal?: AbortSignal): Promise<AdminStorageProbe>
  /** 跨用户读取一个资源的原始字节，供后台预览 / 下载；缺失资源抛 not_found。 */
  readResourceFile(resourceId: string, signal?: AbortSignal): Promise<Blob>
  /** `GET /assets/admin/offload-jobs`：卸载 outbox 作业分页（status 空串匹配全部）。 */
  listOffloadJobs(query?: AdminJobFilter, signal?: AbortSignal): Promise<AdminOffloadJobPage>
  /** `GET /assets/admin/deletion-jobs`：删除 outbox 作业分页（status 空串匹配全部）。 */
  listDeletionJobs(query?: AdminJobFilter, signal?: AbortSignal): Promise<AdminDeletionJobPage>
}

/**
 * 策略管理轴：`assets.policy` 文档的读取 / CAS 保存 / 恢复默认。
 * 非管理员 403 `assets.forbidden`；策略端口未注入 503 `assets.unavailable`。
 */
export interface AssetsPolicyAdminPort {
  /** `GET /assets/admin/policy`：读取归一化策略文档与 revision。 */
  getPolicy(signal?: AbortSignal): Promise<AssetsPolicySnapshot>
  /** `PUT /assets/admin/policy`：按 expected_revision 做 CAS 保存，返回新快照。 */
  savePolicy(
    draft: AssetsPolicy,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AssetsPolicySnapshot>
  /** `POST /assets/admin/policy/reset`：按 expected_revision 恢复内置默认策略，返回新快照。 */
  resetPolicy(expectedRevision: number, signal?: AbortSignal): Promise<AssetsPolicySnapshot>
}

/**
 * 用户自带 OSS 设置轴（`/assets/settings/oss`）：masked 读、追加修订保存、
 * 已保存配置连通性自检。凭证只经提交草稿下行，读轴永不回显 secret。
 */
export interface UserOSSSettingsPort {
  /** 读取当前生效 masked 配置与修订历史；从未保存时 Config 为 null。 */
  getSettings(signal?: AbortSignal): Promise<UserOSSSettingsView>
  /** 追加一条 OSS 修订；凭证成对留空保留既有密封凭证；成功返回保存后的 masked 配置。 */
  saveSettings(req: SaveUserOSSRequest, signal?: AbortSignal): Promise<UserOSSConfig>
  /** 对已保存配置跑一轮连通性自检；后端故障抛分类化错误。 */
  testConnection(signal?: AbortSignal): Promise<UserOSSTestResult>
}

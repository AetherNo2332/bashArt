/**
 * assets 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 管理面分两条链路：
 * - 后台资源管理轴（§3.3：`/assets/admin/resources` 列表 / 统计 / 删除）已纳入
 *   客户端端口 `AssetAdminPort`，由 admin 域经装配注入；
 * - 额度授予（`/grants`）、卸载 / 探测回填等受信运维链路不在前端暴露。
 */

import type {
  AddRepresentationRequest,
  AddVersionRequest,
  AdminDeleteResult,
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
  AssetsProbeInfo,
  AssetsQuotaStatus,
  AssetsReservation,
  AssetsResolvedURL,
  AssetsResource,
  CompleteUploadRequest,
  CreateAssetRequest,
  CreateFolderRequest,
  RegisterResourceRequest,
  ReserveUploadRequest,
} from './contracts'

/** 配额轴：读取当前账号配额读模型。 */
export interface AssetQuotaPort {
  status(signal?: AbortSignal): Promise<AssetsQuotaStatus>
}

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
}

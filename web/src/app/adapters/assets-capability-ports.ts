import type { AssetsAdapter, AssetsError } from '@/capabilities/assets'
import type { AssetsPorts, DeleteResult, QuotaStatus } from '@/features/assets'

/**
 * assets 能力包 → assets 域端口翻译（装配层）。
 *
 * 只翻译后端真实存在且与域端口形状一致的能力轴：
 * - `quota.status` ← `GET /assets/quota`；
 * - `access.resolve` ← `GET /assets/resolve?resource_id=&mode=file`；
 * - `ingest.reserve` ← `POST /assets/uploads/reserve`；
 * - `deletion.remove` ← `DELETE /assets/resources/{id}`（逐条仲裁聚合）。
 *
 * 其余轴保持 fallback（不伪造成功，登记 FE713 台账）：
 * - `catalog.list` / `catalog.folders`：后端无列表 / 文件夹列表 GET 端点；
 * - `catalog.get`：后端 `GET /assets/catalog/assets/{id}` 返回目录条目，不含资源绑定与媒体事实，
 *   无法忠实翻译成域 `AssetItem`（`ref` / `facts`）；
 * - `ingest.uploadChunk`：域端口未携带字节，能力包接口要求 `Uint8Array`；
 * - `ingest.complete` / `ingest.registerDirect`：能力包返回 `Resource`，域端口要求完整 `AssetItem`；
 * - `deletion.restore` / `deletion.purge`：后端无回收站 / 还原 / 彻底删除语义；
 * - `probe.probe`：域端口以 `uploadKey` 提交，后端以原始媒体字节提交；
 * - `ark` / `external`：后端无对应能力包。
 *
 * `available` 暂沿用 fallback（false）：域仍以整域布尔门控（FE712-05），且素材目录读面
 * 缺后端端点；待域端口按轴整形 + 后端补齐目录列表后，再由装配层启用。
 */
export type AssetsCapability = Pick<
  AssetsAdapter,
  'status' | 'resolve' | 'reserve' | 'remove'
>

function toQuotaStatus(quota: Awaited<ReturnType<AssetsCapability['status']>>): QuotaStatus {
  return {
    known: true,
    usedBytes: quota.UsedBytes,
    grantedBytes: quota.GrantedBytes,
    reservedBytes: quota.ReservedBytes,
    dailyUsedBytes: quota.DailyUsedBytes,
    dailyBudgetBytes: quota.DailyBudgetBytes,
    overLimit: quota.OverLimit,
    graceExpired: quota.GraceExpired,
  }
}

function isAssetsError(value: unknown): value is AssetsError {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as AssetsError).kind === 'string' &&
    typeof (value as AssetsError).status === 'number'
  )
}

export function createAssetsCapabilityPorts(
  assets: AssetsCapability,
  fallback: AssetsPorts,
): AssetsPorts {
  return {
    ...fallback,
    quota: {
      async status(signal) {
        return toQuotaStatus(await assets.status(signal))
      },
    },
    access: {
      async resolve(ref, signal) {
        if (ref.resourceId === '') {
          throw new Error('assets access.resolve requires a non-empty resourceId')
        }
        const resolved = await assets.resolve(ref.resourceId, 'file', signal)
        const expiresAt = Date.parse(resolved.ExpiresAt)
        return { url: resolved.URL, expiresAt: Number.isFinite(expiresAt) ? expiresAt : 0 }
      },
    },
    ingest: {
      ...fallback.ingest,
      async reserve(req, signal) {
        const reservation = await assets.reserve(
          { upload_key: req.uploadKey, total_size: req.sizeBytes },
          signal,
        )
        return { uploadKey: reservation.UploadKey, sizeBytes: reservation.Size }
      },
    },
    deletion: {
      ...fallback.deletion,
      async remove(ids, signal): Promise<DeleteResult> {
        const result: DeleteResult = { deleted: [], failed: [], referenced: [] }
        for (const id of ids) {
          try {
            const item = await assets.remove(id, signal)
            result.deleted.push(...item.Deleted)
            result.failed.push(...item.Failed)
            result.referenced.push(...item.Referenced)
          } catch (error) {
            if (isAssetsError(error) && error.kind === 'referenced') {
              result.referenced.push(id)
              continue
            }
            if (
              isAssetsError(error) &&
              (error.kind === 'unavailable' || error.kind === 'not_found')
            ) {
              result.failed.push(id)
              continue
            }
            throw error
          }
        }
        return result
      },
    },
  }
}
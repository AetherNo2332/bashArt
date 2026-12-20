import type { MessageKey } from '@/i18n/index'
import type { AssetDensity, AssetKind, AssetSort, UploadStatus } from '../model/types'

/**
 * 枚举值 → i18n key 静态映射（本域唯一一份，按枚举分区）。
 * 组件用 `t(ASSET_LABEL_KEYS.<分区>[value])` 取值；key 字面量集中在这里，禁止在 JSX 里拼模板 key。
 */
export const ASSET_LABEL_KEYS: {
  kind: Record<AssetKind, MessageKey>
  cover: Record<AssetKind, MessageKey>
  status: Record<UploadStatus, MessageKey>
  density: Record<AssetDensity, MessageKey>
  sort: Record<AssetSort, MessageKey>
} = {
  kind: {
    text: 'assets.filter.kind.text',
    image: 'assets.filter.kind.image',
    video: 'assets.filter.kind.video',
    audio: 'assets.filter.kind.audio',
    model: 'assets.filter.kind.model',
    entity: 'assets.filter.kind.entity',
    file: 'assets.filter.kind.file',
  },
  cover: {
    text: 'assets.card.cover.text',
    image: 'assets.card.cover.image',
    video: 'assets.card.cover.video',
    audio: 'assets.card.cover.audio',
    model: 'assets.card.cover.model',
    entity: 'assets.card.cover.entity',
    file: 'assets.card.cover.file',
  },
  status: {
    queued: 'assets.batch.status.queued',
    uploading: 'assets.batch.status.uploading',
    done: 'assets.batch.status.done',
    failed: 'assets.batch.status.failed',
  },
  density: {
    cozy: 'assets.density.cozy',
    standard: 'assets.density.standard',
    compact: 'assets.density.compact',
  },
  sort: {
    created_at_desc: 'assets.sort.created_at_desc',
    created_at_asc: 'assets.sort.created_at_asc',
    stored_bytes_desc: 'assets.sort.stored_bytes_desc',
    stored_bytes_asc: 'assets.sort.stored_bytes_asc',
  },
}

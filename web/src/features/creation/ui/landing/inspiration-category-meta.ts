import { FileText, Film, Image as ImageIcon, Video } from 'lucide-react'
import type { TemplateCategory } from '../../model/types'

export interface InspirationCategoryMeta {
  labelKey: string
  Icon: typeof Video
  glow: string
}

/** 灵感分类展示元数据单一真源（画廊卡片、筛选栏与详情弹窗共用）。 */
export const INSPIRATION_CATEGORY_META: Readonly<Record<TemplateCategory, InspirationCategoryMeta>> = {
  video: { labelKey: 'creation.gallery.category.video', Icon: Video, glow: 'var(--node-tone-video)' },
  image: { labelKey: 'creation.gallery.category.image', Icon: ImageIcon, glow: 'var(--node-tone-image)' },
  film: { labelKey: 'creation.gallery.category.film', Icon: Film, glow: 'var(--node-tone-script)' },
  text: { labelKey: 'creation.gallery.category.text', Icon: FileText, glow: 'var(--node-tone-text)' },
}

export const INSPIRATION_CATEGORY_ORDER: readonly TemplateCategory[] = ['video', 'image', 'film', 'text']

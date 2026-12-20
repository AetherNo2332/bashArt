import type { AssetsPorts } from '../model/ports'
import { emptyFilter } from '../model/types'

const TRASH_PAGE_SIZE = 100
/** 防御异常 total 导致无限翻页；100 × 100 已远超单用户回收站实际规模。 */
const MAX_TRASH_PAGES = 100

/**
 * 逐页收集回收站全部资源 ID，供“清空回收站”调用真实的逐 ID 分类删除。
 * 只收 ID，不缓存资源内容；任一页失败直接抛出（不返回半份 ID 冒充全量）。
 */
export async function collectTrashIds(ports: AssetsPorts, signal?: AbortSignal): Promise<string[]> {
  const ids: string[] = []
  for (let page = 1; page <= MAX_TRASH_PAGES; page += 1) {
    const result = await ports.catalog.list(
      { ...emptyFilter(), trashed: true, page, pageSize: TRASH_PAGE_SIZE },
      signal,
    )
    for (const item of result.items) ids.push(item.id)
    if (result.items.length === 0 || ids.length >= result.total) break
  }
  return ids
}

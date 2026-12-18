import { useEffect, useState } from 'react'
import type { CreationPorts } from '../model/ports'
import type { TemplateItem } from '../model/types'

/**
 * 模板目录投影：经端口读取精选模板；目录合同（B-06）未接入时返回空列表，
 * 视图渲染空态外壳，不内置第二份目录清单。
 */
export interface TemplateGalleryApi {
  items: TemplateItem[]
  loading: boolean
}

export function useTemplateGallery(ports: CreationPorts): TemplateGalleryApi {
  const [items, setItems] = useState<TemplateItem[]>([])
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    let alive = true
    setLoading(true)
    void ports
      .listTemplates()
      .then((list) => {
        if (alive) setItems(list)
      })
      .catch(() => {
        if (alive) setItems([])
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports])

  return { items, loading }
}

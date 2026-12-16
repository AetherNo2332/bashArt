// 两个不同来源模块各导入一个取数 hook = 两条取数职责混写（§2.1：观测警告，不判红）。
import { useQuery } from '@tanstack/react-query'
import { useInfiniteQuery } from '@/hooks/remote-query'

export function Panel() {
  const canvas = useQuery({ queryKey: ['canvas'], queryFn: () => null })
  const assets = useInfiniteQuery({ queryKey: ['assets'], queryFn: () => null })
  return (
    <div>
      <span>{String(canvas.isLoading)}</span>
      <span>{String(assets.isLoading)}</span>
    </div>
  )
}

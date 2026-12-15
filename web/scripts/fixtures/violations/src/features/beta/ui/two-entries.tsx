import { useMutation, useQuery } from '@tanstack/react-query'

export function Panel() {
  const canvas = useQuery({ queryKey: ['canvas'], queryFn: () => null })
  const assets = useQuery({ queryKey: ['assets'], queryFn: () => null })
  const save = useMutation({ mutationFn: () => null })
  return (
    <div>
      <span>{String(canvas.isLoading)}</span>
      <span>{String(assets.isLoading)}</span>
      <button onClick={() => save.mutate()}>save</button>
    </div>
  )
}
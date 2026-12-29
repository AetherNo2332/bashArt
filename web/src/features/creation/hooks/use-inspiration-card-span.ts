// Keep DOM and keyboard order stable. Each card reserves its actual height plus a gutter.
export function measureInspirationCardSpan(node: HTMLElement | null) {
  if (!node) return
  const observer = new ResizeObserver(([entry]) => {
    if (!entry) return
    const height = entry.borderBoxSize?.[0]?.blockSize ?? node.offsetHeight
    node.style.gridRowEnd = 'span ' + Math.ceil((height + 16) / 4)
  })
  observer.observe(node, { box: 'border-box' })
  return () => observer.disconnect()
}

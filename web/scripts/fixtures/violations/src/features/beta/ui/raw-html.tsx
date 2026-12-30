// 夹具：裸 HTML 渲染 → 触发 G47。公告 / 富文本正文必须走 shared/ui/Markdown，
// 不得直接写 innerHTML 赋值或裸用 dangerouslySetInnerHTML。
export function RawHtml() {
  return (
    <div
      dangerouslySetInnerHTML={{ __html: '<span>raw</span>' }}
      ref={(node) => {
        if (node) node.innerHTML = '<span>raw</span>'
      }}
    />
  )
}

/** 草稿导出（IO 层）：只负责把内容落成文件，不参与任何业务判断。 */
export function createBrowserFileSink() {
  return {
    save(filename: string, content: string, mime: string): void {
      const blob = new Blob([content], { type: mime })
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = filename
      anchor.rel = 'noopener'
      document.body.append(anchor)
      anchor.click()
      anchor.remove()
      URL.revokeObjectURL(url)
    },
  }
}
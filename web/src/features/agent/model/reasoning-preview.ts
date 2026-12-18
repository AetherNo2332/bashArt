/**
 * 思考过程折叠预览：纯投影，不碰 React / i18n / 服务。
 * 取最新一条非空推理首行，剥除 markdown 标记，超长截断加省略号。
 */

const PREVIEW_LIMIT = 160

/** 剥除行内 markdown 标记：标题符号、加粗、行内 code、列表符号。 */
function stripMarkdown(line: string): string {
  return line
    .trim()
    .replace(/^#{1,6}\s+/, '')
    .replace(/^\s*[-*_]\s+/, '')
    .replace(/\*\*(.*?)\*\*/g, '$1')
    .replace(/`(.*?)`/g, '$1')
    .trim()
}

/** 从推理条目序列取折叠预览文本；全空返回空串（由 ui 层落空文案）。 */
export function reasoningPreview(entries: readonly { text: string }[]): string {
  for (let i = entries.length - 1; i >= 0; i -= 1) {
    const entry = entries[i]
    if (!entry) continue
    const raw = entry.text ?? ''
    const firstLine = raw
      .split('\n')
      .map((line) => line.trim())
      .find(Boolean)
    if (!firstLine) continue
    const cleaned = stripMarkdown(firstLine)
    if (!cleaned) continue
    return cleaned.length > PREVIEW_LIMIT ? `${cleaned.slice(0, PREVIEW_LIMIT)}…` : cleaned
  }
  return ''
}

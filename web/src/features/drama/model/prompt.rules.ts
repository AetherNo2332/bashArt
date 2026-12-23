/**
 * 提示词不变量：从提示词快照 JSON 里取出可展示的正文。
 *
 * 拥有的不变量：解析失败或字段缺失一律返回 null（空态文案由调用方给），不抛错。
 */

/** 从提示词快照 JSON 读取 prompt 正文；解析失败或字段缺失返回 null。 */
export function promptText(json: string): string | null {
  try {
    const value = JSON.parse(json)?.prompt
    return typeof value === 'string' ? value : null
  } catch {
    return null
  }
}

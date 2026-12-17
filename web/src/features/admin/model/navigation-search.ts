/**
 * 后台导航搜索的纯函数：NFKC 归一化、多词 AND 命中、标题优先计分。
 * 不依赖 React / i18n 内核；文案由调用方在渲染期传入。
 */

/** NFKC 归一化 + 小写 + 折叠空白。 */
export function normalizeText(value: string): string {
  return value
    .normalize('NFKC')
    .toLowerCase()
    .replace(/\s+/g, ' ')
    .trim()
}

/** 查询词拆分（多词 AND）。 */
export function splitQuery(query: string): string[] {
  return normalizeText(query)
    .split(' ')
    .filter((term) => term.length > 0)
}

/**
 * 命中计分：精确相等 3 / 前缀 2 / 包含 1；任一查询词缺失返回 0（AND）。
 */
export function scoreNavigation(label: string, query: string): number {
  const terms = splitQuery(query)
  if (terms.length === 0) return 0
  const normalizedLabel = normalizeText(label)

  let score = 0
  for (const term of terms) {
    if (normalizedLabel === term) score += 3
    else if (normalizedLabel.startsWith(term)) score += 2
    else if (normalizedLabel.includes(term)) score += 1
    else return 0
  }
  return score
}

/** 是否命中（计分 > 0）。 */
export function matchesNavigation(label: string, query: string): boolean {
  return scoreNavigation(label, query) > 0
}

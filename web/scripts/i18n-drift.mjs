/**
 * i18n 注册表漂移的按 feature 归因（纯函数，供 gen-i18n.mjs `--check` 与单测共用）。
 *
 * 不重写注册表生成逻辑：只读 registry 源码里的 MESSAGE_KEYS 与 chunk 加载器，按 key 前缀
 * （= 文案源名）反推哪些 feature 的文案还没进注册表 / 注册表里多了哪些幽灵 key。
 */

/** 从 registry.ts 源码解析 MESSAGE_KEYS 数组里的 key 列表（保持文件顺序）。 */
export function parseRegistryMessageKeys(registrySource) {
  const match = registrySource.match(/export const MESSAGE_KEYS = \[([\s\S]*?)\] as const/)
  if (!match) return []
  return [...match[1].matchAll(/'((?:\\.|[^'\\])*)'/g)].map((item) => item[1].replace(/\\'/g, "'"))
}

/**
 * 按源归因漂移。
 *
 * @param {object} input
 * @param {Array<{ name: string, label: string, importBase: string }>} input.sources 文案源清单（name = key 前缀）
 * @param {Record<string, string[]>} input.sourceKeysBySource 源语言下每个源(label)的 key 列表
 * @param {string[]} input.locales 支持语言
 * @param {string} input.registrySource 当前磁盘上的 registry.ts 文本
 * @returns {Array<{ source: string, message: string }>}
 */
export function attributeRegistryDrift({ sources, sourceKeysBySource, locales, registrySource }) {
  const problems = []
  const registryKeys = parseRegistryMessageKeys(registrySource)
  const registryKeySet = new Set(registryKeys)
  const knownPrefixes = new Set(sources.map((source) => source.name))

  for (const source of sources) {
    const expected = sourceKeysBySource[source.label] ?? []
    const prefix = `${source.name}.`
    const actual = new Set(registryKeys.filter((key) => key.startsWith(prefix)))
    const missing = expected.filter((key) => !actual.has(key))
    const extra = [...actual].filter((key) => !expected.includes(key))
    if (missing.length > 0) {
      problems.push({
        source: source.label,
        message: `registry.ts 缺少 ${missing.length} 个 key 未生成（如 ${missing.slice(0, 3).join('、')}）`,
      })
    }
    if (extra.length > 0) {
      problems.push({
        source: source.label,
        message: `registry.ts 多出 ${extra.length} 个源文案里没有的 key（如 ${extra.slice(0, 3).join('、')}）`,
      })
    }
    // 语言 chunk 加载器也要覆盖；新增源或改 importBase 时最容易漏。
    for (const locale of locales) {
      const loader = `import('${source.importBase}/${locale}')`
      if (!registrySource.includes(loader)) {
        problems.push({
          source: source.label,
          message: `registry.ts 缺少 ${locale} 的 chunk 加载器（${loader}）`,
        })
      }
    }
  }

  for (const key of registryKeys) {
    const dot = key.indexOf('.')
    const prefix = dot === -1 ? '' : key.slice(0, dot)
    if (!knownPrefixes.has(prefix)) {
      problems.push({
        source: 'registry',
        message: `registry.ts 含未知前缀 key "${key}"（没有对应的文案源）`,
      })
    }
  }

  // 冲突/去重：同一个 key 只在 registry 里出现一次才算有效。
  const seen = new Set()
  const duplicates = []
  for (const key of registryKeys) {
    if (seen.has(key)) duplicates.push(key)
    seen.add(key)
  }
  if (duplicates.length > 0) {
    problems.push({
      source: 'registry',
      message: `registry.ts 重复 key（如 ${duplicates.slice(0, 3).join('、')}）`,
    })
  }

  return problems
}
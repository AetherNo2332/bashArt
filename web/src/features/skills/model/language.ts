/**
 * 技能包文件扩展名 → 语言 / MIME 单一真源（无 React / IO / 兄弟层依赖）。
 * 工作台 IDE 与装配层适配器共用此表，避免新增文件与保存时的 MIME 漂移。
 */

export const EXT_TO_LANGUAGE: Readonly<Record<string, string>> = {
  md: 'markdown',
  markdown: 'markdown',
  json: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'javascript',
  ts: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  tsx: 'typescript',
  py: 'python',
  sh: 'shell',
  bash: 'shell',
  html: 'html',
  htm: 'html',
  css: 'css',
  xml: 'xml',
  csv: 'csv',
  txt: 'plaintext',
}

const LANGUAGE_TO_MIME: Readonly<Record<string, string>> = {
  markdown: 'text/markdown',
  json: 'application/json',
  yaml: 'application/yaml',
  javascript: 'text/javascript',
  typescript: 'text/typescript',
  python: 'text/x-python',
  shell: 'text/x-sh',
  html: 'text/html',
  css: 'text/css',
  xml: 'application/xml',
  csv: 'text/csv',
  plaintext: 'text/plain',
}

function extOf(path: string): string {
  const base = path.split('/').pop() ?? ''
  const dot = base.lastIndexOf('.')
  if (dot <= 0 || dot === base.length - 1) return ''
  return base.slice(dot + 1).toLowerCase()
}

export function languageFromPath(path: string): string {
  return EXT_TO_LANGUAGE[extOf(path)] ?? 'plaintext'
}

export function mimeTypeFromLanguage(language: string, path: string): string | undefined {
  const normalized = language.trim().toLowerCase()
  if (normalized.includes('/')) return normalized
  const byLanguage = LANGUAGE_TO_MIME[normalized]
  if (byLanguage) return byLanguage
  const byExt = EXT_TO_LANGUAGE[extOf(path)]
  return byExt ? LANGUAGE_TO_MIME[byExt] : undefined
}

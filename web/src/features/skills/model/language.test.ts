import { describe, expect, test } from 'bun:test'
import { EXT_TO_LANGUAGE, languageFromPath, mimeTypeFromLanguage } from './language'

describe('技能包文件语言与 MIME 单一真源', () => {
  test('常见扩展名映射到正确语言', () => {
    expect(EXT_TO_LANGUAGE.ts).toBe('typescript')
    expect(languageFromPath('src/index.ts')).toBe('typescript')
    expect(languageFromPath('src/app.js')).toBe('javascript')
    expect(languageFromPath('scripts/run.py')).toBe('python')
    expect(languageFromPath('scripts/build.sh')).toBe('shell')
    expect(languageFromPath('styles/main.css')).toBe('css')
    expect(languageFromPath('pages/index.html')).toBe('html')
    expect(languageFromPath('data/feed.xml')).toBe('xml')
    expect(languageFromPath('data/table.csv')).toBe('csv')
    expect(languageFromPath('README.md')).toBe('markdown')
    expect(languageFromPath('unknown.xyz')).toBe('plaintext')
  })

  test('语言与路径回推 MIME 类型', () => {
    expect(mimeTypeFromLanguage('typescript', 'a.ts')).toBe('text/typescript')
    expect(mimeTypeFromLanguage('javascript', 'a.js')).toBe('text/javascript')
    expect(mimeTypeFromLanguage('python', 'a.py')).toBe('text/x-python')
    expect(mimeTypeFromLanguage('shell', 'a.sh')).toBe('text/x-sh')
    expect(mimeTypeFromLanguage('css', 'a.css')).toBe('text/css')
    expect(mimeTypeFromLanguage('html', 'a.html')).toBe('text/html')
    expect(mimeTypeFromLanguage('xml', 'a.xml')).toBe('application/xml')
    expect(mimeTypeFromLanguage('csv', 'a.csv')).toBe('text/csv')
    expect(mimeTypeFromLanguage('', 'notes.md')).toBe('text/markdown')
    expect(mimeTypeFromLanguage('text/custom', 'a.bin')).toBe('text/custom')
    expect(mimeTypeFromLanguage('', 'a.unknown')).toBeUndefined()
  })
})

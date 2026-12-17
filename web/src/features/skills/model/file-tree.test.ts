import { describe, expect, test } from 'bun:test'
import { buildFileTree, defaultSelectedPath, filterFileTree } from './file-tree'

const PATHS = ['SKILL.md', 'references/style.md', 'references/assets/logo.png', 'README.md']

describe('文件树构建', () => {
  test('目录在前，SKILL.md 在根文件置顶', () => {
    const tree = buildFileTree(PATHS)
    expect(tree.map((node) => node.name)).toEqual(['references', 'SKILL.md', 'README.md'])
    const references = tree.find((node) => node.name === 'references')
    expect(references?.children?.map((node) => node.name)).toEqual(['assets', 'style.md'])
  })

  test('路径过滤命中文件保留其父目录', () => {
    const tree = filterFileTree(buildFileTree(PATHS), 'style')
    expect(tree).toHaveLength(1)
    const [first] = tree
    expect(first?.name).toBe('references')
    expect(first?.children?.map((node) => node.name)).toEqual(['style.md'])
  })

  test('空查询返回原树', () => {
    expect(filterFileTree(buildFileTree(PATHS), '   ')).toHaveLength(3)
  })
})

describe('默认选中文件', () => {
  test('优先 SKILL.md，否则首个文件', () => {
    expect(defaultSelectedPath(PATHS)).toBe('SKILL.md')
    expect(defaultSelectedPath(['README.md'])).toBe('README.md')
    expect(defaultSelectedPath([])).toBeNull()
  })
})

/**
 * 技能包文件树构建（纯函数，无 IO）。
 *
 * 侦察 §2.A：文件树以 SKILL.md 置顶；路径过滤命中文件或其父目录即保留。
 * 目录不落地为单独条目时，按路径段派生中间目录节点。
 */

export interface FileTreeNode {
  path: string
  name: string
  isDir: boolean
  children: FileTreeNode[]
}

const SKILL_MD = 'SKILL.md'

function compareNodes(a: FileTreeNode, b: FileTreeNode): number {
  if (a.isDir !== b.isDir) return a.isDir ? -1 : 1
  if (a.name === SKILL_MD) return -1
  if (b.name === SKILL_MD) return 1
  return a.name.localeCompare(b.name)
}

function insertPath(root: FileTreeNode, relPath: string): void {
  const segments = relPath.split('/').filter((segment) => segment !== '')
  let cursor = root
  segments.forEach((segment, index) => {
    const isDir = index < segments.length - 1
    let next = cursor.children.find((child) => child.name === segment)
    if (next === undefined) {
      next = {
        path: segments.slice(0, index + 1).join('/'),
        name: segment,
        isDir,
        children: [],
      }
      cursor.children.push(next)
    }
    cursor = next
  })
}

/** 从文件相对路径清单构建文件树；根节点 children 已按目录在前、SKILL.md 置顶排序。 */
export function buildFileTree(paths: readonly string[]): FileTreeNode[] {
  const root: FileTreeNode = { path: '', name: '', isDir: true, children: [] }
  for (const relPath of paths) insertPath(root, relPath)
  const sortRecursive = (node: FileTreeNode): void => {
    node.children.sort(compareNodes)
    for (const child of node.children) sortRecursive(child)
  }
  sortRecursive(root)
  return root.children
}

/** 路径过滤：命中文件或其父目录的节点保留；空查询返回原树。 */
export function filterFileTree(nodes: readonly FileTreeNode[], query: string): FileTreeNode[] {
  const q = query.trim().toLowerCase()
  if (q === '') return [...nodes]
  const walk = (node: FileTreeNode): FileTreeNode | null => {
    const selfMatch = node.path.toLowerCase().includes(q)
    const children = node.children
      .map((child) => walk(child))
      .filter((child): child is FileTreeNode => child !== null)
    if (selfMatch || children.length > 0) {
      return { ...node, children }
    }
    return null
  }
  return nodes
    .map((node) => walk(node))
    .filter((node): node is FileTreeNode => node !== null)
}

/** 默认选中文件：SKILL.md 优先，否则清单首个文件。 */
export function defaultSelectedPath(paths: readonly string[]): string | null {
  if (paths.length === 0) return null
  const skillMd = paths.find((path) => path === SKILL_MD)
  const first = paths[0]
  return skillMd ?? first ?? null
}

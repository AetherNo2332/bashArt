/**
 * 纯前端灵感大厅离线同步脚本（零后端依赖、无第三方 npm 依赖）。
 *
 * 从开放许可的上游仓库拉取精选提示词，并将封面统一压缩到 560px WebP 写入
 * `web/public/inspirations/thumbs/`，目录清单写入 `web/public/inspirations/catalog.json`：
 * - LearnPrompt/awesome-seedance (CC BY 4.0) → video / film
 * - YouMind-OpenLab/awesome-nano-banana-pro-prompts → image
 * - f/awesome-chatgpt-prompts (CC0-1.0) → text
 *
 * 用法（在 web/ 目录下执行）：
 *   bun scripts/sync-inspirations.mjs
 */
import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'

const WEB_DIR = resolve(import.meta.dir, '..')
const OUT_DIR = join(WEB_DIR, 'public', 'inspirations')
const THUMBS_DIR = join(OUT_DIR, 'thumbs')
const CATALOG_PATH = join(OUT_DIR, 'catalog.json')

const MAX_PER_CATEGORY = 12
const THUMB_MAX_WIDTH = 560
const THUMB_QUALITY = 74
const MIN_THUMB_BYTES = 4000
const SUMMARY_LIMIT = 64

const SOURCES = [
  {
    id: 'seedance',
    name: 'awesome-seedance',
    repository: 'https://github.com/LearnPrompt/awesome-seedance',
    license: 'CC BY 4.0',
  },
  {
    id: 'youmind',
    name: 'awesome-nano-banana-pro-prompts',
    repository: 'https://github.com/YouMind-OpenLab/awesome-nano-banana-pro-prompts',
    license: 'MIT / Community README',
  },
  {
    id: 'chatgpt-prompts',
    name: 'awesome-chatgpt-prompts',
    repository: 'https://github.com/f/awesome-chatgpt-prompts',
    license: 'CC0-1.0',
  },
]

const FILM_CATEGORIES = new Set([
  'cinematic-narrative-short',
  'epic-fantasy-scifi',
  'dialogue-performance-beats',
  'storyboard-grid-to-video',
  'timeline-shot-script',
  'time-freeze-rewind',
])

const TEXT_ROLE_ALLOW = [
  'Screenwriter',
  'Storyteller',
  'Movie Critic',
  'Poet',
  'Novelist',
  'Advertiser',
  'Essayist',
  'Stand-up Comedian',
  'Social Media Manager',
  'Journalist',
  'Songwriter',
  'Essay',
  'Copywriter',
  'Creative',
]

function hasHan(text) {
  return /[\u4e00-\u9fff]/.test(text)
}

function isMostlyChinese(text) {
  const han = (text.match(/[\u4e00-\u9fff]/g) ?? []).length
  const latin = (text.match(/[A-Za-z]/g) ?? []).length
  return han >= 8 && han * 10 >= (han + latin) * 3
}

function clip(text, max) {
  const clean = text.replace(/\s+/g, ' ').trim()
  if (clean.length <= max) return clean
  return clean.slice(0, max - 1) + '…'
}

function safeHttps(raw) {
  if (!raw || typeof raw !== 'string') return ''
  try {
    const parsed = new URL(raw.trim())
    if (parsed.protocol !== 'https:' || parsed.username || parsed.password) return ''
    return parsed.toString()
  } catch {
    return ''
  }
}

function slugId(raw) {
  return raw
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '')
    .slice(0, 64)
}

async function fetchWithTimeout(url, timeoutMs = 15000) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  try {
    const res = await fetch(url, {
      signal: controller.signal,
      headers: { 'User-Agent': 'bashart-inspiration-sync/1.0' },
    })
    if (!res.ok) throw new Error(`HTTP ${res.status} for ${url}`)
    return res
  } finally {
    clearTimeout(timer)
  }
}

async function downloadThumb(url, id) {
  const safe = safeHttps(url)
  if (!safe) return null
  try {
    const res = await fetchWithTimeout(safe, 12000)
    const contentType = res.headers.get('content-type') ?? ''
    if (!contentType.startsWith('image/')) return null
    const buf = new Uint8Array(await res.arrayBuffer())
    if (buf.byteLength < MIN_THUMB_BYTES) return null

    const img = new Bun.Image(buf)
    const meta = await img.metadata()
    const targetWidth = Math.min(THUMB_MAX_WIDTH, meta.width || THUMB_MAX_WIDTH)
    const webp = await img.resize(targetWidth).webp({ quality: THUMB_QUALITY }).bytes()
    if (!webp || webp.byteLength < MIN_THUMB_BYTES) return null

    const fileName = `${id}.webp`
    writeFileSync(join(THUMBS_DIR, fileName), webp)
    return `/inspirations/thumbs/${fileName}`
  } catch {
    return null
  }
}

async function syncSeedance() {
  console.log('[sync] fetching awesome-seedance…')
  const [casesRes, taxRes] = await Promise.all([
    fetchWithTimeout('https://raw.githubusercontent.com/LearnPrompt/awesome-seedance/main/data/cases.json', 25000),
    fetchWithTimeout('https://raw.githubusercontent.com/LearnPrompt/awesome-seedance/main/data/case-taxonomy.json', 15000),
  ])
  const casesData = await casesRes.json()
  const cases = Array.isArray(casesData) ? casesData : (casesData.cases ?? [])
  const taxData = await taxRes.json()
  const assignments = taxData.assignments ?? {}

  const filmCandidates = []
  const videoCandidates = []

  for (const item of cases) {
    const title = String(item.title ?? '').trim()
    const prompt = String(item.promptFull ?? '').trim()
    const poster = safeHttps(item.posterUrl)
    if (!title || !prompt || !poster || !hasHan(title)) continue
    if (String(item.slug ?? '').includes('infere-07ba4673539c')) continue

    const taxCat = String(assignments[item.slug] ?? item.category ?? '').trim()
    const isFilm = FILM_CATEGORIES.has(taxCat) || String(item.title).includes('电影') || String(item.title).includes('分镜')
    const target = isFilm ? filmCandidates : videoCandidates
    target.push({ item, taxCat, zhPrompt: isMostlyChinese(prompt) })
  }
  filmCandidates.sort((a, b) => Number(b.zhPrompt) - Number(a.zhPrompt))
  videoCandidates.sort((a, b) => Number(b.zhPrompt) - Number(a.zhPrompt))

  const pick = async (candidates, category, limit) => {
    const out = []
    for (const { item, taxCat } of candidates) {
      if (out.length >= limit) break
      const id = `seedance-${slugId(String(item.slug ?? out.length))}`
      const coverUrl = await downloadThumb(item.posterUrl, id)
      if (!coverUrl) continue
      const tags = Array.isArray(item.tags)
        ? item.tags.map((tag) => String(tag).trim()).filter(Boolean).slice(0, 4)
        : []
      if (taxCat && !tags.includes(taxCat) && tags.length < 4) tags.push(taxCat)
      const summary = hasHan(String(item.summary ?? ''))
        ? clip(String(item.summary), SUMMARY_LIMIT)
        : clip(String(item.promptFull), SUMMARY_LIMIT)
      out.push({
        id,
        sourceId: 'seedance',
        category,
        title: clip(String(item.title), 48),
        summary,
        prompt: String(item.promptFull).trim(),
        author: String(item.creator ?? '').trim() || 'awesome-seedance',
        sourceUrl: safeHttps(item.sourceUrl) || 'https://github.com/LearnPrompt/awesome-seedance',
        coverUrl,
        tags,
      })
    }
    return out
  }

  const [film, video] = await Promise.all([
    pick(filmCandidates, 'film', MAX_PER_CATEGORY),
    pick(videoCandidates, 'video', MAX_PER_CATEGORY),
  ])
  console.log(`[sync] seedance: film=${film.length}, video=${video.length}`)
  return [...film, ...video]
}

async function syncYoumind() {
  console.log('[sync] fetching awesome-nano-banana-pro-prompts…')
  const readme = await (
    await fetchWithTimeout('https://raw.githubusercontent.com/YouMind-OpenLab/awesome-nano-banana-pro-prompts/main/README_zh.md', 20000)
  ).text()
  const blocks = readme.split(/\n### No\. \d+:\s*/).slice(1)
  const items = []

  for (let i = 0; i < blocks.length && items.length < MAX_PER_CATEGORY; i++) {
    const block = blocks[i]
    const firstNewline = block.indexOf('\n')
    if (firstNewline === -1) continue
    const title = block.slice(0, firstNewline).trim()
    const descMatch = block.match(/#### 📖 描述\s*\n+([\s\S]*?)\n+#### 📝 提示词/)
    const promptMatch = block.match(/#### 📝 提示词\s*\n+```[a-z]*\s*\n([\s\S]*?)\n```/)
    const imgMatch = block.match(/<img src="(https?:[^"]+)"/)
    const authorMatch = block.match(/- \*\*作者:\*\*\s*\[([^\]]+)\]/)
    const sourceMatch = block.match(/- \*\*来源:\*\*\s*\[[^\]]+\]\((https?:[^)]+)\)/)

    if (!title || !promptMatch || !imgMatch) continue
    const rawPrompt = promptMatch[1].trim()
    if (!isMostlyChinese(rawPrompt)) continue
    const cleanPrompt = rawPrompt.replace(/\{argument name="[^"]*" default="([^"]*)"\}/g, '$1').trim()
    const id = `youmind-${i + 1}`
    const coverUrl = await downloadThumb(imgMatch[1], id)
    if (!coverUrl) continue

    items.push({
      id,
      sourceId: 'youmind',
      category: 'image',
      title: clip(title, 48),
      summary: clip(descMatch ? descMatch[1] : cleanPrompt, SUMMARY_LIMIT),
      prompt: cleanPrompt,
      author: authorMatch ? authorMatch[1].trim() : 'YouMind',
      sourceUrl: safeHttps(sourceMatch ? sourceMatch[1] : '') || 'https://github.com/YouMind-OpenLab/awesome-nano-banana-pro-prompts',
      coverUrl,
      tags: ['图片生成', '中文提示词'],
    })
  }
  console.log(`[sync] youmind: image=${items.length}`)
  return items
}

function parseCsvRows(text) {
  const rows = []
  let row = []
  let field = ''
  let inQuotes = false
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (inQuotes) {
      if (ch === '"' && text[i + 1] === '"') {
        field += '"'
        i++
      } else if (ch === '"') {
        inQuotes = false
      } else {
        field += ch
      }
    } else if (ch === '"') {
      inQuotes = true
    } else if (ch === ',') {
      row.push(field)
      field = ''
    } else if (ch === '\n' || ch === '\r') {
      if (ch === '\r' && text[i + 1] === '\n') i++
      row.push(field)
      rows.push(row)
      row = []
      field = ''
    } else {
      field += ch
    }
  }
  if (field || row.length > 0) {
    row.push(field)
    rows.push(row)
  }
  return rows
}

async function syncChatgptPrompts() {
  console.log('[sync] fetching awesome-chatgpt-prompts…')
  const csv = await (
    await fetchWithTimeout('https://raw.githubusercontent.com/f/awesome-chatgpt-prompts/main/prompts.csv', 25000)
  ).text()
  const rows = parseCsvRows(csv).slice(1)
  const items = []
  const seen = new Set()

  for (const row of rows) {
    if (items.length >= MAX_PER_CATEGORY) break
    const act = String(row[0] ?? '').trim()
    const prompt = String(row[1] ?? '').trim()
    if (!act || !prompt || prompt.length < 40 || prompt.length > 1800) continue
    if (!TEXT_ROLE_ALLOW.some((role) => act.toLowerCase().includes(role.toLowerCase()))) continue
    const key = act.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)

    items.push({
      id: `chatgpt-${slugId(act) || items.length + 1}`,
      sourceId: 'chatgpt-prompts',
      category: 'text',
      title: clip(act, 48),
      summary: clip(prompt, SUMMARY_LIMIT),
      prompt,
      author: 'awesome-chatgpt-prompts',
      sourceUrl: 'https://github.com/f/awesome-chatgpt-prompts',
      tags: ['CC0', '文本创作'],
    })
  }
  console.log(`[sync] chatgpt-prompts: text=${items.length}`)
  return items
}

async function main() {
  rmSync(THUMBS_DIR, { recursive: true, force: true })
  mkdirSync(THUMBS_DIR, { recursive: true })

  const [seedanceItems, youmindItems, textItems] = await Promise.all([
    syncSeedance(),
    syncYoumind(),
    syncChatgptPrompts(),
  ])

  const items = [...youmindItems, ...seedanceItems, ...textItems]
  const catalog = {
    version: 1,
    generatedAt: new Date().toISOString(),
    sources: SOURCES,
    items,
  }
  writeFileSync(CATALOG_PATH, JSON.stringify(catalog, null, 2) + '\n', 'utf8')
  console.log(`[sync] done: ${items.length} items -> ${CATALOG_PATH}`)
}

main().catch((error) => {
  console.error('[sync] failed:', error)
  process.exit(1)
})

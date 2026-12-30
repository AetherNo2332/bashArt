import type { InspirationCatalog, InspirationItem } from '@/features/creation'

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

function hasHan(text: string) {
  return /[\u4e00-\u9fff]/.test(text)
}

function isMostlyChinese(text: string) {
  const han = (text.match(/[\u4e00-\u9fff]/g) ?? []).length
  const latin = (text.match(/[A-Za-z]/g) ?? []).length
  return han >= 8 && han * 10 >= (han + latin) * 3
}

function clip(text: string, max: number) {
  const clean = text.replace(/\s+/g, ' ').trim()
  if (clean.length <= max) return clean
  return clean.slice(0, max - 1) + '…'
}

function safeHttps(raw: unknown) {
  if (!raw || typeof raw !== 'string') return ''
  try {
    const parsed = new URL(raw.trim())
    if (parsed.protocol !== 'https:' || parsed.username || parsed.password) return ''
    return parsed.toString()
  } catch {
    return ''
  }
}

function slugId(raw: string) {
  return raw
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '')
    .slice(0, 64)
}

function parseSeedance(raw: string, assignments: Record<string, unknown>) {
  const data = JSON.parse(raw)
  const cases: Record<string, unknown>[] = Array.isArray(data) ? data : data.cases
  const items: InspirationItem[] = []
  for (const item of cases) {
    const slug = String(item.slug ?? '')
    const title = String(item.title ?? '').trim()
    const prompt = String(item.promptFull ?? '').trim()
    const coverUrl = safeHttps(item.posterUrl)
    if (!slug || !prompt || !coverUrl || !hasHan(title) || slug.includes('infere-07ba4673539c')) continue
    const category = String(assignments[slug] ?? item.category ?? '').trim()
    const tags = Array.isArray(item.tags) ? item.tags.map(String).slice(0, 4) : []
    if (category && !tags.includes(category) && tags.length < 4) tags.push(category)
    const summary = String(item.summary ?? '')
    items.push({
      id: 'seedance-' + slugId(slug),
      sourceId: 'seedance',
      category: FILM_CATEGORIES.has(category) || /\u7535\u5f71|\u5206\u955c/.test(title) ? 'film' : 'video',
      title: clip(title, 48),
      summary: clip(hasHan(summary) ? summary : prompt, SUMMARY_LIMIT),
      prompt,
      author: String(item.creator ?? '').trim() || 'awesome-seedance',
      sourceUrl: safeHttps(item.sourceUrl) || 'https://github.com/LearnPrompt/awesome-seedance',
      coverUrl,
      tags,
    })
  }
  return items
}

function parseYoumind(readme: string) {
  const blocks = readme.split(/\n### No\. \d+:\s*/).slice(1)
  const items: InspirationItem[] = []

  for (const [i, block] of blocks.entries()) {
    const firstNewline = block.indexOf('\n')
    if (firstNewline === -1) continue
    const title = block.slice(0, firstNewline).trim()
    const descMatch = block.match(/#### 📖 \u63cf\u8ff0\s*\n+([\s\S]*?)\n+#### 📝 \u63d0\u793a\u8bcd/)
    const promptMatch = block.match(/#### 📝 \u63d0\u793a\u8bcd\s*\n+```[a-z]*\s*\n([\s\S]*?)\n```/)
    const imgMatch = block.match(/<img src="(https?:[^"]+)"/)
    const authorMatch = block.match(/- \*\*\u4f5c\u8005:\*\*\s*\[([^\]]+)\]/)
    const sourceMatch = block.match(/- \*\*\u6765\u6e90:\*\*\s*\[[^\]]+\]\((https?:[^)]+)\)/)

    if (!title || !promptMatch || !imgMatch) continue
    const rawPrompt = (promptMatch[1] ?? '').trim()
    if (!isMostlyChinese(rawPrompt)) continue
    const cleanPrompt = rawPrompt.replace(/\{argument name="[^"]*" default="([^"]*)"\}/g, '$1').trim()
    const id = `youmind-${i + 1}`
    const coverUrl = safeHttps(imgMatch[1])
    if (!coverUrl) continue

    items.push({
      id,
      sourceId: 'youmind',
      category: 'image',
      title: clip(title, 48),
      summary: clip(descMatch?.[1] ?? cleanPrompt, SUMMARY_LIMIT),
      prompt: cleanPrompt,
      author: authorMatch?.[1]?.trim() || 'YouMind',
      sourceUrl: safeHttps(sourceMatch ? sourceMatch[1] : '') || 'https://github.com/YouMind-OpenLab/awesome-nano-banana-pro-prompts',
      coverUrl,
      tags: ['image', 'zh-prompt'],
    })
  }

  return items
}

// Yield one row at a time so the full CSV is not duplicated in memory.
function* parseCsvRows(text: string) {
  let row: string[] = []
  let start = 0
  let quoted = false
  for (let i = 0; i <= text.length; i++) {
    const ch = text[i]
    if (ch === '"') {
      if (quoted && text[i + 1] === '"') i++
      else quoted = !quoted
      continue
    }
    if (quoted || (i < text.length && ch !== ',' && ch !== '\n' && ch !== '\r')) continue
    const field = text.slice(start, i)
    row.push(field.startsWith('"') ? field.slice(1, -1).replace(/""/g, '"') : field)
    if (ch !== ',') {
      yield row
      row = []
      if (ch === '\r' && text[i + 1] === '\n') i++
    }
    start = i + 1
  }
  if (quoted) throw new Error('Incomplete CSV')
}

function parseText(csv: string) {
  const rows = parseCsvRows(csv)
  rows.next() // header
  const items: InspirationItem[] = []
  const seen = new Set<string>()

  for (const row of rows) {
    const act = String(row[0] ?? '').trim()
    const prompt = String(row[1] ?? '').trim()
    if (!act || !prompt || prompt.length < 40 || prompt.length > 1800) continue
    if (!TEXT_ROLE_ALLOW.some((role) => act.toLowerCase().includes(role.toLowerCase()))) continue
    const key = slugId(act) || act.toLowerCase()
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
      tags: ['CC0', 'text'],
    })
  }

  return items
}

const root = 'https://raw.githubusercontent.com/'
const seedance = 'LearnPrompt/awesome-seedance/main/data/'

async function request<T>(path: string, signal: AbortSignal, parse: (raw: string) => T): Promise<T> {
  let status = ''
  try {
    const response = await fetch(root + path, {
      credentials: 'omit',
      referrerPolicy: 'no-referrer',
      cache: 'no-cache',
      signal,
    })
    if (!response.ok) {
      status = ' · HTTP ' + response.status
      throw new Error()
    }
    const value = parse(await response.text())
    if (Array.isArray(value) && !value.length) throw new Error()
    return value
  } catch {
    // Only display the known public path and HTTP status, never upstream response bodies.
    throw new Error(path + status)
  }
}

export async function loadInspirationCatalog(): Promise<InspirationCatalog> {
  const controller = new AbortController()
  const { signal } = controller
  const timer = setTimeout(() => controller.abort(), 45000)
  try {
    const taxonomy = request(seedance + 'case-taxonomy.json', signal, (raw) => {
      const { assignments } = JSON.parse(raw)
      if (!assignments || typeof assignments !== 'object' || Array.isArray(assignments)) throw new Error()
      return assignments as Record<string, unknown>
    })
    const [cases, images, texts] = await Promise.all([
      Promise.all([request(seedance + 'cases.json', signal, (raw) => raw), taxonomy]).then(([raw, map]) => {
        try {
          const items = parseSeedance(raw, map)
          if (!items.length) throw new Error()
          return items
        } catch {
          throw new Error(seedance + 'cases.json')
        }
      }),
      request('YouMind-OpenLab/awesome-nano-banana-pro-prompts/main/README_zh.md', signal, parseYoumind),
      request('f/awesome-chatgpt-prompts/main/prompts.csv', signal, parseText),
    ])
    // Keep source order stable while spacing out text cards in the mixed feed.
    const items: InspirationItem[] = []
    const seen = new Set<string>()
    const textGaps = [5, 9, 6, 8, 11]
    let textIndex = 0
    let visualCount = 0
    for (let i = 0; i < Math.max(cases.length, images.length); i++) {
      for (const item of [cases[i], images[i]]) {
        if (!item || seen.has(item.id)) continue
        seen.add(item.id)
        items.push(item)
        visualCount++
        const text = texts[textIndex]
        if (text && visualCount === textGaps[textIndex % textGaps.length]) {
          items.push(text)
          textIndex++
          visualCount = 0
        }
      }
    }
    items.push(...texts.slice(textIndex))
    return { version: 1, generatedAt: new Date().toISOString(), sources: SOURCES, items }
  } finally {
    clearTimeout(timer)
    controller.abort()
  }
}

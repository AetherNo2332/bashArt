import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.navigator = win.navigator

describe('i18n 文案按域按需加载', () => {
  test('启动只等指定域；其他域缺 key 显示 key，补齐后出译文；切语言不加载未请求域', async () => {
    const { initI18n, t, ensureLocaleAreas, changeLocale } = await import('@/i18n')

    await initI18n({ areas: ['app', 'creation'] })
    expect(t('app.nav.creation')).toBe('创作')
    expect(t('creation.home.greeting')).toBe('今天想创作什么？')
    // 没请求 drama 域：运行时不拿 key 当翻译，直接显示 key 字符串（可观测）。
    expect(t('drama.list.title')).toBe('drama.list.title')

    await ensureLocaleAreas(['drama'])
    expect(t('drama.list.title')).toBe('短剧项目')

    // 已请求域 = app / creation / drama；admin 不在其中，不应被整包加载。
    const switched = await changeLocale('en-US')
    expect(switched).toEqual({ ok: true })
    expect(t('app.nav.creation')).toBe('Create')
    expect(t('creation.home.greeting')).toBe('What do you want to create today?')
    expect(t('drama.list.title')).toBe('Drama Projects')
    expect(t('admin.group.users')).toBe('admin.group.users')
  })
})
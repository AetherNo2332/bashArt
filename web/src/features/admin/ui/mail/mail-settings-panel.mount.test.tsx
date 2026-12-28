import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import type { AdminPorts } from '../../model/ports'

/**
 * 邮件设置面板挂载回归：对齐老仓 `/admin/settings/email` 的「三段同页 + 一次保存」，
 * 域名准入与 SMTP 配置共用真实写轴，合法性校验与分类失败如实呈现。
 */

const win = new Window({ url: 'http://localhost:5274/admin/mail/settings' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.DocumentFragment = win.DocumentFragment
scope.SVGElement = win.SVGElement
scope.PointerEvent = win.PointerEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.MutationObserver = win.MutationObserver
class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

type ReactModule = typeof import('react')

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let TooltipProvider: typeof import('@/shared/ui/tooltip')['TooltipProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let initI18n: typeof import('@/i18n')['initI18n']
let changeLocale: typeof import('@/i18n')['changeLocale']
let configById: typeof import('../../model/route')['configById']
let Panel: typeof import('./mail-settings-panel')['MailSettingsPanel']

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ TooltipProvider } = await import('@/shared/ui/tooltip'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ initI18n, changeLocale } = await import('@/i18n'))
  ;({ configById } = await import('../../model/route'))
  ;({ MailSettingsPanel: Panel } = await import('./mail-settings-panel'))
  await initI18n()
  await changeLocale('zh-CN')
})

const SMTP_ROW = {
  enabled: true,
  host: 'smtp.example.com',
  port: 587,
  username: 'mailer@example.com',
  encryption: 'starttls',
  fromEmail: 'noreply@example.com',
  fromName: 'Example',
  hasPassword: true,
  revision: 1,
  createdAt: '2026-12-28T00:00:00Z',
  updatedAt: '2026-12-28T00:00:00Z',
}

const DOMAINS_ROW = { allowedDomains: 'gmail.com, 163.com', revision: 3 }

function createFakePorts(overrides: Partial<AdminPorts> = {}) {
  const calls: {
    smtpSaves: Array<Record<string, unknown>>
    domainSaves: Array<{ value: unknown; revision: unknown }>
  } = { smtpSaves: [], domainSaves: [] }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getPolicySetting: async (scope) =>
      scope === 'email_domain_whitelist' ? DOMAINS_ROW : null,
    saveEmailConfig: async (draft) => {
      calls.smtpSaves.push({ ...draft })
      return { ok: true, key: 'mail', revision: 2 }
    },
    savePolicySetting: async (scope, draft, expectedRevision) => {
      calls.domainSaves.push({ value: draft, revision: expectedRevision })
      return { ok: true, key: scope, revision: 4 }
    },
    ...overrides,
  }
  return { ports, calls }
}

function createData(): AdminConfigData {
  return {
    status: 'ready',
    rows: [],
    record: { ...SMTP_ROW },
    overview: null,
    page: 1,
    total: 0,
    reload: () => {},
  }
}

async function flush() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function mount(ports: AdminPorts) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  const config = configById('mail-settings')!
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(
          TooltipProvider,
          null,
          createElement(Panel, { config, data: createData(), ports, onNavigate: () => {} }),
        ),
      ),
    )
  })
  await flush()
  return {
    host,
    unmount: () => {
      root.unmount()
      host.remove()
    },
  }
}

interface ButtonQueryRoot {
  querySelectorAll(selector: string): ArrayLike<{ textContent: string | null }>
}

function buttonByText(root: ButtonQueryRoot, text: string): HTMLButtonElement | undefined {
  return Array.from(root.querySelectorAll('button')).find(
    (button) => (button.textContent ?? '').trim() === text,
  ) as unknown as HTMLButtonElement | undefined
}

async function setFieldValue(el: HTMLInputElement | HTMLTextAreaElement | null, value: string) {
  expect(el).toBeTruthy()
  await act(async () => {
    const proto =
      el instanceof win.HTMLTextAreaElement
        ? win.HTMLTextAreaElement.prototype
        : win.HTMLInputElement.prototype
    Object.getOwnPropertyDescriptor(proto, 'value')?.set?.call(el, value)
    el?.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  })
  await flush()
}

async function click(button: HTMLButtonElement | undefined) {
  expect(button).toBeTruthy()
  await act(async () => {
    button?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await flush()
}

describe('MailSettingsPanel：老仓同页布局与双写轴行为', () => {
  test('三段标题、SMTP 字段与每行一个域名的白名单文本框同页呈现，clean 时保存禁用', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const { ports } = createFakePorts()
    const mounted = await mount(ports)
    try {
      const text = mounted.host.textContent ?? ''
      expect(text).toContain(zh['admin.mail.settings.section1.title'])
      expect(text).toContain(zh['admin.mail.settings.section2.title'])
      expect(text).toContain(zh['admin.mail.settings.section3.title'])
      expect(text).toContain(zh['admin.mail.settings.command.enabled'])
      const domains = mounted.host.querySelector('#admin-mail-allowed-domains') as unknown as HTMLTextAreaElement
      expect(domains?.value).toBe('gmail.com\n163.com')
      expect(buttonByText(mounted.host, zh['admin.mail.settings.action.saveAndEnable'])?.disabled).toBe(
        true,
      )
    } finally {
      mounted.unmount()
    }
  })

  test('一次保存同时写 SMTP 与注册域名准入（含 revision CAS）', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const { ports, calls } = createFakePorts()
    const mounted = await mount(ports)
    try {
      await setFieldValue(
        mounted.host.querySelector('#admin-mail-host') as unknown as HTMLInputElement,
        'smtp2.example.com',
      )
      await setFieldValue(
        mounted.host.querySelector('#admin-mail-allowed-domains') as unknown as HTMLTextAreaElement,
        'gmail.com\nqq.com',
      )
      await flush()
      await click(buttonByText(mounted.host, zh['admin.mail.settings.action.saveAndEnable']))
      expect(calls.smtpSaves).toHaveLength(1)
      expect(calls.smtpSaves[0]?.host).toBe('smtp2.example.com')
      expect(calls.domainSaves).toEqual([
        { value: { allowedDomains: 'gmail.com, qq.com' }, revision: 3 },
      ])
    } finally {
      mounted.unmount()
    }
  })

  test('非法域名阻止保存并给出真实校验提示；域名 CAS 冲突如实展示失败', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const { ports, calls } = createFakePorts({
      savePolicySetting: async () => ({ ok: false, kind: 'conflict', message: 'revision conflict' }),
    })
    const mounted = await mount(ports)
    try {
      const domains = mounted.host.querySelector('#admin-mail-allowed-domains') as unknown as HTMLTextAreaElement
      await setFieldValue(domains, 'gmail.com\nbad_domain')
      await flush()
      expect(mounted.host.textContent).toContain('bad_domain')
      expect(buttonByText(mounted.host, zh['admin.mail.settings.action.saveAndEnable'])?.disabled).toBe(
        true,
      )

      await setFieldValue(domains, 'gmail.com\nqq.com')
      await flush()
      await click(buttonByText(mounted.host, zh['admin.mail.settings.action.saveAndEnable']))
      expect(calls.smtpSaves).toHaveLength(0)
      expect(mounted.host.textContent).toContain(zh['admin.mail.settings.notice.domainsFailed'])
      expect(mounted.host.textContent).toContain('revision conflict')
    } finally {
      mounted.unmount()
    }
  })
})

/**
 * 设备端口声明（纯类型 + 方法签名，无任何浏览器 API 调用）。
 *
 * 只收跨域同构、无业务私有语义的宿主原语，按轴拆窄接口：
 * - `ClipboardPort`：剪贴板文本写入；
 * - `DownloadPort`：对象 URL 生命周期 + DOM 下载触发；
 * - `VisibilityPort`：文档可见状态 + 订阅变更；
 * - `ViewportPort`：只读窗口尺寸与 dpr + 订阅 resize。
 *
 * 不含 toast / i18n 文案 / 重试 / 权限提示 / 确认弹窗；「何时复制、何时 revoke、
 * 复制后提示什么」等编排与生命周期留在各 feature hook。
 * 不做包含方法集合的万能 `Device` 接口；`DevicePorts` 仅是四轴字段的注入容器。
 */

/** 视口尺寸（CSS 像素，只读）。 */
export interface ViewportSize {
  width: number
  height: number
}

/** 可见性状态。 */
export type VisibilityState = 'visible' | 'hidden'

/** 剪贴板轴：只做文本写入原语，失败由调用方分类处理。 */
export interface ClipboardPort {
  /** 写入文本到系统剪贴板；不可用 / 被拒绝时 reject。 */
  writeText(text: string): Promise<void>
}

/** 下载 / 对象 URL 轴：只做对象 URL 生命周期与 DOM 下载触发原语。 */
export interface DownloadPort {
  /** 创建对象 URL；调用方负责在下载完成后调用 `revokeObjectUrl`。 */
  createObjectUrl(blob: Blob): string
  /** 撤销此前创建的对象 URL。 */
  revokeObjectUrl(url: string): void
  /** 触发浏览器下载：按对象 URL 与文件名保存一份内容（原语不读取内容）。 */
  triggerDownload(url: string, filename: string): void
}

/** 可见性轴：当前可见状态 + 订阅变更。 */
export interface VisibilityPort {
  /** 当前文档是否可见。 */
  current(): VisibilityState
  /** 订阅可见性变更；返回取消订阅函数。 */
  subscribe(listener: (state: VisibilityState) => void): () => void
}

/** 视口轴：只读窗口尺寸与 dpr，订阅 resize。 */
export interface ViewportPort {
  /** 当前视口尺寸（CSS 像素）。 */
  size(): ViewportSize
  /** 当前设备像素比。 */
  devicePixelRatio(): number
  /** 订阅视口尺寸变化；返回取消订阅函数。 */
  subscribeResize(listener: (size: ViewportSize) => void): () => void
}

/**
 * 设备端口注入容器：四轴字段只读；由 app 装配层注入浏览器实现，
 * feature hook 内按需取用其中一轴。不做全局单例。
 */
export interface DevicePorts {
  clipboard: ClipboardPort
  download: DownloadPort
  visibility: VisibilityPort
  viewport: ViewportPort
}

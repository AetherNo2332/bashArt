export type {
  ClipboardPort,
  DownloadPort,
  DevicePorts,
  ViewportPort,
  ViewportSize,
  VisibilityPort,
  VisibilityState,
} from './ports'
export { createFakeDevicePorts } from './fake-device'
export type { FakeDeviceOverrides, FakeDevicePorts } from './fake-device'

// 浏览器适配器（createBrowserDevicePorts）只允许 app 装配层深路径 import，
// 不在本门面导出，避免 feature / 测试绕过注入直接绑定浏览器全局。

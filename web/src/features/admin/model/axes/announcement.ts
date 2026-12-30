/**
 * 轴：公告与常驻横幅。
 *
 * 归属：announcements 能力包（公告与常驻横幅的发布、修订与关闭）。
 *
 * 归属判定：公告与横幅是同一份「对外发布内容」的两类载体，共享发布与修订规则；横幅只多一段起止时间。
 *
 * 可用性表达：列表读轴失败抛错；写轴返回分类化回执。
 *
 * 失败语义：写轴 AdminWriteResult（冲突以 kind 表达，revision 取行内版本）。
 */

import type {
  AdminListPage,
  AdminRow,
  AnnouncementWriteInput,
  BannerWriteInput,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/**
 * 公告列表筛选（对齐 announcements 能力包管理面 `AdminAnnouncementQuery`）。
 * 空值不下发；装配层把 `page` / `pageSize` 映射为 wire `page` / `page_size`。
 */
export interface AdminAnnouncementQuery {
  keyword?: string
  status?: string
  page?: number
  pageSize?: number
}

/** 常驻横幅列表筛选（对齐管理面 `AdminBannerQuery`；词表 active / inactive）。 */
export interface AdminBannerQuery {
  keyword?: string
  status?: string
  page?: number
  pageSize?: number
}

/** 公告与常驻横幅轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AnnouncementPorts {
  listAnnouncements(query?: AdminAnnouncementQuery): Promise<AdminListPage<AdminRow>>
  listBannerAnnouncements(query?: AdminBannerQuery): Promise<AdminListPage<AdminRow>>
  createAnnouncement(input: AnnouncementWriteInput): Promise<AdminWriteResult>
  updateAnnouncement(id: string, input: AnnouncementWriteInput, expectedRevision: number): Promise<AdminWriteResult>
  closeAnnouncement(id: string, expectedRevision: number): Promise<AdminWriteResult>
  createBanner(input: BannerWriteInput): Promise<AdminWriteResult>
  updateBanner(id: string, input: BannerWriteInput, expectedRevision: number): Promise<AdminWriteResult>
  deleteBanner(id: string): Promise<AdminWriteResult>
}

import artifact from './generated/drama-limits.json'

/**
 * drama 限额表（**值唯一来自后端生成物**）。
 *
 * 真源是后端 `modules/drama/api` 里带 `Limits fixed by the Drama plan` 标记的 const 块，
 * 由 `api/declgen_test.go` 单向生成本目录的 `./generated/drama-limits.json`。
 * 前端**不得手写任何限额数值**——加值 / 改值的唯一入口是后端真源，然后重生成：
 *
 * `cd backend/modules/drama && UPDATE_DRAMA_LIMITS=1 go test ./api -run TestDramaLimitsArtifactCurrent`
 *
 * 不重生成，后端 `TestDramaLimitsArtifactCurrent` 会红。
 *
 * 本文件只做「生成物 → 前端读的形状」这一件事：不筛键、不改值、不加默认值
 * （导出面与生成物逐项一致，不出现第二份清单）。
 *
 * 键与值的类型全部从生成物派生（`typeof artifact`），不另写一份键名表。
 */

/** 限额表类型：键与值类型从生成物派生（只读），不另写一份声明。 */
export type DramaLimits = Readonly<typeof artifact>

/** drama 限额表：全量项，取值与后端生成物逐项相同。 */
export const DRAMA_LIMITS: DramaLimits = artifact

import type { StoryboardColumn } from "@/types/canvas";

/**
 * 分镜脚本节点的默认展示列（纯常量，无 manifest 依赖）。
 *
 * 单独成文件是为了让 `constant/canvas.ts` 只引入这一份纯数据：同目录的
 * `canvas-storyboard-columns.ts` 还带有 manifest 派生的列选项与 legacy 迁移逻辑，
 * 常量层一旦 import 它，就会把 540KB 的能力表拖进首屏模块图。
 * 这里保持与 `canvas-storyboard-columns.ts` 完全相同的值，后者从本文件 re-export，
 * 因此默认列仍然只有一处定义。
 */
export const DEFAULT_STORYBOARD_COLUMNS: readonly StoryboardColumn[] = ["shotNumber", "durationSeconds", "plotDescription", "shotSize", "motion", "assets"];

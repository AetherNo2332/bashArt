/**
 * 节点尺寸/标签小表门面（第三份生成物）。
 *
 * `canvas-node-spec.generated.json` 是 `canvas-capability.generated.json` 的同源投影：
 * 后端导出器在同一次 `BuildManifest` 里投影出 schemaVersion / hash / nodes{label,defaultSize,inputKind,connection}，
 * 后端 `manifest_node_spec_test.go` 逐字段比对，因此不是第二份真相。
 *
 * 为什么单独成模块：`capability-manifest.ts` 静态持有 21 个类型的完整字段表（约 540KB）。
 * 只渲染标题与默认尺寸的常量层（`constant/canvas.ts`）若从该门面读取，会把整张表
 * 拖进同一模块图。这里只读约 10KB 小表，让常量层不必依赖全量 golden。
 *
 * connection 也在小表里：首屏 canvas-reference-fields.ts 的三张策略表只读
 * inputKind 与 connection，若从全量读，整个字段表仍会被拉进首屏模块图。
 *
 * 口径：nodes 以 manifest 的 `type` 为键（variant 条目有自己的 type，如 character），
 * 与 registry 的 List() 一一对应；不在这里重新声明任何节点数据。
 */
import nodeSpecJson from "./canvas-node-spec.generated.json";

/** 与后端 ManifestConnection（capability/manifest.go）逐字段对齐的只读投影。 */
export type CanvasNodeSpecConnection = {
    canGraphSource: boolean;
    canGraphTarget: boolean;
    canSource: boolean;
    canTarget: boolean;
    canReference: boolean;
    acceptedInputKinds: string[];
    rejectedInputKinds: string[];
    maxInputCount: number;
};

export type CanvasNodeSpecEntry = {
    label: string;
    defaultSize: { width: number; height: number };
    inputKind: string;
    connection: CanvasNodeSpecConnection;
};

type NodeSpecTable = {
    schemaVersion: string;
    hash: string;
    nodes: Record<string, CanvasNodeSpecEntry>;
};

// JSON 推断出的字面量类型过大；一次性收窄为显式契约，后续读取全部走契约字段。
const table = nodeSpecJson as unknown as NodeSpecTable;

export const NODE_SPEC_SCHEMA_VERSION = table.schemaVersion;
export const NODE_SPEC_HASH = table.hash;

/** 按 type 读取小表条目；plugin 类型未在 manifest 声明时返回 undefined。 */
export function getNodeSpecEntry(type: string): CanvasNodeSpecEntry | undefined {
    return table.nodes[type];
}

/** 默认尺寸；返回副本，调用方修改不会污染生成物读取。 */
export function getNodeDefaultSize(type: string): { width: number; height: number } | undefined {
    const size = table.nodes[type]?.defaultSize;
    return size ? { width: size.width, height: size.height } : undefined;
}

/** 节点显示名（manifest label）。 */
export function getNodeLabel(type: string): string | undefined {
    return table.nodes[type]?.label;
}

/** 节点输入类别（manifest inputKind），与生成输入口径一致。 */
export function getNodeInputKind(type: string): string | undefined {
    return table.nodes[type]?.inputKind;
}


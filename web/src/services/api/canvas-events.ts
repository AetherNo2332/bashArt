import { compactApiParams, http } from "@/services/api/request";
import type { CanvasChangeSet } from "@/lib/canvas/canvas-changes";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

// 画布命令事件公共读面（PR189 D2 切片 A）：GET /canvas-projects/{id}/events。
// DTO 字段名与可空性逐字镜像 D1 设计文档 §3.3/§3.4 与后端公共 DTO 的 json tag：
// 追赶信号唯一化为 catchUpState 四值（裁决 D1-8，不设 resyncRequired 布尔）；
// nextCursor 是不透明游标，客户端不得解析内容；reset 仅在
// epochMismatch/missingOrStale/resetRequired 时必含。信封 {code,data,msg,reason}
// 的解包由 http 统一处理：code≠0 抛 ApiError，调用方按 reason 分支、不解析文案。

/** 追赶分类四值（D1 §3.5 裁决 D1-5，话术固定勿合并）。 */
export type CatchUpState = "contiguous" | "epochMismatch" | "missingOrStale" | "resetRequired";

/** 单事件水位 DTO 单一来源：键顺序/名称镜像后端 EventWatermark 扁平 JSON，不嵌套。 */
export type CanvasEventWatermarkDto = {
    eventSeq: number;
    documentEpoch: string;
    revision: number;
};

/** 画布水位 DTO 单一来源：键顺序/名称镜像后端 CanvasWatermark 扁平 JSON，不嵌套。 */
export type CanvasWatermarkDto = {
    canvasId: string;
    documentEpoch: string;
    revision: number;
    eventSeq: number;
};

/** 公共 reset 参照 DTO（裁决 D1-6 修订）；document 与 GET /canvas-projects/:id 的原始文档 JSON 一致。 */
export type CanvasEventResetDto = CanvasWatermarkDto & {
    document: CanvasProject;
};

/** 单条事件可见投影（D1 §3.4 白名单）；不透传 inverse/clientId/actorId/entityVersions/entityGenerations/expectedVersions/protocolVersion。 */
export type CanvasEventDto = CanvasEventWatermarkDto & {
    /** 服务端幂等键；跨通道 ACK 去重键，只做等值比较、绝不解析格式（裁决 D2-8）。 */
    operationId: string;
    /** 二值语义（裁决 D1-12）："agent"=Agent 写；缺省=浏览器/程序投影写。 */
    actorKind?: string;
    changes: CanvasChangeSet;
    /** 仅墓碑/换代等自带全量参照的事件携带（D1 §3.4）。 */
    reset?: CanvasEventResetDto | null;
    occurredAt: string;
};

/** 事件页响应 data（D1 §3.3）：顶层四要素=权威水位（服务端时点事实，客户端只读）；零行≠完成，核对权威 eventSeq。 */
export type CanvasEventPageDto = CanvasWatermarkDto & {
    events: CanvasEventDto[];
    /** 不透明续传游标（当前编码=十进制 seq 字符串，形态允许未来内嵌 epoch）；null=已到权威水位。 */
    nextCursor: string | null;
    catchUpState: CatchUpState;
    /** 仅非 contiguous 分类必含；contiguous 常规省略。 */
    reset?: CanvasEventResetDto | null;
};

export type CanvasEventPageQuery = {
    /** 事件游标；0=自序列起点全量投影（初始投影可不带 epoch）。 */
    after: number;
    /** 确认水位的文档世代；after>0 必须携带，否则服务端拒 canvas_events_epoch_required。 */
    epoch?: string;
    /** 页大小 1..200，缺省走服务端默认 200（裁决 D1-2）。 */
    limit?: number;
    signal?: AbortSignal;
};

/**
 * 拉取一页画布命令事件。跨账号越权读与已删除画布同为 HTTP 404 + reason
 * `entity_deleted`（裁决 R13，二者不可区分），本模块如实抛 ApiError、不吞不转换，
 * 「云端画布已删除」口径由调用方按 reason 处理。
 */
export function getCanvasEventPage(id: string, query: CanvasEventPageQuery) {
    return http.get<CanvasEventPageDto>(`/canvas-projects/${encodeURIComponent(id)}/events`, {
        signal: query.signal,
        params: compactApiParams({ after: query.after, epoch: query.epoch, limit: query.limit }),
        // 事件页最多 200 条且可能携带全量 reset 文档，载荷形态贴近全量读面而非
        // sync-status 这类轻查询，故对齐 history/operations 的 15s 而非 8s；
        // 低频权威核对也走本端点，超时过短会在弱网下放大误报。
        timeout: 15_000,
    });
}

import { useMemo, useState } from "react";
import { Button, Card, Descriptions, Segmented, Statistic, Table, Tag } from "antd";
import type { TableProps } from "antd";
import { ArrowLeft, Activity } from "lucide-react";
import { Area, CartesianGrid, ComposedChart, Line, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { AgentContextTrajectoryPoint, AgentContextUsage, AgentContextUsageSegment } from "@/lib/agent/context-usage";

type ChartMode = "all" | "cache" | "tokens";

function formatTokens(value: number | undefined): string {
    if (value === undefined || !Number.isFinite(value)) return "—";
    return Math.round(value).toLocaleString("zh-CN");
}

function formatRate(value: number | undefined): string {
    return value === undefined ? "暂无数据" : `${(value * 100).toFixed(1)}%`;
}

function formatDelta(value: number | undefined): string {
    if (value === undefined) return "—";
    const sign = value > 0 ? "+" : "";
    return `${sign}${formatTokens(value)}`;
}

function SegmentDetails({ title, segments }: { title: string; segments: AgentContextUsageSegment[] }) {
    return (
        <section className="min-w-0">
            <h4 className="text-xs font-semibold">{title}</h4>
            {segments.length ? (
                <div className="mt-2 max-h-48 overflow-auto agent-trace-segments rounded-lg">
                    {segments.map((segment) => (
                        <div key={segment.key} className="flex min-w-0 items-center gap-3 agent-trace-segment-row px-2.5 py-2">
                            <span className="min-w-0 flex-1 truncate text-xs" title={segment.label}>
                                {segment.label}
                            </span>
                            <span className="shrink-0 text-[11px] tabular-nums text-neutral-500">{formatTokens(segment.scaledTokens ?? segment.tokens)} Token</span>
                            <span className="shrink-0 text-[11px] tabular-nums text-neutral-500">{formatTokens(segment.bytes)} B</span>
                        </div>
                    ))}
                </div>
            ) : (
                <p className="mt-2 text-xs text-neutral-500">这一步没有可拆分的明细。</p>
            )}
        </section>
    );
}

function trajectoryColumns(): NonNullable<TableProps<AgentContextTrajectoryPoint>["columns"]> {
    return [
        { title: "步骤", dataIndex: "step", key: "step", width: 72, render: (step: number) => `第 ${step} 步` },
        {
            title: "阶段",
            dataIndex: "phase",
            key: "phase",
            width: 100,
            render: (phase: AgentContextTrajectoryPoint["phase"]) => <Tag color={phase === "after_request" ? "green" : "default"}>{phase === "after_request" ? "请求后实测" : "请求前读数"}</Tag>,
        },
        {
            title: "requestId",
            dataIndex: "requestId",
            key: "requestId",
            width: 180,
            render: (requestId: string) => (
                <span className="block max-w-44 truncate font-mono text-[11px]" title={requestId}>
                    {requestId}
                </span>
            ),
        },
        { title: "缓存命中率", dataIndex: "cacheHitRate", key: "cacheHitRate", width: 120, render: (value?: number) => formatRate(value) },
        { title: "输入 Token", dataIndex: "inputTokens", key: "inputTokens", width: 120, render: (value?: number) => formatTokens(value) },
        { title: "锚点增量", dataIndex: "anchorDeltaTokens", key: "anchorDeltaTokens", width: 110, render: (value?: number) => formatDelta(value) },
    ];
}

export function AgentContextTraceView({ usage, onBack }: { usage: AgentContextUsage; onBack: () => void }) {
    const [chartMode, setChartMode] = useState<ChartMode>("all");
    const points = usage.trajectory || [];
    const latest = points.at(-1);
    const chartData = useMemo(
        () =>
            points.map((point, index) => ({
                request: index + 1,
                step: point.step,
                cache: point.cacheHitRate === undefined ? null : point.cacheHitRate * 100,
                system: point.systemTokens,
                tools: point.toolsTokens,
                messages: point.messagesTokens,
            })),
        [points],
    );
    const columns = useMemo(() => trajectoryColumns(), []);

    return (
        <div className="agent-trace-view flex min-h-0 min-w-0 flex-1 flex-col" data-agent-context-trace>
            <header className="agent-panel-header flex shrink-0 items-center gap-2">
                <Button type="text" shape="circle" icon={<ArrowLeft className="size-4" />} onClick={onBack} aria-label="返回对话" />
                <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2 text-sm font-semibold">
                        <Activity className="size-4" />
                        上下文轨迹
                    </div>
                    <div className="mt-0.5 text-[11px] opacity-55">按模型请求查看缓存命中率、输入构成和测量阶段</div>
                </div>
            </header>

            <div className="thin-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto px-3 py-3">
                <div className="grid grid-cols-2 gap-2 xl:grid-cols-4">
                    <Card size="small">
                        <Statistic title="请求数" value={points.length} />
                    </Card>
                    <Card size="small">
                        <Statistic title="最近输入 Token" value={formatTokens(latest?.inputTokens)} />
                    </Card>
                    <Card size="small">
                        <Statistic
                            title="最近缓存命中率"
                            value={latest?.cacheHitRate === undefined ? "—" : latest.cacheHitRate * 100}
                            precision={latest?.cacheHitRate === undefined ? undefined : 1}
                            suffix={latest?.cacheHitRate === undefined ? undefined : "%"}
                        />
                    </Card>
                    <Card size="small">
                        <Statistic title="最近锚点增量" value={formatDelta(latest?.anchorDeltaTokens)} />
                    </Card>
                </div>

                <Card size="small" title="请求趋势">
                    <Segmented
                        className="mb-3"
                        options={[
                            { label: "综合", value: "all" },
                            { label: "缓存", value: "cache" },
                            { label: "输入构成", value: "tokens" },
                        ]}
                        value={chartMode}
                        onChange={(value) => setChartMode(value as ChartMode)}
                    />
                    {points.length ? (
                        <div className="h-64 min-w-0">
                            <ResponsiveContainer width="100%" height="100%">
                                <ComposedChart data={chartData} margin={{ top: 8, right: 10, bottom: 0, left: 2 }}>
                                    <CartesianGrid strokeDasharray="3 3" stroke="color-mix(in srgb, var(--agent-ink) 12%, transparent)" />
                                    <XAxis dataKey="request" tickLine={false} axisLine={false} tick={{ fill: "var(--agent-caption)", fontSize: 11 }} tickFormatter={(request: number) => `#${request}`} />
                                    <YAxis yAxisId="tokens" tickLine={false} axisLine={false} tick={{ fill: "var(--agent-caption)", fontSize: 11 }} tickFormatter={(value: number) => (value >= 1000 ? `${Math.round(value / 100) / 10}K` : `${value}`)} />
                                    {chartMode !== "tokens" ? (
                                        <YAxis yAxisId="rate" orientation="right" domain={[0, 100]} tickLine={false} axisLine={false} tick={{ fill: "var(--agent-caption)", fontSize: 11 }} tickFormatter={(value: number) => `${value}%`} />
                                    ) : null}
                                    <Tooltip
                                        formatter={(value, name) => {
                                            const label = String(name);
                                            const formatted = label === "缓存命中率" ? `${Number(value).toFixed(1)}%` : `${formatTokens(Number(value))} Token`;
                                            return [formatted, label];
                                        }}
                                        labelFormatter={(request) => `请求 #${request}（构成为本地估算）`}
                                    />
                                    {chartMode !== "cache" ? (
                                        <>
                                            <Area yAxisId="tokens" type="linear" isAnimationActive={false} dataKey="system" name="系统提示" stackId="tokens" stroke="var(--chart-1)" fill="var(--chart-1)" fillOpacity={0.58} />
                                            <Area yAxisId="tokens" type="linear" isAnimationActive={false} dataKey="tools" name="工具 Schema" stackId="tokens" stroke="var(--chart-2)" fill="var(--chart-2)" fillOpacity={0.58} />
                                            <Area yAxisId="tokens" type="linear" isAnimationActive={false} dataKey="messages" name="会话消息" stackId="tokens" stroke="var(--chart-3)" fill="var(--chart-3)" fillOpacity={0.58} />
                                        </>
                                    ) : null}
                                    {chartMode !== "tokens" ? (
                                        <Line yAxisId="rate" type="linear" isAnimationActive={false} dataKey="cache" name="缓存命中率" stroke="var(--palette-status-warning)" strokeWidth={2} dot={{ r: 3 }} connectNulls={false} />
                                    ) : null}
                                </ComposedChart>
                            </ResponsiveContainer>
                        </div>
                    ) : (
                        <div role="status" className="grid min-h-56 place-items-center text-center text-sm text-neutral-500">
                            <div>
                                <Activity className="mx-auto mb-2 size-5 opacity-50" />
                                <p>收到模型请求后，这里会显示每一步的实测轨迹。</p>
                            </div>
                        </div>
                    )}
                </Card>

                <Card size="small" title="请求明细">
                    <Table<AgentContextTrajectoryPoint>
                        rowKey={(point) => `${point.runId}:${point.requestId}`}
                        size="small"
                        columns={columns}
                        dataSource={points}
                        pagination={false}
                        scroll={{ x: 700 }}
                        locale={{ emptyText: <div className="py-6 text-sm text-neutral-500">还没有可显示的请求记录。</div> }}
                        expandable={{
                            expandedRowRender: (point) => (
                                <div className="space-y-3 py-2">
                                    <Descriptions size="small" column={{ xs: 1, sm: 2, lg: 3 }}>
                                        <Descriptions.Item label="运行">{point.runId}</Descriptions.Item>
                                        <Descriptions.Item label="requestId">{point.requestId}</Descriptions.Item>
                                        <Descriptions.Item label="阶段">{point.phase === "after_request" ? "请求后实测" : "请求前读数"}</Descriptions.Item>
                                        <Descriptions.Item label="系统提示 Token">{formatTokens(point.systemTokens)}</Descriptions.Item>
                                        <Descriptions.Item label="工具 Schema Token">{formatTokens(point.toolsTokens)}</Descriptions.Item>
                                        <Descriptions.Item label="会话消息 Token">{formatTokens(point.messagesTokens)}</Descriptions.Item>
                                        {point.breakdown ? (
                                            <>
                                                <Descriptions.Item label="请求总字节">{formatTokens(typeof point.breakdown.totalBytes === "number" ? point.breakdown.totalBytes : undefined)}</Descriptions.Item>
                                                <Descriptions.Item label="协议外壳字节">{formatTokens(typeof point.breakdown.envelopeBytes === "number" ? point.breakdown.envelopeBytes : undefined)}</Descriptions.Item>
                                            </>
                                        ) : null}
                                    </Descriptions>
                                    <div className="grid gap-3 lg:grid-cols-2">
                                        <SegmentDetails title="系统提示分段" segments={point.breakdown?.systemSegments || []} />
                                        <SegmentDetails title="会话消息分段" segments={point.breakdown?.messageSegments || []} />
                                    </div>
                                </div>
                            ),
                        }}
                    />
                </Card>
            </div>
        </div>
    );
}

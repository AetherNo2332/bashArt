import { Button, Switch } from "antd";
import type { AgentSubagentPolicy } from "@/services/api/agent-subagent";

/**
 * Per-canvas subagent consent. The policy is server-owned and revisioned; the
 * adapter only mirrors the latest revision so a failed save never flips the UI.
 */
export function CanvasAgentSubagentSettings({
    available,
    policy,
    saving,
    disabled = false,
    error,
    onToggle,
    onToggleWrite,
    onReload,
}: {
    available: boolean;
    policy: AgentSubagentPolicy | null;
    saving: boolean;
    disabled?: boolean;
    error: string;
    onToggle: () => void;
    onToggleWrite: () => void;
    onReload: () => void;
}) {
    if (!available) return null;
    const enabled = policy?.enabled === true;
    const writeEnabled = enabled && policy?.writeEnabled === true;
    const locked = disabled || saving || !policy;
    return (
        <section aria-label="Agent 子代理授权" className="space-y-2 rounded-xl border border-black/10 bg-white/70 p-3 text-xs">
            <div className="flex items-center justify-between gap-4">
                <span className="min-w-0 leading-5">允许 Agent 自动召唤子代理</span>
                <Switch aria-label="允许 Agent 自动召唤子代理" checked={enabled} disabled={locked} loading={saving} onChange={onToggle} />
            </div>
            <div className={`flex items-center justify-between gap-4 ${enabled ? "" : "opacity-60"}`}>
                <span className="min-w-0 leading-5">允许子代理修改画布</span>
                <Switch aria-label="允许子代理修改画布" checked={writeEnabled} disabled={locked || !enabled} loading={saving} onChange={onToggleWrite} />
            </div>
            <p className="leading-5 text-neutral-500">按画布保存，开启后持续生效；只有 spawn 时显式申请写入的子代理才会修改画布，预算由父运行切分。设置从下一次新运行开始生效。</p>
            {error ? (
                <div role="alert" className="flex items-center justify-between gap-2 text-red-600">
                    <span className="min-w-0">{error}</span>
                    <Button size="small" onClick={onReload} disabled={saving}>
                        重新加载
                    </Button>
                </div>
            ) : null}
        </section>
    );
}

import { useEffect, useState } from "react";
import { listAgentSubagents, type AgentSubagent } from "@/services/api/agent-subagent";

/** Read-only view of child runs spawned by the active run. Hidden when there is nothing to show. */
export function CanvasAgentSubagentActivity({ runId, enabled }: { runId?: string; enabled: boolean }) {
    const [items, setItems] = useState<AgentSubagent[]>([]);
    const [selected, setSelected] = useState("");
    const [error, setError] = useState("");

    useEffect(() => {
        if (!enabled || !runId) {
            setItems([]);
            setSelected("");
            setError("");
            return;
        }
        let active = true;
        const controller = new AbortController();
        const load = () => {
            void listAgentSubagents(runId, controller.signal)
                .then((next) => {
                    if (!active) return;
                    setItems(next);
                    setError("");
                })
                .catch((cause) => {
                    if (active) setError(cause instanceof Error ? cause.message : "子代理读取失败");
                });
        };
        load();
        const timer = window.setInterval(load, 5_000);
        return () => {
            active = false;
            controller.abort();
            window.clearInterval(timer);
        };
    }, [enabled, runId]);

    if (!enabled || items.length === 0) return null;
    const current = items.find((item) => item.id === selected) || items[0];
    return (
        <section aria-label="协作代理" className="space-y-2 rounded-xl border border-black/10 bg-white/70 p-3 text-xs">
            <div className="flex items-center justify-between gap-2">
                <span className="font-medium">协作代理 {items.length}</span>
                {error ? (
                    <span role="alert" className="min-w-0 truncate text-red-600">
                        {error}
                    </span>
                ) : null}
            </div>
            <div className="flex flex-wrap gap-1">
                {items.map((item) => (
                    <button key={item.id} type="button" aria-pressed={current?.id === item.id} onClick={() => setSelected(item.id)} className={`rounded-full border px-2 py-1 ${current?.id === item.id ? "border-neutral-900" : "border-black/10"}`}>
                        {item.displayName || item.roleLabel || "子代理"} · {item.status}
                    </button>
                ))}
            </div>
            {current ? (
                <div className="space-y-1 rounded-lg bg-white/70 p-2">
                    <div className="text-[11px] leading-5 text-neutral-500">
                        {current.roleLabel}
                        {current.objective ? ` · ${current.objective}` : ""}
                        {current.writeGranted ? " · 可写画布" : ""}
                    </div>
                    {current.failureMessage ? <div className="text-red-600">{current.failureMessage}</div> : null}
                    <ul className="max-h-40 space-y-1 overflow-y-auto">
                        {current.messages.slice(-30).map((message) => (
                            <li key={message.id} className={message.direction === "parent_to_child" ? "text-neutral-500" : ""}>
                                <span className="mr-1 opacity-60">{message.direction === "parent_to_child" ? "父→子" : "子→父"}</span>
                                {message.text}
                            </li>
                        ))}
                    </ul>
                </div>
            ) : null}
        </section>
    );
}

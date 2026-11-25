import { useMemo, useState } from "react";
import { scopedStorageKey } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";

type AgentSendKey = "enter" | "modifier";

export function useAgentSendPreference() {
    const userId = useUserStore((state) => state.user?.id);
    const key = userId ? scopedStorageKey("canvas.agent.send-key", userId) : "";
    const stored = useMemo(() => {
        try {
            return key && window.localStorage.getItem(key) === "modifier" ? "modifier" : "enter";
        } catch {
            return "enter";
        }
    }, [key]);
    const [choices, setChoices] = useState<Record<string, AgentSendKey>>({});
    const select = (next: AgentSendKey) => {
        setChoices((current) => ({ ...current, [key]: next }));
        try {
            if (key) window.localStorage.setItem(key, next);
        } catch {
            // The selection still applies for this session.
        }
    };
    return [choices[key] ?? stored, select] as const;
}

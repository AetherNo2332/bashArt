import { create } from "zustand";

/** 一条终端记录：命令 + 原始回执字符串（或失败原因）。 */
export type CliTerminalEntry = {
    id: string;
    command: string;
    receipt: string;
    error?: string;
    at: number;
};

/** 一个 workspace 的 CLI 状态：开合、会话身份、回执和历史各自独立。 */
export type CliTerminalWorkspace = {
    isOpen: boolean;
    sessionId: string;
    entries: CliTerminalEntry[];
    history: string[];
};

type CliTerminalStore = {
    /** 按 workspaceKey 分区；画布 CLI 只存在于画布 workspace。 */
    workspaces: Record<string, CliTerminalWorkspace>;
    open: (workspaceKey: string) => void;
    close: (workspaceKey: string) => void;
    toggle: (workspaceKey: string) => void;
    setSessionId: (workspaceKey: string, sessionId: string) => void;
    appendEntry: (workspaceKey: string, input: { command: string; receipt?: string; error?: string }) => void;
    reset: () => void;
};

const EMPTY_CLI_TERMINAL_WORKSPACE: CliTerminalWorkspace = { isOpen: false, sessionId: "", entries: [], history: [] };

let nextEntryId = 1;

function workspaceOrEmpty(workspaces: Record<string, CliTerminalWorkspace>, workspaceKey: string) {
    return workspaces[workspaceKey] ?? EMPTY_CLI_TERMINAL_WORKSPACE;
}

function writeWorkspace(workspaces: Record<string, CliTerminalWorkspace>, workspaceKey: string, next: CliTerminalWorkspace) {
    return { ...workspaces, [workspaceKey]: next };
}

/**
 * 画布调试 CLI 的纯前端状态：命令历史与会话身份只留内存，刷新/登出即清。
 * 状态按画布 workspace 分区，与 Agent 会话同一归属：切走画布不会把回执带过去。
 */
export const useCliTerminalStore = create<CliTerminalStore>()((set) => ({
    workspaces: {},
    open: (workspaceKey) =>
        set((state) => {
            const current = workspaceOrEmpty(state.workspaces, workspaceKey);
            if (current.isOpen) return state;
            return { workspaces: writeWorkspace(state.workspaces, workspaceKey, { ...current, isOpen: true }) };
        }),
    close: (workspaceKey) =>
        set((state) => {
            const current = workspaceOrEmpty(state.workspaces, workspaceKey);
            if (!current.isOpen) return state;
            return { workspaces: writeWorkspace(state.workspaces, workspaceKey, { ...current, isOpen: false }) };
        }),
    toggle: (workspaceKey) =>
        set((state) => {
            const current = workspaceOrEmpty(state.workspaces, workspaceKey);
            return { workspaces: writeWorkspace(state.workspaces, workspaceKey, { ...current, isOpen: !current.isOpen }) };
        }),
    setSessionId: (workspaceKey, sessionId) =>
        set((state) => {
            const current = workspaceOrEmpty(state.workspaces, workspaceKey);
            if (current.sessionId === sessionId) return state;
            return { workspaces: writeWorkspace(state.workspaces, workspaceKey, { ...current, sessionId }) };
        }),
    appendEntry: (workspaceKey, { command, receipt = "", error }) =>
        set((state) => {
            const current = workspaceOrEmpty(state.workspaces, workspaceKey);
            return {
                workspaces: writeWorkspace(state.workspaces, workspaceKey, {
                    ...current,
                    entries: [...current.entries, { id: `cli-${nextEntryId++}`, command, receipt, ...(error ? { error } : {}), at: Date.now() }],
                    history: command ? [...current.history, command] : current.history,
                }),
            };
        }),
    reset: () => set({ workspaces: {} }),
}));

/** 组件只读订阅一个 workspace；空桶用共享常量，避免每次渲染换引用。 */
export function useCliTerminalWorkspace(workspaceKey: string) {
    return useCliTerminalStore((state) => workspaceOrEmpty(state.workspaces, workspaceKey));
}

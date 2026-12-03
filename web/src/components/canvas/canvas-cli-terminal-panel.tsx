import { useCallback, useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { Terminal, X } from "lucide-react";

import { translate } from "@/i18n";
import { executeCanvasCliCommand } from "@/services/api/agent";
import { useCliTerminalStore, useCliTerminalWorkspace } from "@/stores/use-cli-terminal-store";

import "./canvas-cli-terminal-panel.css";

const LAUNCH_LABEL = "canvasA.canvasCli.launch";
const TERMINAL_TITLE = "canvasA.canvasCli.title";
const INPUT_HINT = "canvasA.canvasCli.inputHint";

/** 原始回执必须可见；仅在能解析出 output 且其含换行时，额外给一份可读的多行视图。 */
function readableOutput(receipt: string) {
    if (!receipt) return null;
    try {
        const parsed: unknown = JSON.parse(receipt);
        if (!parsed || typeof parsed !== "object" || !("output" in parsed)) return null;
        const output = (parsed as { output?: unknown }).output;
        return typeof output === "string" && output.includes("\n") ? <pre className="canvas-cli-entry-output">{output}</pre> : null;
    } catch {
        return null;
    }
}

type CanvasCliTerminalPanelProps = {
    canvasId: string;
    workspaceKey: string;
};

export function CanvasCliTerminalPanel({ canvasId, workspaceKey }: CanvasCliTerminalPanelProps) {
    const { isOpen, sessionId, entries, history } = useCliTerminalWorkspace(workspaceKey);
    const toggle = useCliTerminalStore((state) => state.toggle);
    const close = useCliTerminalStore((state) => state.close);
    const setSessionId = useCliTerminalStore((state) => state.setSessionId);
    const appendEntry = useCliTerminalStore((state) => state.appendEntry);

    const [command, setCommand] = useState("");
    const [pending, setPending] = useState(false);
    const [historyIndex, setHistoryIndex] = useState<number | null>(null);
    const draftRef = useRef("");
    const outputRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const output = outputRef.current;
        if (output) output.scrollTop = output.scrollHeight;
    }, [entries, isOpen]);

    // 切换画布 workspace 后，输入与游标只属于当前画布；回执和历史已按 workspace 各自保存。
    useEffect(() => {
        setCommand("");
        setHistoryIndex(null);
        setPending(false);
        draftRef.current = "";
    }, [workspaceKey]);

    const submit = useCallback(
        async (event?: FormEvent) => {
            event?.preventDefault();
            const value = command.trim();
            if (!value || !canvasId || pending) return;
            setPending(true);
            setCommand("");
            setHistoryIndex(null);
            draftRef.current = "";
            try {
                const result = await executeCanvasCliCommand(canvasId, value, sessionId || undefined);
                setSessionId(workspaceKey, result.sessionId);
                appendEntry(workspaceKey, { command: value, receipt: result.receipt });
            } catch (error) {
                appendEntry(workspaceKey, { command: value, error: error instanceof Error ? error.message : String(error) });
            } finally {
                setPending(false);
            }
        },
        [command, canvasId, workspaceKey, sessionId, pending, appendEntry, setSessionId],
    );

    const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
        if (event.key === "ArrowUp") {
            event.preventDefault();
            if (!history.length) return;
            if (historyIndex === null) draftRef.current = command;
            const next = historyIndex === null ? history.length - 1 : Math.max(0, historyIndex - 1);
            setHistoryIndex(next);
            setCommand(history[next]);
        } else if (event.key === "ArrowDown") {
            event.preventDefault();
            if (historyIndex === null) return;
            const next = historyIndex + 1;
            if (next >= history.length) {
                setHistoryIndex(null);
                setCommand(draftRef.current);
            } else {
                setHistoryIndex(next);
                setCommand(history[next]);
            }
        }
    };

    return (
        <>
            <button type="button" className="canvas-cli-launcher" data-canvas-no-zoom aria-label={translate(LAUNCH_LABEL)} title={translate(LAUNCH_LABEL)} aria-pressed={isOpen} onClick={() => toggle(workspaceKey)}>
                <Terminal className="size-4" aria-hidden="true" />
            </button>
            {isOpen ? (
                <section className="canvas-cli-terminal" data-canvas-no-zoom aria-label={translate(TERMINAL_TITLE)}>
                    <header className="canvas-cli-terminal-header">
                        <span className="canvas-cli-terminal-title">
                            <Terminal className="size-4" aria-hidden="true" />
                            {translate(TERMINAL_TITLE)}
                        </span>
                        <button type="button" className="canvas-cli-terminal-close" aria-label={translate("common.close")} onClick={() => close(workspaceKey)}>
                            <X className="size-4" aria-hidden="true" />
                        </button>
                    </header>
                    <div className="canvas-cli-terminal-output" ref={outputRef} role="log" aria-live="polite">
                        {entries.map((entry) => (
                            <div className="canvas-cli-entry" key={entry.id}>
                                <div className="canvas-cli-entry-command">&gt; {entry.command}</div>
                                {entry.error ? <pre className="canvas-cli-entry-error">{entry.error}</pre> : null}
                                {entry.receipt ? <pre className="canvas-cli-entry-receipt">{entry.receipt}</pre> : null}
                                {readableOutput(entry.receipt)}
                            </div>
                        ))}
                    </div>
                    <form className="canvas-cli-terminal-input-row" onSubmit={submit}>
                        <span className="canvas-cli-prompt" aria-hidden="true">
                            &gt;
                        </span>
                        <input
                            className="canvas-cli-input"
                            value={command}
                            onChange={(event) => {
                                setCommand(event.target.value);
                                setHistoryIndex(null);
                            }}
                            onKeyDown={onKeyDown}
                            placeholder={translate(INPUT_HINT)}
                            aria-label={translate(INPUT_HINT)}
                            disabled={pending}
                            spellCheck={false}
                            autoComplete="off"
                        />
                    </form>
                </section>
            ) : null}
        </>
    );
}
